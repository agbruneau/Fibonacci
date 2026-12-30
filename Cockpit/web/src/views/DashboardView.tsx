import { useState, type ReactElement } from 'react';
import { CloudIcon, CpuIcon, GpuIcon, StudioIcon } from '../components/Icons';
import { ProofBadge } from '../components/ProofBadge';
import { StatusBadge } from '../components/StatusBadge';
import { useCockpit } from '../context/CockpitContext';
import { formatBytes, formatDurationMs } from '../lib/bigint';
import { formatJobInputSpec, getEngineAvailability } from '../lib/validators';
import type { BuildTarget, DoctorSnapshotDTO, EngineDiscoveryDTO } from '../types/api';

interface EngineCardSpec {
  key: 'cpu' | 'gpu' | 'colab';
  title: string;
  subtitle: string;
  buildTargets: readonly { id: BuildTarget; label: string }[];
}

const ENGINE_CARDS: readonly EngineCardSpec[] = [
  {
    key: 'cpu',
    title: 'CPU / FibCalc',
    subtitle: 'Natif Windows + WSL2 (PGO)',
    buildTargets: [
      { id: 'cpu-win', label: 'Build Win (.exe)' },
      { id: 'cpu-wsl', label: 'Build WSL2' },
    ],
  },
  {
    key: 'gpu',
    title: 'GPU / FibTitan',
    subtitle: 'R0/R1 Windows + Workers C++20/CUDA WSL2',
    buildTargets: [
      { id: 'gpu-win', label: 'Build Win (.exe)' },
      { id: 'gpu-wsl', label: 'Build WSL2' },
      { id: 'gpu-cpu', label: 'Worker CPU' },
      { id: 'gpu-cuda', label: 'Worker CUDA' },
    ],
  },
  {
    key: 'colab',
    title: 'Colab / FibColab',
    subtitle: 'Orchestrateur distant opt-in CU',
    buildTargets: [
      { id: 'colab-win', label: 'Build Win (.exe)' },
      { id: 'colab-wsl', label: 'Build WSL2' },
    ],
  },
];

function renderEngineIcon(key: EngineCardSpec['key']): ReactElement {
  if (key === 'cpu') {
    return <CpuIcon className="text-info" />;
  }
  if (key === 'gpu') {
    return <GpuIcon className="text-accent" />;
  }
  return <CloudIcon className="text-warn" />;
}

function DoctorSnapshotCard({
  title,
  snapshot,
}: {
  title: string;
  snapshot: DoctorSnapshotDTO | undefined;
}): ReactElement {
  if (!snapshot) {
    return (
      <div className="empty-state">
        Aucune sonde disponible pour {title}. Lancez « Actualiser doctor (0 CU) ».
      </div>
    );
  }

  return (
    <div className="flex-col gap-3">
      <div className="flex-between gap-2">
        <strong className="text-sm">{title}</strong>
        <StatusBadge status={snapshot.ok ? 'ok' : 'warning'} label={snapshot.ok ? 'Sain' : 'Dégradé'} />
      </div>

      {snapshot.raw_error && (
        <div className="banner banner-warn">
          <span className="text-xs mono">{snapshot.raw_error}</span>
        </div>
      )}

      <dl className="kv-list">
        <div className="kv-item">
          <dt className="kv-key">Processeur</dt>
          <dd className="kv-val">
            {snapshot.cpu_model
              ? `${snapshot.cpu_model} (${snapshot.cpu_cores} cœurs)`
              : `${snapshot.cpu_cores} cœurs (${snapshot.os || 'local'})`}
          </dd>
        </div>
        <div className="kv-item">
          <dt className="kv-key">RAM libre / totale</dt>
          <dd className="kv-val">
            {formatBytes(snapshot.ram_free_bytes)} / {formatBytes(snapshot.ram_total_bytes)}
          </dd>
        </div>
        <div className="kv-item">
          <dt className="kv-key">GPU / VRAM libre</dt>
          <dd className="kv-val">
            {snapshot.gpu_name || 'Aucun GPU détecté'} · {formatBytes(snapshot.gpu_vram_free_bytes)} /{' '}
            {formatBytes(snapshot.gpu_vram_bytes)}
          </dd>
        </div>
        <div className="kv-item">
          <dt className="kv-key">Spill & Profil disque</dt>
          <dd className="kv-val mono">
            {snapshot.spill_dir || '—'} ({snapshot.spill_fs || '—'}) · Profil {snapshot.disk_profile || '—'}
          </dd>
        </div>
        <div className="kv-item">
          <dt className="kv-key">Disque libre (spill)</dt>
          <dd className="kv-val">{formatBytes(snapshot.disk_free_bytes)}</dd>
        </div>
        <div className="kv-item">
          <dt className="kv-key">Hôte /mnt/c & Workers</dt>
          <dd className="kv-val">
            {snapshot.wsl2_host_free_bytes ? formatBytes(snapshot.wsl2_host_free_bytes) : 'N/A'} ·{' '}
            {snapshot.workers_ready ? 'Workers prêts' : 'Workers manquants'}
          </dd>
        </div>
      </dl>
    </div>
  );
}

export function DashboardView(): ReactElement {
  const {
    health,
    discovery,
    doctor,
    colabStatus,
    jobs,
    refreshAll,
    refreshDoctor,
    triggerBuild,
    stopColab,
    navigate,
    setActiveJobId,
  } = useCockpit();
  const [busyBuild, setBusyBuild] = useState<BuildTarget | null>(null);
  const [refreshing, setRefreshing] = useState<boolean>(false);

  const recentComputeJobs = jobs.filter((j) => j.job_kind === 'compute').slice(0, 5);
  const activeSessions = colabStatus?.sessions ?? [];
  const orphans = colabStatus?.orphans ?? [];

  const handleBuild = async (target: BuildTarget): Promise<void> => {
    setBusyBuild(target);
    await triggerBuild(target);
    setBusyBuild(null);
  };

  const handleRefresh = async (): Promise<void> => {
    setRefreshing(true);
    await refreshAll();
    setRefreshing(false);
  };

  const engineEntries = discovery
    ? [discovery.engines.cpu, discovery.engines.gpu, discovery.engines.colab]
    : [];
  const readyEnginesCount = engineEntries.filter((e) => getEngineAvailability(e) === 'ready').length;
  const unbuiltEnginesCount = engineEntries.filter((e) => getEngineAvailability(e) === 'unbuilt').length;

  return (
    <div className="flex-col gap-4">
      <header className="view-header">
        <div>
          <h1 className="view-title">Tableau de bord — Poste de contrôle</h1>
          <p className="view-subtitle">
            Supervision locale 0 CU des moteurs CPU, GPU (Windows 11 + WSL2 ext4) et Google Colab.
          </p>
        </div>
        <div className="flex-row gap-2 flex-wrap">
          <button
            type="button"
            className="btn btn-secondary"
            onClick={() => void handleRefresh()}
            disabled={refreshing}
          >
            {refreshing ? 'Actualisation…' : 'Actualiser (0 CU)'}
          </button>
          <button type="button" className="btn btn-primary" onClick={() => navigate('studio')}>
            <StudioIcon />
            <span>Ouvrir le Studio comparatif</span>
          </button>
        </div>
      </header>

      <section className="kpi-strip" aria-label="Indicateurs clés">
        <article className="kpi-card">
          <span className="kpi-label">Moteurs prêts</span>
          <span className="kpi-value">{readyEnginesCount} / 3</span>
          <span className="kpi-meta">
            {unbuiltEnginesCount > 0 ? `${unbuiltEnginesCount} à compiler · ` : ''}
            WSL2 : {discovery?.wsl_available ? 'disponible' : 'absent'} · Go :{' '}
            {discovery?.go_available ? 'prêt' : 'absent'}
          </span>
        </article>
        <article className="kpi-card">
          <span className="kpi-label">Solde Google Colab</span>
          <span className="kpi-value text-accent">
            {colabStatus ? `${colabStatus.usage_balance_cu.toFixed(2)} CU` : '—'}
          </span>
          <span className="kpi-meta">
            {colabStatus?.scopes_valid ? 'ADC + 4 scopes valides' : 'Auth Colab à vérifier'}
          </span>
        </article>
        <article className="kpi-card">
          <span className="kpi-label">Sessions Colab / Orphelins</span>
          <span className={`kpi-value${orphans.length > 0 ? ' text-danger' : ''}`}>
            {activeSessions.length} / {orphans.length}
          </span>
          <span className="kpi-meta">
            Taux actif : {colabStatus ? `${colabStatus.usage_rate_cu_hour.toFixed(2)} CU/h` : '0,00 CU/h'}
          </span>
        </article>
        <article className="kpi-card">
          <span className="kpi-label">Serveur local</span>
          <span className="kpi-value">{health ? formatDurationMs(health.uptime_ms) : '—'}</span>
          <span className="kpi-meta mono">
            {health ? `v${health.version} · ${health.embedded_ui ? 'embed_web' : 'dev'}` : 'Hors ligne'}
          </span>
        </article>
      </section>

      <section className="grid-3" aria-label="Découverte et builds locaux des 3 moteurs">
        {ENGINE_CARDS.map((card) => {
          const info: EngineDiscoveryDTO | undefined = discovery?.engines[card.key];
          const avail = getEngineAvailability(info);
          const badgeStatus = avail === 'ready' ? 'ready' : avail === 'unbuilt' ? 'warning' : 'missing';
          const badgeLabel = avail === 'ready' ? 'Prêt' : avail === 'unbuilt' ? 'Non compilé' : 'Absent';
          return (
            <article key={card.key} className="card card-accent">
              <div className="card-header">
                <div>
                  <h2 className="card-title">
                    {renderEngineIcon(card.key)}
                    <span>{card.title}</span>
                  </h2>
                  <p className="card-subtitle">{card.subtitle}</p>
                </div>
                <StatusBadge status={badgeStatus} label={badgeLabel} />
              </div>

              <div className="binary-list">
                {(info?.binaries ?? []).length === 0 ? (
                  <p className="text-xs text-muted">Aucun binaire inspecté pour ce moteur.</p>
                ) : (
                  (info?.binaries ?? []).map((bin) => (
                    <div key={`${bin.id}-${bin.platform}`} className="binary-row">
                      <div className="flex-col truncate">
                        <span className="mono">{bin.id}</span>
                        <span className="text-muted truncate" title={bin.path}>
                          {bin.platform} · {bin.exists ? formatBytes(bin.size_bytes) : 'non compilé'}
                        </span>
                      </div>
                      <StatusBadge
                        status={bin.exists ? 'ok' : 'missing'}
                        label={bin.exists ? 'OK' : 'Absent'}
                      />
                    </div>
                  ))
                )}
              </div>

              <div className="build-grid" role="group" aria-label={`Builds locaux ${card.title}`}>
                {card.buildTargets.map((bt) => (
                  <button
                    key={bt.id}
                    type="button"
                    className="btn btn-secondary btn-sm"
                    onClick={() => void handleBuild(bt.id)}
                    disabled={busyBuild !== null}
                  >
                    {busyBuild === bt.id ? 'Build…' : bt.label}
                  </button>
                ))}
              </div>
            </article>
          );
        })}
      </section>

      <section className="split-panel" aria-label="Diagnostic matériel local et statut Google Colab">
        <article className="card">
          <div className="card-header">
            <div>
              <h2 className="card-title">Diagnostic matériel local (doctor — 0 CU)</h2>
              <p className="card-subtitle">
                Windows 11 natif + WSL2 ext4 (<code>--spill-dir /var/tmp</code>, RTX 5080 VRAM, profil disque A/B)
              </p>
            </div>
            <button type="button" className="btn btn-ghost btn-sm" onClick={() => void refreshDoctor()}>
              Relancer doctor
            </button>
          </div>

          <DoctorSnapshotCard title="Windows 11 natif" snapshot={doctor?.local_windows} />
          <DoctorSnapshotCard title="WSL2 Ubuntu (/var/tmp ext4)" snapshot={doctor?.local_wsl} />

          {(doctor?.warnings ?? []).length > 0 && (
            <div className="banner banner-warn">
              <div className="banner-body">
                <strong className="banner-title">Avertissements doctor</strong>
                <ul className="text-xs">
                  {(doctor?.warnings ?? []).map((w, i) => (
                    <li key={i}>• {w}</li>
                  ))}
                </ul>
              </div>
            </div>
          )}
        </article>

        <article className="card">
          <div className="card-header">
            <div>
              <h2 className="card-title">Statut Google Colab (0 CU)</h2>
              <p className="card-subtitle">
                Sonde <code>fibcolab auth-check --json</code> sans aucune allocation distante
              </p>
            </div>
            <StatusBadge
              status={colabStatus?.ok ? 'ok' : 'warning'}
              label={colabStatus?.ok ? 'Auth valide' : 'Non configuré'}
            />
          </div>

          {colabStatus ? (
            <dl className="kv-list">
              <div className="kv-item">
                <dt className="kv-key">Compte / Mode</dt>
                <dd className="kv-val">
                  {colabStatus.email || '—'} ({colabStatus.auth_mode || 'adc'})
                </dd>
              </div>
              <div className="kv-item">
                <dt className="kv-key">CLI google-colab-cli</dt>
                <dd className="kv-val mono">{colabStatus.colab_version || '—'}</dd>
              </div>
              <div className="kv-item">
                <dt className="kv-key">Solde CU disponible</dt>
                <dd className="kv-val text-accent">{colabStatus.usage_balance_cu.toFixed(2)} CU</dd>
              </div>
              <div className="kv-item">
                <dt className="kv-key">Scopes ADC</dt>
                <dd className="kv-val">
                  {colabStatus.scopes_valid
                    ? '4/4 scopes valides'
                    : `Manquants : ${(colabStatus.missing_scopes ?? []).join(', ') || 'non vérifiés'}`}
                </dd>
              </div>
            </dl>
          ) : (
            <div className="empty-state">Aucune donnée Colab reçue pour le moment.</div>
          )}

          {orphans.length > 0 && (
            <div className="banner banner-danger" role="alert">
              <div className="banner-body">
                <strong className="banner-title">
                  {orphans.length} session(s) orpheline(s) détectée(s)
                </strong>
                <span className="text-xs">
                  Sessions : {orphans.map((o) => o.name).join(', ')}
                </span>
              </div>
              <button
                type="button"
                className="btn btn-danger btn-sm"
                onClick={() => void stopColab({ scope: 'orphans' })}
              >
                Purger orphelins (0 CU)
              </button>
            </div>
          )}

          <div className="flex-row gap-2 flex-wrap">
            <button type="button" className="btn btn-secondary btn-sm" onClick={() => navigate('colab')}>
              Panneau expert Colab
            </button>
            {activeSessions.length > 0 && (
              <button
                type="button"
                className="btn btn-danger-outline btn-sm"
                onClick={() => void stopColab({ scope: 'all' })}
              >
                Arrêt d&apos;urgence (Stop all)
              </button>
            )}
          </div>
        </article>
      </section>

      <section className="card" aria-label="5 derniers jobs mathématiques">
        <div className="card-header">
          <div>
            <h2 className="card-title">5 derniers jobs mathématiques</h2>
            <p className="card-subtitle">Hors jobs de build local · précision BigInt conservée</p>
          </div>
          <button type="button" className="btn btn-ghost btn-sm" onClick={() => navigate('history')}>
            Voir tout l&apos;historique
          </button>
        </div>

        {recentComputeJobs.length === 0 ? (
          <div className="empty-state">
            Aucun calcul récent. Lancez un premier essai dans le Studio comparatif.
          </div>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Job</th>
                  <th>Indice N</th>
                  <th>Cibles</th>
                  <th>Statut</th>
                  <th>Durée</th>
                  <th>Preuve</th>
                  <th>Action</th>
                </tr>
              </thead>
              <tbody>
                {recentComputeJobs.map((job) => (
                  <tr key={job.job_id}>
                    <td className="mono text-xs">{job.job_id}</td>
                    <td className="mono tabular-nums">{formatJobInputSpec(job, 'plain')}</td>
                    <td className="mono text-xs">{job.targets.map((t) => t.target_id).join(', ')}</td>
                    <td>
                      <StatusBadge status={job.status} />
                    </td>
                    <td className="mono tabular-nums">{formatDurationMs(job.elapsed_ms)}</td>
                    <td>
                      <ProofBadge status={job.targets[0]?.proof_status} />
                    </td>
                    <td>
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm"
                        onClick={() => {
                          setActiveJobId(job.job_id);
                          navigate('studio');
                        }}
                      >
                        Ouvrir
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}
