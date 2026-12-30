import { useCallback, useEffect, useMemo, useState, type ReactElement } from 'react';
import { MerkleProofTree } from '../components/MerkleProofTree';
import { ProofBadge } from '../components/ProofBadge';
import { StatusBadge } from '../components/StatusBadge';
import { useCockpit } from '../context/CockpitContext';
import { formatBytes, formatDurationMs, formatUint64Grouped } from '../lib/bigint';
import { MERKLE_CHUNK_OPTIONS } from '../lib/validators';
import type {
  ArtifactItemDTO,
  ArtifactScope,
  ArtifactsListDTO,
  CompareCertsResponseDTO,
  TitanCertDTO,
  VerifyRequest,
  VerifyResponseDTO,
} from '../types/api';

export function VerifyView(): ReactElement {
  const { api, reportError, announce } = useCockpit();

  const [artifacts, setArtifacts] = useState<ArtifactsListDTO>({
    certs: [],
    exports: [],
    contracts: [],
  });
  const [activeScope, setActiveScope] = useState<ArtifactScope>('certs');
  const [selected, setSelected] = useState<ArtifactItemDTO | null>(null);
  const [verifier, setVerifier] = useState<'fibtitan' | 'fibcalc'>('fibtitan');
  const [challengePrimes, setChallengePrimes] = useState<number>(16);
  const [merkleChunk, setMerkleChunk] = useState<string>('16M');
  const [merkleRoot, setMerkleRoot] = useState<string>('');
  const [verifyMerkleChunkIdx, setVerifyMerkleChunkIdx] = useState<string>('');
  const [requireEd25519, setRequireEd25519] = useState<boolean>(false);
  const [verifyResult, setVerifyResult] = useState<VerifyResponseDTO | null>(null);
  const [verifying, setVerifying] = useState<boolean>(false);

  const [leftCert, setLeftCert] = useState<string>('');
  const [rightCert, setRightCert] = useState<string>('');
  const [compareResult, setCompareResult] = useState<CompareCertsResponseDTO | null>(null);
  const [comparing, setComparing] = useState<boolean>(false);
  const [downloadingId, setDownloadingId] = useState<string | null>(null);

  const loadArtifacts = useCallback(async () => {
    try {
      const list = await api.listArtifacts();
      setArtifacts({
        certs: list.certs ?? [],
        exports: list.exports ?? [],
        contracts: list.contracts ?? [],
      });
      if ((list.certs ?? []).length > 0 && !leftCert) {
        setLeftCert(list.certs[0]?.id ?? '');
      }
      if ((list.certs ?? []).length > 1 && !rightCert) {
        setRightCert(list.certs[1]?.id ?? '');
      }
    } catch (err) {
      reportError(err, 'Impossible de lister les artefacts confinés.');
    }
  }, [api, leftCert, rightCert, reportError]);

  useEffect(() => {
    void loadArtifacts();
  }, [loadArtifacts]);

  const currentItems = useMemo(() => artifacts[activeScope], [artifacts, activeScope]);

  const handleVerify = async (item: ArtifactItemDTO): Promise<void> => {
    setSelected(item);
    setVerifying(true);
    setVerifyResult(null);
    try {
      const req: VerifyRequest = {
        scope: item.scope,
        id: item.id,
        verifier,
        challenge_primes: challengePrimes,
        merkle_chunk: merkleChunk,
        require_ed25519: requireEd25519,
      };
      if (merkleRoot.trim()) {
        req.merkle_root = merkleRoot.trim();
      }
      if (
        verifier === 'fibtitan' &&
        merkleChunk !== '0' &&
        verifyMerkleChunkIdx.trim() &&
        /^[0-9]+$/.test(verifyMerkleChunkIdx.trim())
      ) {
        req.verify_merkle_chunk = verifyMerkleChunkIdx.trim();
      }
      const res = await api.verifyArtifact(req);
      setVerifyResult(res);
      announce(
        res.ok
          ? `Vérification ${verifier} réussie pour ${item.id}.`
          : `Échec de vérification pour ${item.id} (${res.error_code}).`,
      );
    } catch (err) {
      reportError(err, `Échec de vérification de ${item.id}.`);
    } finally {
      setVerifying(false);
    }
  };

  const handleCompare = async (): Promise<void> => {
    if (!leftCert || !rightCert) {
      return;
    }
    setComparing(true);
    setCompareResult(null);
    try {
      const res = await api.compareCerts({
        left_scope: 'certs',
        left_id: leftCert,
        right_scope: 'certs',
        right_id: rightCert,
      });
      setCompareResult(res);
      announce(res.match ? 'Comparaison de certificats : MATCH.' : 'Comparaison de certificats : MISMATCH.');
    } catch (err) {
      reportError(err, 'Échec de comparaison des certificats.');
    } finally {
      setComparing(false);
    }
  };

  const handleDownloadTicket = async (item: ArtifactItemDTO): Promise<void> => {
    setDownloadingId(`${item.scope}:${item.id}`);
    try {
      const ticket = await api.createArtifactTicket(item.scope, item.id);
      const link = document.createElement('a');
      link.href = ticket.download_url;
      link.download = item.id;
      link.rel = 'noopener';
      document.body.appendChild(link);
      link.click();
      document.body.removeChild(link);
      announce(`Téléchargement par ticket 30s lancé pour ${item.id}.`);
    } catch (err) {
      reportError(err, `Impossible d'émettre un ticket de téléchargement pour ${item.id}.`);
    } finally {
      setDownloadingId(null);
    }
  };

  const cert: TitanCertDTO | undefined = selected?.preview ?? verifyResult?.details;
  const lowLimbs = cert?.low_limbs ?? [];
  const topLimbs = cert?.top_limbs ?? [];
  const lucasLowLimbs = cert?.lucas_low_limbs ?? [];
  const lucasTopLimbs = cert?.lucas_top_limbs ?? [];
  const lucasResidues = cert?.lucas_residues ?? [];
  const previewPrimes = cert?.challenge_primes ?? [];
  const previewResidues = cert?.residues ?? [];
  const verifySequence = verifyResult?.sequence ?? (selected?.kind === 'lucc' ? 'lucas' : 'fib');
  const certSequence = cert?.sequence ?? (selected?.kind === 'lucc' ? 'lucas' : 'fib');

  return (
    <div className="flex-col gap-4">
      <header className="view-header">
        <div>
          <h1 className="view-title">Vérification &amp; Artefacts confinés</h1>
          <p className="view-subtitle">
            Explorateur <code>os.Root</code> (<code>certs/</code>, <code>exports/</code>, <code>contracts/</code> RO), vérificateurs <code>fibtitan</code> / <code>fibcalc</code> et comparateur croisé (0 CU).
          </p>
        </div>
        <button type="button" className="btn btn-secondary btn-sm" onClick={() => void loadArtifacts()}>
          Actualiser la liste
        </button>
      </header>

      <section className="card card-accent" aria-label="Explorateur d'artefacts confinés">
        <div className="card-header">
          <div className="tab-bar" role="tablist" aria-label="Portées d'artefacts">
            {(
              [
                ['certs', `Certificats (${artifacts.certs.length})`],
                ['exports', `Exports .fibc / .lucc (${artifacts.exports.length})`],
                ['contracts', `Contrats dorés RO (${artifacts.contracts.length})`],
              ] as const
            ).map(([scope, label]) => (
              <button
                key={scope}
                type="button"
                role="tab"
                aria-selected={activeScope === scope}
                className={`tab-btn${activeScope === scope ? ' tab-btn-active' : ''}`}
                onClick={() => setActiveScope(scope)}
              >
                {label}
              </button>
            ))}
          </div>
          <span className="text-xs text-muted">Téléchargement par ticket à usage unique (30s)</span>
        </div>

        <div className="form-grid-3">
          <div className="field">
            <label className="field-label" htmlFor="verify-engine">
              <span>Vérificateur</span>
            </label>
            <select
              id="verify-engine"
              className="select mono"
              value={verifier}
              onChange={(e) => setVerifier(e.target.value as 'fibtitan' | 'fibcalc')}
            >
              <option value="fibtitan">fibtitan verify --json</option>
              <option value="fibcalc">fibcalc -verify (inclut boundary_sha256)</option>
            </select>
          </div>
          <div className="field">
            <label className="field-label" htmlFor="verify-merkle">
              <span>--merkle-chunk</span>
            </label>
            <select
              id="verify-merkle"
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
            <label className="field-label" htmlFor="verify-primes">
              <span>Challenge primes</span>
            </label>
            <input
              id="verify-primes"
              type="number"
              min={16}
              max={32}
              className="input mono tabular-nums"
              value={challengePrimes}
              onChange={(e) => setChallengePrimes(Number(e.target.value))}
            />
          </div>
        </div>

        <div className="form-grid-3">
          <div className="field">
            <label className="field-label" htmlFor="verify-merkle-root">
              <span>Racine Merkle attendue (optionnel)</span>
            </label>
            <input
              id="verify-merkle-root"
              type="text"
              className="input mono"
              value={merkleRoot}
              onChange={(e) => setMerkleRoot(e.target.value)}
              placeholder="SHA-256 64 hex"
            />
          </div>
          <div className="field">
            <label className="field-label" htmlFor="verify-merkle-chunk-idx">
              <span>--verify-merkle-chunk (index bloc)</span>
            </label>
            <input
              id="verify-merkle-chunk-idx"
              type="text"
              className="input mono tabular-nums"
              value={verifyMerkleChunkIdx}
              onChange={(e) => setVerifyMerkleChunkIdx(e.target.value)}
              disabled={verifier === 'fibcalc' || merkleChunk === '0'}
              placeholder={
                verifier === 'fibcalc' || merkleChunk === '0'
                  ? 'Réservé à fibtitan (--merkle-chunk > 0)'
                  : 'Optionnel (entier ≥ 0)'
              }
            />
          </div>
          <div className="field">
            <span className="field-label">Signature Ed25519</span>
            <label className="checkbox-row">
              <input
                type="checkbox"
                className="checkbox-input"
                checked={requireEd25519}
                onChange={(e) => setRequireEd25519(e.target.checked)}
              />
              <span>Exiger signature Ed25519</span>
            </label>
          </div>
        </div>

        {currentItems.length === 0 ? (
          <div className="empty-state">Aucun artefact dans la portée « {activeScope} ».</div>
        ) : (
          <div className="table-wrap">
            <table className="data-table verify-table">
              <thead>
                <tr>
                  <th>Identifiant</th>
                  <th>Type</th>
                  <th>Taille</th>
                  <th>Modifié</th>
                  <th>Actions</th>
                </tr>
              </thead>
              <tbody>
                {currentItems.map((item) => (
                  <tr key={`${item.scope}:${item.id}`}>
                    <td className="mono text-xs verify-id-cell" title={item.id}>
                      {item.id}
                    </td>
                    <td>
                      <span className="badge badge-muted mono">{item.kind}</span>
                    </td>
                    <td className="mono tabular-nums nowrap">{formatBytes(item.size_bytes)}</td>
                    <td className="mono text-xs verify-mod-cell">{item.mod_time}</td>
                    <td>
                      <div className="verify-actions">
                        <button
                          type="button"
                          className="btn btn-ghost btn-sm"
                          onClick={() => setSelected(item)}
                        >
                          Inspecter
                        </button>
                        <button
                          type="button"
                          className="btn btn-primary btn-sm"
                          onClick={() => void handleVerify(item)}
                          disabled={verifying}
                        >
                          Vérifier
                        </button>
                        <button
                          type="button"
                          className="btn btn-secondary btn-sm"
                          onClick={() => void handleDownloadTicket(item)}
                          disabled={downloadingId === `${item.scope}:${item.id}`}
                        >
                          {downloadingId === `${item.scope}:${item.id}` ? 'Ticket…' : 'Télécharger (30s)'}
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

      {verifyResult && (
        <section className="card" aria-label="Résultat de vérification cryptographique">
          <div className="card-header">
            <h2 className="card-title">
              Résultat <code>{verifyResult.verifier}</code> — <code className="mono">{verifyResult.id}</code>
            </h2>
            <div className="flex-row gap-2 flex-wrap">
              <span className="badge badge-info mono">Sequence: {verifySequence}</span>
              {verifyResult.lucas_identity_ok !== undefined && (
                <StatusBadge
                  status={verifyResult.lucas_identity_ok ? 'ok' : 'failed'}
                  label={verifyResult.lucas_identity_ok ? 'Pell Identity OK' : 'Pell Identity FAIL'}
                />
              )}
              <StatusBadge status={verifyResult.ok ? 'ok' : 'failed'} label={verifyResult.ok ? 'Valide' : verifyResult.error_code} />
              <ProofBadge status={verifyResult.status} />
            </div>
          </div>

          <dl className="kv-list">
            <div className="kv-item">
              <dt className="kv-key">Indice N (BigInt)</dt>
              <dd className="kv-val mono">{formatUint64Grouped(verifyResult.n)}</dd>
            </div>
            <div className="kv-item">
              <dt className="kv-key">bitlen / limbs</dt>
              <dd className="kv-val mono">
                {verifyResult.bitlen !== undefined || verifyResult.limbs !== undefined
                  ? `${formatUint64Grouped(verifyResult.bitlen)} / ${formatUint64Grouped(verifyResult.limbs)}`
                  : `${formatUint64Grouped(verifyResult.lucas_bitlen)} / ${formatUint64Grouped(verifyResult.lucas_limbs)}`}
              </dd>
            </div>
            <div className="kv-item">
              <dt className="kv-key">sci / Durée</dt>
              <dd className="kv-val mono">
                {verifyResult.sci && verifyResult.lucas_sci
                  ? `F=${verifyResult.sci} · L=${verifyResult.lucas_sci}`
                  : verifyResult.sci || verifyResult.lucas_sci || '—'}{' '}
                · {formatDurationMs(verifyResult.elapsed_ms)}
              </dd>
            </div>
            <div className="kv-item">
              <dt className="kv-key">Merkle / Ed25519</dt>
              <dd className="kv-val">
                Merkle : {verifyResult.merkle_verified === undefined ? 'N/A' : verifyResult.merkle_verified ? 'Vérifié' : 'Non vérifié'} ·
                Ed25519 : {verifyResult.ed25519_verified === undefined ? 'N/A' : verifyResult.ed25519_verified ? 'Valide' : 'Absent/Invalide'}
              </dd>
            </div>
          </dl>

          {verifyResult.fibc_sha256 && (
            <div className="field">
              <span className="field-label">fibc_sha256</span>
              <div className="hash-box">{verifyResult.fibc_sha256}</div>
            </div>
          )}
          {verifyResult.boundary_sha256 && (
            <div className="field">
              <span className="field-label">boundary_sha256</span>
              <div className="hash-box">{verifyResult.boundary_sha256}</div>
            </div>
          )}
          {verifyResult.merkle_root_sha256 && (
            <div className="field">
              <span className="field-label">merkle_root_sha256</span>
              <div className="hash-box">{verifyResult.merkle_root_sha256}</div>
            </div>
          )}
          {verifyResult.lucc_sha256 && (
            <div className="field">
              <span className="field-label">lucc_sha256</span>
              <div className="hash-box">{verifyResult.lucc_sha256}</div>
            </div>
          )}
          {verifyResult.lucas_boundary_sha256 && (
            <div className="field">
              <span className="field-label">lucas_boundary_sha256</span>
              <div className="hash-box">{verifyResult.lucas_boundary_sha256}</div>
            </div>
          )}
          {verifyResult.lucas_merkle_root_sha256 && (
            <div className="field">
              <span className="field-label">lucas_merkle_root_sha256</span>
              <div className="hash-box">{verifyResult.lucas_merkle_root_sha256}</div>
            </div>
          )}
          {verifyResult.merkle_proof && <MerkleProofTree proof={verifyResult.merkle_proof} />}
          {verifyResult.error && <p className="field-error">{verifyResult.error}</p>}
        </section>
      )}

      <section className="split-panel">
        <article className="card" aria-label="Comparaison croisée de certificats">
          <div className="card-header">
            <div>
              <h2 className="card-title">Comparaison croisée (fibcalc -compare-cert)</h2>
              <p className="card-subtitle">
                Exécute toujours <code>fibcalc -verify &lt;c1&gt; -compare-cert &lt;c2&gt; -machine</code> sans <code>-q</code>.
              </p>
            </div>
          </div>

          <div className="form-grid-2">
            <div className="field">
              <label className="field-label" htmlFor="compare-left">
                <span>Certificat gauche</span>
              </label>
              <select
                id="compare-left"
                className="select mono"
                value={leftCert}
                onChange={(e) => setLeftCert(e.target.value)}
              >
                <option value="">Choisir un certificat…</option>
                {artifacts.certs.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.id}
                  </option>
                ))}
              </select>
            </div>
            <div className="field">
              <label className="field-label" htmlFor="compare-right">
                <span>Certificat droit</span>
              </label>
              <select
                id="compare-right"
                className="select mono"
                value={rightCert}
                onChange={(e) => setRightCert(e.target.value)}
              >
                <option value="">Choisir un certificat…</option>
                {artifacts.certs.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.id}
                  </option>
                ))}
              </select>
            </div>
          </div>

          <button
            type="button"
            className="btn btn-primary"
            onClick={() => void handleCompare()}
            disabled={comparing || !leftCert || !rightCert}
          >
            {comparing ? 'Comparaison…' : 'Comparer les 2 certificats (0 CU)'}
          </button>

          {compareResult && (
            <div className="flex-col gap-3">
              <div className="flex-between">
                <StatusBadge
                  status={compareResult.match ? 'ok' : 'failed'}
                  label={compareResult.match ? 'MATCH' : `MISMATCH (${compareResult.error_code})`}
                />
                <span className="mono text-xs tabular-nums">
                  {formatDurationMs(compareResult.elapsed_ms)}
                </span>
              </div>

              {(compareResult.diffs ?? []).length > 0 && (
                <div className="diff-list">
                  {compareResult.diffs.map((d, i) => (
                    <div key={`${d.field}-${i}`} className="diff-item">
                      <strong>{d.field}</strong> : {d.left} ≠ {d.right}
                    </div>
                  ))}
                </div>
              )}

              {compareResult.raw_output && (
                <pre className="hash-box">{compareResult.raw_output}</pre>
              )}
            </div>
          )}
        </article>

        <article className="card" aria-label="Inspecteur visuel TitanCert v1.1">
          <div className="card-header">
            <div>
              <h2 className="card-title">Inspecteur TitanCert v1.1 / v1.2 (BigInt)</h2>
              {selected && <p className="card-subtitle mono break-all">{selected.id}</p>}
            </div>
            <div className="flex-row gap-2 flex-wrap">
              {cert && <span className="badge badge-info mono">Sequence: {certSequence}</span>}
              {cert?.lucas_identity_ok !== undefined && (
                <StatusBadge
                  status={cert.lucas_identity_ok ? 'ok' : 'failed'}
                  label={cert.lucas_identity_ok ? 'Pell Identity OK' : 'Pell Identity FAIL'}
                />
              )}
              {selected && <span className="badge badge-accent mono">{selected.kind}</span>}
            </div>
          </div>

          {!cert ? (
            <div className="empty-state">
              Cliquez sur « Inspecter » sur un certificat pour examiner ses empreintes et résidus en précision BigInt.
            </div>
          ) : (
            <div className="flex-col gap-3">
              <div className="cert-grid">
                <div className="kv-item">
                  <span className="kv-key">n (BigInt)</span>
                  <span className="kv-val mono">{formatUint64Grouped(cert.n)}</span>
                </div>
                {certSequence !== 'lucas' && (
                  <div className="kv-item">
                    <span className="kv-key">bitlen / limbs</span>
                    <span className="kv-val mono">
                      {formatUint64Grouped(cert.bitlen)} / {formatUint64Grouped(cert.limbs)}
                    </span>
                  </div>
                )}
                {cert.lucas_bitlen !== undefined && (
                  <div className="kv-item">
                    <span className="kv-key">lucas_bitlen / lucas_limbs</span>
                    <span className="kv-val mono">
                      {formatUint64Grouped(cert.lucas_bitlen)} / {formatUint64Grouped(cert.lucas_limbs)}
                    </span>
                  </div>
                )}
                {certSequence !== 'lucas' && (
                  <div className="kv-item">
                    <span className="kv-key">sci</span>
                    <span className="kv-val mono">{cert.sci || '—'}</span>
                  </div>
                )}
                {cert.lucas_sci && (
                  <div className="kv-item">
                    <span className="kv-key">lucas_sci</span>
                    <span className="kv-val mono">{cert.lucas_sci}</span>
                  </div>
                )}
                <div className="kv-item">
                  <span className="kv-key">Version / Moteur / Régime</span>
                  <span className="kv-val mono">
                    {cert.cert_version || 'v1.1'} (p{cert.protocol_version}) · {cert.engine} · {cert.regime}
                  </span>
                </div>
                <div className="kv-item">
                  <span className="kv-key">Cassini / Step-Mod</span>
                  <span className="kv-val">
                    {cert.parent_cassini_ok ? 'OK' : 'Non'} · {cert.step_mod_ok ? 'OK' : 'Non'}
                  </span>
                </div>
                <div className="kv-item">
                  <span className="kv-key">Bloc Merkle</span>
                  <span className="kv-val mono">{formatBytes(cert.merkle_chunk_bytes)}</span>
                </div>
              </div>

              {cert.fibc_sha256 && (
                <div className="field">
                  <span className="field-label">fibc_sha256</span>
                  <div className="hash-box">{cert.fibc_sha256}</div>
                </div>
              )}
              {cert.boundary_sha256 && (
                <div className="field">
                  <span className="field-label">boundary_sha256</span>
                  <div className="hash-box">{cert.boundary_sha256}</div>
                </div>
              )}
              {cert.merkle_root_sha256 && (
                <div className="field">
                  <span className="field-label">merkle_root_sha256</span>
                  <div className="hash-box">{cert.merkle_root_sha256}</div>
                </div>
              )}
              {cert.lucc_sha256 && (
                <div className="field">
                  <span className="field-label">lucc_sha256</span>
                  <div className="hash-box">{cert.lucc_sha256}</div>
                </div>
              )}
              {cert.lucas_boundary_sha256 && (
                <div className="field">
                  <span className="field-label">lucas_boundary_sha256</span>
                  <div className="hash-box">{cert.lucas_boundary_sha256}</div>
                </div>
              )}
              {cert.lucas_merkle_root_sha256 && (
                <div className="field">
                  <span className="field-label">lucas_merkle_root_sha256</span>
                  <div className="hash-box">{cert.lucas_merkle_root_sha256}</div>
                </div>
              )}

              {lowLimbs.length > 0 && (
                <div className="field">
                  <span className="field-label">low_limbs ({lowLimbs.length})</span>
                  <div className="hash-box">{lowLimbs.join(', ')}</div>
                </div>
              )}
              {topLimbs.length > 0 && (
                <div className="field">
                  <span className="field-label">top_limbs ({topLimbs.length})</span>
                  <div className="hash-box">{topLimbs.join(', ')}</div>
                </div>
              )}
              {lucasLowLimbs.length > 0 && (
                <div className="field">
                  <span className="field-label">lucas_low_limbs ({lucasLowLimbs.length})</span>
                  <div className="hash-box">{lucasLowLimbs.join(', ')}</div>
                </div>
              )}
              {lucasTopLimbs.length > 0 && (
                <div className="field">
                  <span className="field-label">lucas_top_limbs ({lucasTopLimbs.length})</span>
                  <div className="hash-box">{lucasTopLimbs.join(', ')}</div>
                </div>
              )}
              {previewPrimes.length > 0 && (
                <div className="field">
                  <span className="field-label">challenge_primes / residues ({previewPrimes.length})</span>
                  <div className="hash-box">
                    {previewPrimes
                      .map((p, idx) => {
                        const fibR = previewResidues[idx];
                        const lucasR = lucasResidues[idx];
                        if (fibR !== undefined && lucasR !== undefined) {
                          return `${p} → F:${fibR}, L:${lucasR}`;
                        }
                        return `${p} → ${fibR ?? lucasR ?? '—'}`;
                      })
                      .join(' | ')}
                  </div>
                </div>
              )}
            </div>
          )}
        </article>
      </section>
    </div>
  );
}
