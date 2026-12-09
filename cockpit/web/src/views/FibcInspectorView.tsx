import { useCallback, useEffect, useState } from "react";
import { ApiError, cockpitApi } from "../api/client";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { ModalDialog } from "../components/ModalDialog";
import { StatusBadge } from "../components/StatusBadge";
import { useCockpitState } from "../hooks/useCockpitState";
import { formatBytesIEC, formatUint64Grouped } from "../lib/format";
import { FIBGPU_PARITY_MAX_N, validateUint64 } from "../lib/validators";
import type {
  ErrorCode,
  FibcFileEntry,
  FibcFrameSummary,
  FibcInspectResponse,
  StorageSummary,
} from "../types/api";

const DEFAULT_PAGE_SIZE = 200;

export function FibcInspectorView() {
  const { setActiveJobId, announcePolite, announceAssertive } =
    useCockpitState();

  const [files, setFiles] = useState<FibcFileEntry[]>([]);
  const [selectedFileKey, setSelectedFileKey] = useState("");
  const [uploadedFile, setUploadedFile] = useState<File | null>(null);
  const [dragActive, setDragActive] = useState(false);

  const [inspectResult, setInspectResult] =
    useState<FibcInspectResponse | null>(null);
  const [selectedFrameIdx, setSelectedFrameIdx] = useState(0);
  const [page, setPage] = useState(1);
  const [filterN, setFilterN] = useState("");
  const [sciPrecision, setSciPrecision] = useState(7);
  const [liveSci, setLiveSci] = useState<string | null>(null);

  const [loading, setLoading] = useState(false);
  const [verifying, setVerifying] = useState(false);
  const [verifyJobId, setVerifyJobId] = useState<string | null>(null);
  const [error, setError] = useState<{
    code: ErrorCode;
    message: string;
  } | null>(null);

  // Stockage exports/ & modale de purge (FR-HIST-04 MVP)
  const [storage, setStorage] = useState<StorageSummary | null>(null);
  const [purgeModalOpen, setPurgeModalOpen] = useState(false);
  const [purging, setPurging] = useState(false);

  const loadFilesAndStorage = useCallback(async () => {
    try {
      const [filesRes, storageRes] = await Promise.all([
        cockpitApi.listFibcFiles(),
        cockpitApi.getStorage().catch(() => null),
      ]);
      setFiles(filesRes.files ?? []);
      setStorage(storageRes);
    } catch {
      // keep empty state
    }
  }, []);

  useEffect(() => {
    void loadFilesAndStorage();
  }, [loadFilesAndStorage]);

  const inspectFileEntry = useCallback(
    async (
      entry: FibcFileEntry,
      targetPage = 1,
      nFilter = filterN,
      precision = sciPrecision,
    ) => {
      setLoading(true);
      setError(null);
      setLiveSci(null);
      try {
        const res = await cockpitApi.inspectFibcRef({
          file_id: entry.id,
          source: entry.source,
          page: targetPage,
          page_size: DEFAULT_PAGE_SIZE,
          precision,
          filter_n: nFilter.trim() || undefined,
        });
        setInspectResult(res);
        setPage(res.page);
        setSelectedFrameIdx(0);
      } catch (err) {
        if (err instanceof ApiError) {
          setError({ code: err.code, message: err.message });
        } else {
          setError({
            code: "ERR_VERIFY_FAILED",
            message:
              err instanceof Error ? err.message : "Erreur d'inspection FIBC",
          });
        }
      } finally {
        setLoading(false);
      }
    },
    [filterN, sciPrecision],
  );

  const inspectUploaded = useCallback(
    async (
      file: File,
      targetPage = 1,
      nFilter = filterN,
      precision = sciPrecision,
    ) => {
      setLoading(true);
      setError(null);
      setLiveSci(null);
      try {
        const res = await cockpitApi.inspectFibcUpload(file, {
          filename: file.name,
          page: targetPage,
          page_size: DEFAULT_PAGE_SIZE,
          precision,
          filter_n: nFilter.trim() || undefined,
        });
        setInspectResult(res);
        setPage(res.page);
        setSelectedFrameIdx(0);
      } catch (err) {
        if (err instanceof ApiError) {
          setError({ code: err.code, message: err.message });
        } else {
          setError({
            code: "ERR_VERIFY_FAILED",
            message:
              err instanceof Error ? err.message : "Erreur d'upload FIBC",
          });
        }
      } finally {
        setLoading(false);
      }
    },
    [filterN, sciPrecision],
  );

  const selectedEntry =
    files.find((f) => `${f.source}:${f.id}` === selectedFileKey) ?? null;

  const handleSelectChange = (key: string) => {
    setSelectedFileKey(key);
    setUploadedFile(null);
    const entry = files.find((f) => `${f.source}:${f.id}` === key);
    if (entry) {
      void inspectFileEntry(entry, 1);
    }
  };

  const handleFileDrop = (file: File | undefined) => {
    if (!file) return;
    setUploadedFile(file);
    setSelectedFileKey("");
    void inspectUploaded(file, 1);
  };

  const handlePageChange = (nextPage: number) => {
    if (selectedEntry) {
      void inspectFileEntry(selectedEntry, nextPage);
    } else if (uploadedFile) {
      void inspectUploaded(uploadedFile, nextPage);
    }
  };

  const handleApplyFilter = (e: React.FormEvent) => {
    e.preventDefault();
    if (selectedEntry) {
      void inspectFileEntry(selectedEntry, 1, filterN);
    } else if (uploadedFile) {
      void inspectUploaded(uploadedFile, 1, filterN);
    }
  };

  const visibleFrames = inspectResult
    ? filterN.trim()
      ? inspectResult.frames.filter((f) => f.n === filterN.trim())
      : inspectResult.frames
    : [];

  const activeFrame: FibcFrameSummary | null =
    visibleFrames[selectedFrameIdx] ?? visibleFrames[0] ?? null;

  const handlePrecisionChange = async (nextPrecision: number) => {
    setSciPrecision(nextPrecision);
    if (!activeFrame) return;
    try {
      const resp = await cockpitApi.computeFibcSci({
        bitlen: activeFrame.bitlen,
        top_limbs: activeFrame.top_limbs,
        precision: nextPrecision,
      });
      setLiveSci(resp.sci);
    } catch {
      // keep previous sci
    }
  };

  const parityAllowed = (() => {
    if (!activeFrame) return false;
    const parsed = validateUint64(activeFrame.n);
    if (!parsed.ok) return false;
    return parsed.value <= FIBGPU_PARITY_MAX_N;
  })();

  const handleVerify = async (parity: boolean) => {
    if (!selectedEntry) return;
    setVerifying(true);
    setError(null);
    try {
      const accepted = await cockpitApi.verifyFibc({
        file_id: selectedEntry.id,
        source: selectedEntry.source,
        parity,
      });
      setVerifyJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite(
        parity
          ? "Vérification fibgpu verify --parity lancée."
          : "Vérification fibgpu verify lancée.",
      );
    } catch (err) {
      if (err instanceof ApiError) {
        setError({ code: err.code, message: err.message });
      }
    } finally {
      setVerifying(false);
    }
  };

  const handleConfirmPurgeExports = async () => {
    setPurging(true);
    setError(null);
    try {
      const res = await cockpitApi.purgeStorage({ scope: "exports" });
      setPurgeModalOpen(false);
      announcePolite(
        `Purge exports/ effectuée (${res.deleted_files} fichier(s), ${formatBytesIEC(res.freed_bytes)} libérés).`,
      );
      await loadFilesAndStorage();
    } catch (err) {
      const msg =
        err instanceof Error ? err.message : "Échec de la purge exports/";
      setError({ code: "ERR_RUNTIME_IO", message: msg });
      announceAssertive(msg);
    } finally {
      setPurging(false);
    }
  };

  const totalPages = inspectResult
    ? Math.max(1, Math.ceil(inspectResult.total_frames / inspectResult.page_size))
    : 1;

  const exportsBucket = storage?.buckets.find((b) => b.name === "exports");
  const oracleEntry = files.find((f) => f.name.includes("oracle.fibc"));

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <h1 className="view-title">
            Inspecteur .fibc / .fibc.zst (Streaming O(1) RAM)
          </h1>
          <p className="view-subtitle">
            Validation en-tête 24 o, oracle 8 nombres premiers, bornes Binet Q64.64 et notation sci O(1)
          </p>
        </div>

        <div className="row">
          {exportsBucket && (
            <span className="mono-num" style={{ fontSize: "0.8rem", color: "var(--text-secondary)" }}>
              exports/ : {formatBytesIEC(exportsBucket.bytes)} ({exportsBucket.file_count} fichier(s))
            </span>
          )}
          <button
            type="button"
            className="btn btn--danger btn--sm"
            onClick={() => setPurgeModalOpen(true)}
          >
            Purger exports/
          </button>
        </div>
      </div>

      {error && <ErrorActionBanner code={error.code} message={error.message} />}

      {/* Zone de sélection et dépôt */}
      <section className="card">
        <div className="grid-2">
          <div
            className={`dropzone${dragActive ? " dropzone--active" : ""}`}
            onDragOver={(e) => {
              e.preventDefault();
              setDragActive(true);
            }}
            onDragLeave={() => setDragActive(false)}
            onDrop={(e) => {
              e.preventDefault();
              setDragActive(false);
              handleFileDrop(e.dataTransfer.files[0]);
            }}
          >
            <p style={{ margin: "0 0 8px" }}>
              Glisser-déposer un fichier <code>.fibc</code> ou{" "}
              <code>.fibc.zst</code> (&le; 1 Gio)
            </p>
            <input
              type="file"
              aria-label="Téléverser un fichier FIBC"
              accept=".fibc,.zst"
              onChange={(e) => handleFileDrop(e.target.files?.[0])}
            />
          </div>

          <div className="stack" style={{ justifyContent: "center" }}>
            <label htmlFor="fibc-file-select" style={{ fontWeight: 600 }}>
              Ou choisir un fichier confiné (exports/ &amp; contrats) :
            </label>
            <select
              id="fibc-file-select"
              className="select mono-num"
              value={selectedFileKey}
              onChange={(e) => handleSelectChange(e.target.value)}
            >
              <option value="">-- Sélectionner un fichier --</option>
              {files.map((f) => {
                const key = `${f.source}:${f.id}`;
                return (
                  <option key={key} value={key}>
                    [{f.source}] {f.name} ({formatBytesIEC(f.size_bytes)})
                  </option>
                );
              })}
            </select>

            {oracleEntry && !inspectResult && (
              <div>
                <button
                  type="button"
                  className="btn btn--primary btn--sm"
                  onClick={() =>
                    handleSelectChange(`${oracleEntry.source}:${oracleEntry.id}`)
                  }
                >
                  Inspecter oracle.fibc
                </button>
              </div>
            )}
          </div>
        </div>
      </section>

      {loading && (
        <div className="card">
          <div className="skeleton" />
          <div className="skeleton" />
        </div>
      )}

      {inspectResult && (
        <div className="stack">
          {/* Barre multi-trames + pagination + filtre N */}
          {inspectResult.multi_frame && (
            <section className="card" aria-label="Pagination multi-trames">
              <div className="row" style={{ justifyContent: "space-between" }}>
                <div className="row mono-num">
                  <StatusBadge
                    variant="gpu"
                    label={`Multi-trames : ${formatUint64Grouped(String(inspectResult.total_frames))} trames`}
                  />
                  <span>
                    Page {page}/{totalPages} ({inspectResult.page_size}/page)
                  </span>
                </div>

                <form className="row" onSubmit={handleApplyFilter}>
                  <label htmlFor="fibc-filter-n" style={{ fontSize: "0.82rem" }}>
                    Filtrer par N :
                  </label>
                  <input
                    id="fibc-filter-n"
                    type="text"
                    className="input mono-num"
                    style={{ width: "140px" }}
                    value={filterN}
                    onChange={(e) => setFilterN(e.target.value)}
                  />
                  <button type="submit" className="btn btn--sm">
                    Filtrer
                  </button>
                  <button
                    type="button"
                    className="btn btn--sm"
                    disabled={page <= 1}
                    onClick={() => handlePageChange(page - 1)}
                  >
                    Précédent
                  </button>
                  <button
                    type="button"
                    className="btn btn--sm"
                    disabled={page >= totalPages}
                    onClick={() => handlePageChange(page + 1)}
                  >
                    Suivant
                  </button>
                </form>
              </div>
            </section>
          )}

          {activeFrame && (
            <div className="grid-60-40">
              {/* En-tête 24 o & Preuves */}
              <section className="card" aria-label="En-tête et preuves FIBC">
                <h2 className="card-title">
                  <span>En-tête &amp; Preuves</span>
                  <StatusBadge
                    variant={activeFrame.binet_ok ? "ready" : "verify_failed"}
                    label={activeFrame.binet_ok ? "FIBC v1 valide" : "Binet invalide"}
                  />
                </h2>

                <div className="stack mono-num" style={{ gap: "5px", fontSize: "0.82rem" }}>
                  <div>
                    Indice N : <strong>{formatUint64Grouped(activeFrame.n)}</strong>
                  </div>
                  <div>
                    Bitlen / Limbs :{" "}
                    <strong>
                      {formatUint64Grouped(activeFrame.bitlen)} bits /{" "}
                      {formatUint64Grouped(activeFrame.num_limbs)} limbs
                    </strong>
                  </div>
                  <div>
                    Taille exacte :{" "}
                    <strong>
                      {formatUint64Grouped(activeFrame.byte_count)} octets (
                      {formatBytesIEC(activeFrame.byte_count)})
                    </strong>
                  </div>
                  <div>
                    SHA-256 trame : <code>{activeFrame.sha256}</code>
                  </div>
                  <div>
                    SHA-256 flux : <code>{inspectResult.stream_sha256}</code>
                  </div>
                  <div>
                    Bornes Binet Q64.64 : [{activeFrame.binet_bounds.min_bitlen},{" "}
                    {activeFrame.binet_bounds.max_bitlen}]
                  </div>
                  <div>
                    Low64 : <code>{activeFrame.low64}</code>
                  </div>
                </div>

                {/* Tableau des 8 résidus modulaires (chaînes uint64 strictes) */}
                <h3 className="card-title" style={{ marginTop: "8px" }}>
                  Oracle 8 nombres premiers (produit &gt; 2^501)
                </h3>
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Nombre premier (uint64)</th>
                      <th>Résidu calculé</th>
                      <th>Attendu</th>
                      <th>Verdict</th>
                    </tr>
                  </thead>
                  <tbody>
                    {activeFrame.residues.map((res) => (
                      <tr key={res.prime}>
                        <td className="mono-num">{res.prime}</td>
                        <td className="mono-num">{res.actual}</td>
                        <td className="mono-num">{res.expected}</td>
                        <td>
                          <StatusBadge
                            variant={res.ok ? "ready" : "verify_failed"}
                            label={res.ok ? "OK" : "Écart"}
                          />
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </section>

              {/* Notation sci O(1) + Limbs de tête + Verify */}
              <section className="stack">
                <div className="card">
                  <div className="row" style={{ justifyContent: "space-between" }}>
                    <h2 className="card-title">Notation scientifique O(1)</h2>
                    <label className="row mono-num" style={{ fontSize: "0.8rem" }}>
                      <span>P = {sciPrecision}</span>
                      <input
                        type="range"
                        min={1}
                        max={34}
                        value={sciPrecision}
                        aria-label="Précision scientifique inspecteur"
                        onChange={(e) => {
                          void handlePrecisionChange(Number(e.target.value));
                        }}
                      />
                    </label>
                  </div>
                  <div className="mono-num" style={{ fontSize: "0.98rem", fontWeight: 600 }}>
                    {liveSci ?? activeFrame.sci}
                  </div>
                </div>

                <div className="card">
                  <h2 className="card-title">8 limbs de tête (hex)</h2>
                  <div className="stack mono-num" style={{ gap: "4px", fontSize: "0.8rem" }}>
                    {activeFrame.top_limbs.map((limb, idx) => (
                      <div key={idx}>
                        [{idx}] <code>{limb}</code>
                      </div>
                    ))}
                  </div>
                </div>

                <div className="card">
                  <h2 className="card-title">Vérification CLI fibgpu verify</h2>
                  <div className="row">
                    <button
                      type="button"
                      className="btn btn--primary"
                      disabled={verifying || !selectedEntry}
                      onClick={() => {
                        void handleVerify(false);
                      }}
                    >
                      Lancer fibgpu verify --json
                    </button>
                    <button
                      type="button"
                      className="btn"
                      disabled={verifying || !selectedEntry || !parityAllowed}
                      title={
                        parityAllowed
                          ? "Cross-check FibCPU pour N <= 10^8"
                          : "verify --parity désactivé au-delà de N = 10^8"
                      }
                      onClick={() => {
                        void handleVerify(true);
                      }}
                    >
                      verify --parity
                    </button>
                  </div>
                  {!parityAllowed && (
                    <span style={{ fontSize: "0.78rem", color: "var(--text-muted)" }}>
                      verify --parity est désactivé pour N &gt; 10^8.
                    </span>
                  )}
                  {verifyJobId && (
                    <span className="mono-num" style={{ fontSize: "0.78rem", color: "var(--accent-emerald)" }}>
                      Job verify lancé : {verifyJobId}
                    </span>
                  )}
                </div>
              </section>
            </div>
          )}
        </div>
      )}

      {/* Modale de confirmation de purge exports/ (focus trap RF-FE-05) */}
      <ModalDialog
        open={purgeModalOpen}
        title="Confirmer la purge de exports/"
        onClose={() => setPurgeModalOpen(false)}
        footer={
          <>
            <button
              type="button"
              className="btn btn--ghost"
              onClick={() => setPurgeModalOpen(false)}
            >
              Annuler
            </button>
            <button
              type="button"
              className="btn btn--danger"
              disabled={purging}
              onClick={() => {
                void handleConfirmPurgeExports();
              }}
            >
              {purging ? "Purge en cours..." : "Confirmer la purge"}
            </button>
          </>
        }
      >
        <p style={{ margin: 0 }}>
          Cette action supprime définitivement les fichiers exportés dans{" "}
          <code>.cockpit-data/exports/</code>. Les vecteurs versionnés en lecture seule du dépôt ne sont pas touchés.
        </p>
      </ModalDialog>
    </div>
  );
}
