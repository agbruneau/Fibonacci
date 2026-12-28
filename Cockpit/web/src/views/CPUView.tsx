import { useMemo, useState, type ReactElement } from 'react';
import { IndexInput } from '../components/IndexInput';
import { LogViewer } from '../components/LogViewer';
import { ProofBadge } from '../components/ProofBadge';
import { StatusBadge } from '../components/StatusBadge';
import { collectJobLogs, useCockpit } from '../context/CockpitContext';
import { formatBytes, formatDurationMs, formatUint64Grouped, parseIndexBigInt } from '../lib/bigint';
import {
  MERKLE_CHUNK_OPTIONS,
  validateIndexList,
  validateIndexRange,
  validateMemoryLimit,
} from '../lib/validators';
import type { CPUAlgo, CPUGCControl, CreateJobRequest, JobTargetRequest, SequenceMode } from '../types/api';

type CPUMode = 'single' | 'list' | 'range';

export function CPUView(): ReactElement {
  const { jobs, progressMap, logsByJob, submitJob, announce } = useCockpit();

  const [mode, setMode] = useState<CPUMode>('single');
  const [sequence, setSequence] = useState<SequenceMode>('fib');
  const [nValue, setNValue] = useState<string>('1000000');
  const [listValue, setListValue] = useState<string>('93,94,100000');
  const [rangeValue, setRangeValue] = useState<string>('0..50');
  const [algo, setAlgo] = useState<CPUAlgo>('fast');
  const [memoryLimit, setMemoryLimit] = useState<string>('8G');
  const [gcControl, setGcControl] = useState<CPUGCControl>('auto');
  const [threshold, setThreshold] = useState<string>('');
  const [fftThreshold, setFftThreshold] = useState<string>('');
  const [strassenThreshold, setStrassenThreshold] = useState<string>('');
  const [calibrate, setCalibrate] = useState<boolean>(false);
  const [autoCalibrate, setAutoCalibrate] = useState<boolean>(false);
  const [calibrationProfile, setCalibrationProfile] = useState<string>('');
  const [merkleChunk, setMerkleChunk] = useState<string>('16M');
  const [challengePrimes, setChallengePrimes] = useState<number>(16);
  const [precision, setPrecision] = useState<number>(7);
  const [timeoutSec, setTimeoutSec] = useState<number>(1800);
  const [exportFibc, setExportFibc] = useState<boolean>(false);
  const [submitting, setSubmitting] = useState<boolean>(false);

  const memError = validateMemoryLimit(memoryLimit);

  const inputError = useMemo(() => {
    if (memError) {
      return memError;
    }
    if (mode === 'single') {
      const parsed = parseIndexBigInt(nValue);
      return parsed.ok ? null : parsed.error;
    }
    if (mode === 'list') {
      const parsed = validateIndexList(listValue);
      return parsed.ok ? null : parsed.error;
    }
    const parsed = validateIndexRange(rangeValue);
    return parsed.ok ? null : parsed.error;
  }, [memError, mode, nValue, listValue, rangeValue]);

  const latestCpuJob = useMemo(
    () => jobs.find((j) => j.job_kind === 'compute' && j.targets.some((t) => t.target_id === 'cpu:fibcalc')),
    [jobs],
  );

  const logs = useMemo(
    () => collectJobLogs(latestCpuJob, latestCpuJob ? logsByJob[latestCpuJob.job_id] : undefined),
    [latestCpuJob, logsByJob],
  );

  const handleSubmit = async (): Promise<void> => {
    if (inputError) {
      return;
    }
    const target: JobTargetRequest = {
      target_id: 'cpu:fibcalc',
      cpu_algo: algo,
      gc_control: gcControl,
      calibrate,
      auto_calibrate: autoCalibrate,
    };
    if (memoryLimit.trim()) {
      target.memory_limit = memoryLimit.trim();
    }
    if (threshold.trim() && Number.isFinite(Number(threshold))) {
      target.threshold = Number(threshold);
    }
    if (fftThreshold.trim() && Number.isFinite(Number(fftThreshold))) {
      target.fft_threshold = Number(fftThreshold);
    }
    if (strassenThreshold.trim() && Number.isFinite(Number(strassenThreshold))) {
      target.strassen_threshold = Number(strassenThreshold);
    }
    if (calibrationProfile.trim()) {
      target.calibration_profile = calibrationProfile.trim();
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

    if (mode === 'single') {
      const parsed = parseIndexBigInt(nValue);
      if (!parsed.ok) {
        return;
      }
      req.n = parsed.canonical;
    } else if (mode === 'list') {
      const parsed = validateIndexList(listValue);
      if (!parsed.ok) {
        return;
      }
      req.list = parsed.items.join(',');
    } else {
      const parsed = validateIndexRange(rangeValue);
      if (!parsed.ok) {
        return;
      }
      req.range = parsed.canonical;
    }

    setSubmitting(true);
    await submitJob(req);
    setSubmitting(false);
  };

  return (
    <div className="flex-col gap-4">
      <header className="view-header">
        <div>
          <h1 className="view-title">Expert CPU / FibCalc</h1>
          <p className="view-subtitle">
            Pilotage fin de <code>fibcalc</code> : algorithmes, limites mémoire/GC, calibration et TitanCert v1.1 (0 CU).
          </p>
        </div>
        <div className="tab-bar" role="tablist" aria-label="Mode d'entrée CPU">
          {(['single', 'list', 'range'] as const).map((m) => (
            <button
              key={m}
              type="button"
              role="tab"
              aria-selected={mode === m}
              className={`tab-btn${mode === m ? ' tab-btn-active' : ''}`}
              onClick={() => setMode(m)}
            >
              {m === 'single' ? 'Indice unique (-n)' : m === 'list' ? 'Liste (-list)' : 'Plage (-range)'}
            </button>
          ))}
        </div>
      </header>

      <section className="card card-accent" aria-label="Paramètres expert fibcalc">
        {mode === 'single' && (
          <IndexInput id="cpu-n-input" value={nValue} onChange={setNValue} />
        )}
        {mode === 'list' && (
          <div className="field">
            <label className="field-label" htmlFor="cpu-list-input">
              <span>Liste d&apos;indices (-list)</span>
            </label>
            <input
              id="cpu-list-input"
              type="text"
              className="input mono"
              value={listValue}
              onChange={(e) => setListValue(e.target.value)}
            />
            <span className="field-hint">
              En mode <code>-list</code>, <code>-cert-out</code> est automatiquement désactivé (contrat fibcalc).
            </span>
          </div>
        )}
        {mode === 'range' && (
          <div className="field">
            <label className="field-label" htmlFor="cpu-range-input">
              <span>Plage d&apos;indices (-range A..B)</span>
            </label>
            <input
              id="cpu-range-input"
              type="text"
              className="input mono"
              value={rangeValue}
              onChange={(e) => setRangeValue(e.target.value)}
            />
            <span className="field-hint">
              En mode <code>-range</code>, <code>-cert-out</code> est automatiquement désactivé (contrat fibcalc).
            </span>
          </div>
        )}

        <div className="form-grid-3">
          <div className="field">
            <label className="field-label" htmlFor="cpu-algo">
              <span>Algorithme (-algo explicite)</span>
            </label>
            <select
              id="cpu-algo"
              className="select mono"
              value={algo}
              onChange={(e) => setAlgo(e.target.value as CPUAlgo)}
            >
              <option value="fast">fast (défaut Cockpit)</option>
              <option value="matrix">matrix</option>
              <option value="fft">fft</option>
              <option value="all">all (comparaison interne)</option>
              <option value="gmp">gmp (WSL2 fibcalc-gmp)</option>
            </select>
          </div>

          <div className="field">
            <label className="field-label" htmlFor="cpu-mem">
              <span>-memory-limit (&lt;int&gt;[K|M|G|T])</span>
            </label>
            <input
              id="cpu-mem"
              type="text"
              className={`input mono${memError ? ' input-invalid' : ''}`}
              value={memoryLimit}
              onChange={(e) => setMemoryLimit(e.target.value)}
              placeholder="8G"
            />
            {memError && <span className="field-error">{memError}</span>}
          </div>

          <div className="field">
            <label className="field-label" htmlFor="cpu-timeout">
              <span>-timeout (secondes)</span>
            </label>
            <input
              id="cpu-timeout"
              type="number"
              min={5}
              max={86400}
              className="input mono tabular-nums"
              value={timeoutSec}
              onChange={(e) => setTimeoutSec(Number(e.target.value))}
            />
          </div>
        </div>

        <div className="form-grid-3">
          <div className="field">
            <label className="field-label" htmlFor="cpu-threshold">
              <span>-threshold (parallélisme)</span>
            </label>
            <input
              id="cpu-threshold"
              type="number"
              min={0}
              className="input mono tabular-nums"
              value={threshold}
              onChange={(e) => setThreshold(e.target.value)}
              placeholder="Auto"
            />
          </div>
          <div className="field">
            <label className="field-label" htmlFor="cpu-fft-threshold">
              <span>-fft-threshold</span>
            </label>
            <input
              id="cpu-fft-threshold"
              type="number"
              min={0}
              className="input mono tabular-nums"
              value={fftThreshold}
              onChange={(e) => setFftThreshold(e.target.value)}
              placeholder="Auto"
            />
          </div>
          <div className="field">
            <label className="field-label" htmlFor="cpu-strassen-threshold">
              <span>-strassen-threshold</span>
            </label>
            <input
              id="cpu-strassen-threshold"
              type="number"
              min={0}
              className="input mono tabular-nums"
              value={strassenThreshold}
              onChange={(e) => setStrassenThreshold(e.target.value)}
              placeholder="Auto"
            />
          </div>
        </div>

        <div className="form-grid-3">
          <div className="field">
            <label className="field-label" htmlFor="cpu-merkle">
              <span>-merkle-chunk (TitanCert v1.1)</span>
            </label>
            <select
              id="cpu-merkle"
              className="select mono"
              value={merkleChunk}
              onChange={(e) => setMerkleChunk(e.target.value)}
              disabled={mode !== 'single'}
            >
              {MERKLE_CHUNK_OPTIONS.map((opt) => (
                <option key={opt} value={opt}>
                  {opt}
                </option>
              ))}
            </select>
          </div>
          <div className="field">
            <label className="field-label" htmlFor="cpu-primes">
              <span>-challenge-primes (16..32)</span>
            </label>
            <input
              id="cpu-primes"
              type="number"
              min={16}
              max={32}
              className="input mono tabular-nums"
              value={challengePrimes}
              onChange={(e) => setChallengePrimes(Number(e.target.value))}
              disabled={mode !== 'single'}
            />
          </div>
          <div className="field">
            <label className="field-label" htmlFor="cpu-cal-profile">
              <span>-calibration-profile</span>
            </label>
            <input
              id="cpu-cal-profile"
              type="text"
              className="input mono"
              value={calibrationProfile}
              onChange={(e) => setCalibrationProfile(e.target.value)}
              placeholder="Ex. default"
            />
          </div>
        </div>

        <div className="flex-row gap-4 flex-wrap">
          <div className="flex-row gap-2">
            <label className="text-xs text-muted nowrap" htmlFor="cpu-sequence">
              -sequence :
            </label>
            <select
              id="cpu-sequence"
              className="select select-compact mono"
              value={sequence}
              onChange={(e) => setSequence(e.target.value as SequenceMode)}
            >
              <option value="fib">fib</option>
              <option value="lucas">lucas</option>
              <option value="pair">pair</option>
            </select>
          </div>
          <div className="flex-row gap-2">
            <label className="text-xs text-muted nowrap" htmlFor="cpu-gc-control">
              -gc-control :
            </label>
            <select
              id="cpu-gc-control"
              className="select select-compact mono"
              value={gcControl}
              onChange={(e) => setGcControl(e.target.value as CPUGCControl)}
            >
              <option value="auto">auto</option>
              <option value="aggressive">aggressive</option>
              <option value="disabled">disabled</option>
            </select>
          </div>
          <label className="checkbox-row">
            <input
              type="checkbox"
              className="checkbox-input"
              checked={calibrate}
              onChange={(e) => setCalibrate(e.target.checked)}
            />
            <span>-calibrate</span>
          </label>
          <label className="checkbox-row">
            <input
              type="checkbox"
              className="checkbox-input"
              checked={autoCalibrate}
              onChange={(e) => setAutoCalibrate(e.target.checked)}
            />
            <span>-auto-calibrate</span>
          </label>
          <label className="checkbox-row">
            <input
              type="checkbox"
              className="checkbox-input"
              checked={exportFibc}
              onChange={(e) => setExportFibc(e.target.checked)}
              disabled={mode !== 'single'}
            />
            <span>Exporter .fibc (opt-in)</span>
          </label>
          <div className="flex-row gap-2">
            <label className="text-xs text-muted nowrap" htmlFor="cpu-precision">
              Précision (-p) :
            </label>
            <input
              id="cpu-precision"
              type="number"
              min={1}
              max={34}
              className="input input-compact mono tabular-nums"
              value={precision}
              onChange={(e) => setPrecision(Number(e.target.value))}
            />
          </div>
        </div>

        <div className="flex-between flex-wrap gap-3">
          <span className="text-xs text-muted">
            Progression temps réel <code>stderr</code> → SSE (<code>-progress-stderr</code> actif dès N ≥ 1 000 000, phases <code>doubling</code> et <code>cert</code>).
          </span>
          <button
            type="button"
            className="btn btn-primary"
            onClick={() => void handleSubmit()}
            disabled={submitting || inputError !== null}
          >
            {submitting ? 'Soumission…' : 'Exécuter fibcalc (0 CU)'}
          </button>
        </div>

        {inputError && <p className="field-error">{inputError}</p>}
      </section>

      {latestCpuJob && (
        <section className="card" aria-label="Dernier résultat CPU">
          <div className="card-header">
            <h2 className="card-title">
              Dernier calcul CPU · <code className="mono">{latestCpuJob.job_id}</code>{' '}
              <span className="badge badge-info mono">{latestCpuJob.sequence ?? 'fib'}</span>
            </h2>
            <StatusBadge status={latestCpuJob.status} />
          </div>
          {latestCpuJob.targets
            .filter((t) => t.target_id === 'cpu:fibcalc')
            .map((t) => {
              const prog = progressMap[`${latestCpuJob.job_id}:${t.target_id}`];
              return (
                <div key={t.target_id} className="flex-col gap-3">
                  {t.status === 'running' && (
                    <div className="progress-wrap">
                      <div className="progress-meta">
                        <span className="mono">{t.target_id}</span>
                        <span className="tabular-nums">
                          {prog
                            ? `${prog.phase} · étape ${formatUint64Grouped(prog.step)} / ${formatUint64Grouped(prog.total)} (${prog.percent.toFixed(1)} %)`
                            : 'Calcul CPU en cours…'}
                        </span>
                      </div>
                      {prog ? (
                        <progress
                          className="progress-bar"
                          value={Math.max(0, Math.min(100, prog.percent))}
                          max={100}
                        />
                      ) : (
                        <progress className="progress-bar" aria-label="Avancement CPU en attente SSE" />
                      )}
                    </div>
                  )}
                  <dl className="kv-list">
                    <div className="kv-item">
                      <dt className="kv-key">Notation scientifique</dt>
                      <dd className="kv-val mono">
                        {t.sci && t.lucas_sci ? `F=${t.sci} · L=${t.lucas_sci}` : t.sci || t.lucas_sci || '—'}
                      </dd>
                    </div>
                    <div className="kv-item">
                      <dt className="kv-key">Durée / Pic RAM</dt>
                      <dd className="kv-val mono">
                        {formatDurationMs(t.elapsed_ms)} · {formatBytes(t.peak_ram_bytes)}
                      </dd>
                    </div>
                    <div className="kv-item">
                      <dt className="kv-key">{t.lucc_sha256 && !t.fibc_sha256 ? 'SHA-256 LUCC' : 'SHA-256 FIBC / LUCC'}</dt>
                      <dd className="kv-val mono">{t.fibc_sha256 || t.lucc_sha256 || '—'}</dd>
                    </div>
                    <div className="kv-item">
                      <dt className="kv-key">Attestation</dt>
                      <dd className="kv-val flex-row gap-2 flex-wrap">
                        <ProofBadge status={t.proof_status} showDetail />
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

      <LogViewer logs={logs} title="Journal CPU / FibCalc" onAnnounce={announce} />
    </div>
  );
}
