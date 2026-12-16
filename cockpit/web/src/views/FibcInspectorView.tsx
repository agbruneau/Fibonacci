import { useCallback, useEffect, useRef, useState } from "react";
import { cockpitApi } from "../api/client";
import type { connectSseStream } from "../api/sse";
import { ActiveJobBar } from "../components/ActiveJobBar";
import { DataTable, type DataTableColumn } from "../components/DataTable";
import { ErrorActionBanner } from "../components/ErrorActionBanner";
import { ModalDialog } from "../components/ModalDialog";
import { StatusBadge } from "../components/StatusBadge";
import { useJobs } from "../hooks/useJobs";
import { useNavUi } from "../hooks/useNavUi";
import { toViewError, type ViewErrorState } from "../lib/errors";
import {
  formatBytesIEC,
  formatDurationMs,
  formatUint64Grouped,
} from "../lib/format";
import { FIBGPU_PARITY_MAX_N, validateUint64 } from "../lib/validators";
import type {
  FibcFileEntry,
  FibcFrameSummary,
  FibcInspectResponse,
  FibcResidue,
  FibcVerifyOutput,
  JobRecord,
  StorageSummary,
} from "../types/api";

const DEFAULT_PAGE_SIZE = 200;

const FIBC_SOURCE_LABELS: Readonly<Record<FibcFileEntry["source"], string>> = {
  exports: "exports/",
  fibgpu_contracts: "FibGPU/contracts",
  fibpoly_contracts: "FibPolyglotte/contracts",
  fibcpugpu_contracts: "FibCPUGPU/contracts",
};

const RESIDUE_COLUMNS: readonly DataTableColumn<FibcResidue>[] = [
  {
    key: "prime",
    header: "Nombre premier (uint64)",
    isRowHeader: true,
    cellClassName: "mono-num",
    render: (res) => res.prime,
  },
  {
    key: "actual",
    header: "Résidu calculé",
    cellClassName: "mono-num",
    render: (res) => res.actual,
  },
  {
    key: "expected",
    header: "Attendu",
    cellClassName: "mono-num",
    render: (res) => res.expected,
  },
  {
    key: "verdict",
    header: "Verdict",
    render: (res) => (
      <StatusBadge
        variant={res.ok ? "ready" : "verify_failed"}
        label={res.ok ? "OK" : "Écart"}
      />
    ),
  },
];

export interface FibcInspectorViewProps {
  connectFn?: typeof connectSseStream;
}

export function FibcInspectorView({ connectFn }: FibcInspectorViewProps = {}) {
  const { setActiveJobId } = useJobs();
  const {
    requestedFibcFile,
    setRequestedFibcFile,
    announcePolite,
    announceAssertive,
  } = useNavUi();

  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const [files, setFiles] = useState<FibcFileEntry[]>([]);
  const [filesLoaded, setFilesLoaded] = useState(false);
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
  const [verifier, setVerifier] = useState<"fibgpu" | "fibcpugpu">("fibgpu");
  const [verifying, setVerifying] = useState(false);
  const [verifyJobId, setVerifyJobId] = useState<string | null>(null);
  const [verifyOutput, setVerifyOutput] = useState<FibcVerifyOutput | null>(
    null,
  );
  const [copyNotice, setCopyNotice] = useState<string | null>(null);
  const [error, setError] = useState<ViewErrorState | null>(null);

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
    } finally {
      setFilesLoaded(true);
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
      setCopyNotice(null);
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
        const mapped = toViewError(
          err,
          "ERR_VERIFY_FAILED",
          "Erreur d'inspection FIBC",
        );
        setError(mapped);
        announceAssertive(mapped.message);
      } finally {
        setLoading(false);
      }
    },
    [filterN, sciPrecision, announceAssertive],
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
      setCopyNotice(null);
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
        const mapped = toViewError(
          err,
          "ERR_VERIFY_FAILED",
          "Erreur d'upload FIBC",
        );
        setError(mapped);
        announceAssertive(mapped.message);
      } finally {
        setLoading(false);
      }
    },
    [filterN, sciPrecision, announceAssertive],
  );

  const selectedEntry =
    files.find((f) => `${f.source}:${f.id}` === selectedFileKey) ?? null;

  useEffect(() => {
    if (!filesLoaded || !requestedFibcFile) {
      return;
    }
    const target = requestedFibcFile.trim();
    setRequestedFibcFile(null);
    if (!target) {
      return;
    }
    const match =
      files.find((f) => f.name === target || f.id === target) ??
      files.find((f) => f.name.includes(target));
    if (!match) {
      return;
    }
    setSelectedFileKey(`${match.source}:${match.id}`);
    setUploadedFile(null);
    setVerifyOutput(null);
    void inspectFileEntry(match, 1);
  }, [
    filesLoaded,
    files,
    requestedFibcFile,
    setRequestedFibcFile,
    inspectFileEntry,
  ]);

  const handleSelectChange = (key: string) => {
    setSelectedFileKey(key);
    setUploadedFile(null);
    setVerifyOutput(null);
    const entry = files.find((f) => `${f.source}:${f.id}` === key);
    if (entry) {
      void inspectFileEntry(entry, 1);
    }
  };

  const handleFileDrop = (file: File | undefined) => {
    if (!file) return;
    setUploadedFile(file);
    setSelectedFileKey("");
    setVerifyOutput(null);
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

  const clampedFrameIdx =
    visibleFrames.length > 0
      ? Math.min(Math.max(0, selectedFrameIdx), visibleFrames.length - 1)
      : 0;
  const activeFrame: FibcFrameSummary | null =
    visibleFrames[clampedFrameIdx] ?? null;

  const handleSelectFrameIndex = (idx: number) => {
    setSelectedFrameIdx(idx);
    setLiveSci(null);
    setCopyNotice(null);
  };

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

  const handleCopyText = async (value: string, label: string) => {
    try {
      await navigator.clipboard?.writeText(value);
      setCopyNotice(`${label} copié.`);
      announcePolite(`${label} copié dans le presse-papiers.`);
    } catch {
      setCopyNotice(`Copie indisponible pour ${label}.`);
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
    setVerifyOutput(null);
    try {
      const accepted = await cockpitApi.verifyFibc({
        file_id: selectedEntry.id,
        source: selectedEntry.source,
        parity,
        verifier,
      });
      setVerifyJobId(accepted.job_id);
      setActiveJobId(accepted.job_id);
      announcePolite(
        parity
          ? `Vérification ${verifier} verify --parity lancée.`
          : `Vérification ${verifier} verify lancée.`,
      );
    } catch (err) {
      const mapped = toViewError(
        err,
        "ERR_VERIFY_FAILED",
        `Erreur lors du lancement de ${verifier} verify`,
      );
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setVerifying(false);
    }
  };

  const handleVerifyCompleted = useCallback(
    (completedJob: JobRecord) => {
      if (
        completedJob.extra_kind === "fibc_verify" &&
        completedJob.extra_result
      ) {
        const out = completedJob.extra_result as FibcVerifyOutput;
        setVerifyOutput(out);
        const verifierName = out.verifier ?? verifier;
        announcePolite(
          out.verified
            ? `Vérification ${verifierName} verify réussie.`
            : `Échec de vérification ${verifierName} verify.`,
        );
      }
    },
    [announcePolite, verifier],
  );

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
      const mapped = toViewError(
        err,
        "ERR_RUNTIME_IO",
        "Échec de la purge exports/",
      );
      setError(mapped);
      announceAssertive(mapped.message);
    } finally {
      setPurging(false);
    }
  };

  const totalPages = inspectResult
    ? Math.max(
        1,
        Math.ceil(inspectResult.total_frames / inspectResult.page_size),
      )
    : 1;

  const exportsBucket = Array.isArray(storage?.buckets)
    ? storage.buckets.find((b) => b.name === "exports")
    : undefined;
  const oracleEntry = files.find((f) => f.name.includes("oracle.fibc"));

  return (
    <div className="stack">
      <div className="view-header">
        <div>
          <h2 className="view-title">
            Inspecteur .fibc / .fibc.zst (Streaming O(1) RAM)
          </h2>
          <p className="view-subtitle">
            Validation en-tête 24 o, oracle 8 nombres premiers, bornes Binet Q64.64 et notation sci O(1)
          </p>
        </div>

        <div className="row">
          {exportsBucket && (
            <span className="mono-num text-xs text-secondary">
              exports/ : {formatBytesIEC(exportsBucket.bytes)} (
              {exportsBucket.file_count} fichier(s))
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

      {error && (
        <ErrorActionBanner
          code={error.code}
          message={error.message}
          maxSupportedN={error.maxSupportedN}
          suggestedActions={error.suggestedActions}
        />
      )}

      {/* Zone de sélection et dépôt */}
      <section className="card">
        <div className="grid-2">
          <div
            role="button"
            tabIndex={0}
            aria-label="Déposer ou choisir un fichier .fibc ou .fibc.zst"
            className={`dropzone${dragActive ? " dropzone--active" : ""}`}
            onClick={(e) => {
              if (e.target !== fileInputRef.current) {
                fileInputRef.current?.click();
              }
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault();
                fileInputRef.current?.click();
              }
            }}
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
            <p className="m-0 mb-2">
              Glisser-déposer ou cliquer pour choisir un fichier{" "}
              <code>.fibc</code> ou <code>.fibc.zst</code> (&le; 1 Gio)
            </p>
            <input
              ref={fileInputRef}
              type="file"
              aria-label="Téléverser un fichier FIBC"
              accept=".fibc,.zst"
              onChange={(e) => handleFileDrop(e.target.files?.[0])}
            />
          </div>

          <div className="stack">
            <label htmlFor="fibc-file-select" className="form-label">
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
                const sourceLabel = FIBC_SOURCE_LABELS[f.source] ?? f.source;
                return (
                  <option key={key} value={key}>
                    [{sourceLabel}] {f.name} ({formatBytesIEC(f.size_bytes)})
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
          {/* Barre multi-trames + pagination + sélecteur de trames par page + filtre N */}
          {(inspectResult.multi_frame || visibleFrames.length > 1) && (
            <section className="card" aria-label="Pagination multi-trames">
              <div className="row justify-between">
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
                  <label htmlFor="fibc-filter-n" className="text-xs">
                    Filtrer par N :
                  </label>
                  <input
                    id="fibc-filter-n"
                    type="text"
                    className="input mono-num"
                    autoCorrect="off"
                    autoCapitalize="none"
                    spellCheck={false}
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

              {visibleFrames.length > 0 && (
                <div className="row">
                  <label htmlFor="fibc-frame-select" className="text-xs">
                    Trame dans la page ({clampedFrameIdx + 1}/
                    {visibleFrames.length}) :
                  </label>
                  <select
                    id="fibc-frame-select"
                    aria-label="Sélectionner une trame de la page"
                    className="select mono-num"
                    value={clampedFrameIdx}
                    onChange={(e) =>
                      handleSelectFrameIndex(Number(e.target.value))
                    }
                  >
                    {visibleFrames.map((frame, idx) => (
                      <option key={`${frame.n}-${idx}`} value={idx}>
                        #{idx + 1} · N = {formatUint64Grouped(frame.n)} (
                        {formatUint64Grouped(frame.bitlen)} bits)
                      </option>
                    ))}
                  </select>
                  {visibleFrames.length > 1 && (
                    <>
                      <button
                        type="button"
                        className="btn btn--sm btn--ghost"
                        disabled={clampedFrameIdx <= 0}
                        onClick={() =>
                          handleSelectFrameIndex(clampedFrameIdx - 1)
                        }
                      >
                        Trame précédente
                      </button>
                      <button
                        type="button"
                        className="btn btn--sm btn--ghost"
                        disabled={clampedFrameIdx >= visibleFrames.length - 1}
                        onClick={() =>
                          handleSelectFrameIndex(clampedFrameIdx + 1)
                        }
                      >
                        Trame suivante
                      </button>
                    </>
                  )}
                </div>
              )}
            </section>
          )}

          {copyNotice && (
            <div className="text-xs text-emerald" role="status">
              {copyNotice}
            </div>
          )}

          {activeFrame && (
            <div className="grid-60-40">
              {/* En-tête 24 o & Preuves */}
              <section className="card" aria-label="En-tête et preuves FIBC">
                <h3 className="card-title">
                  <span>En-tête &amp; Preuves</span>
                  <StatusBadge
                    variant={activeFrame.binet_ok ? "ready" : "verify_failed"}
                    label={
                      activeFrame.binet_ok
                        ? "FIBC v1 valide"
                        : "Binet invalide"
                    }
                  />
                </h3>

                <div className="stack gap-1 mono-num text-sm">
                  <div>
                    Indice N :{" "}
                    <strong>{formatUint64Grouped(activeFrame.n)}</strong>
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
                  <div className="row justify-between">
                    <span className="break-all">
                      SHA-256 trame : <code>{activeFrame.sha256}</code>
                    </span>
                    <button
                      type="button"
                      className="btn btn--sm btn--ghost"
                      aria-label="Copier le SHA-256 de la trame"
                      onClick={() =>
                        void handleCopyText(
                          activeFrame.sha256,
                          "SHA-256 de la trame",
                        )
                      }
                    >
                      Copier SHA-256
                    </button>
                  </div>
                  <div className="row justify-between">
                    <span className="break-all">
                      SHA-256 flux : <code>{inspectResult.stream_sha256}</code>
                    </span>
                    <button
                      type="button"
                      className="btn btn--sm btn--ghost"
                      aria-label="Copier le SHA-256 du flux"
                      onClick={() =>
                        void handleCopyText(
                          inspectResult.stream_sha256,
                          "SHA-256 du flux",
                        )
                      }
                    >
                      Copier flux
                    </button>
                  </div>
                  <div>
                    Bornes Binet Q64.64 : [
                    {activeFrame.binet_bounds.min_bitlen},{" "}
                    {activeFrame.binet_bounds.max_bitlen}]
                  </div>
                  <div>
                    Low64 : <code>{activeFrame.low64}</code>
                  </div>
                </div>

                {/* Tableau des 8 résidus modulaires (chaînes uint64 strictes) */}
                <DataTable
                  caption="Oracle 8 nombres premiers (produit > 2^501)"
                  columns={RESIDUE_COLUMNS}
                  rows={activeFrame.residues}
                  rowKey={(res) => res.prime}
                />
              </section>

              {/* Notation sci O(1) + Limbs de tête + Verify */}
              <section className="stack">
                <div className="card">
                  <div className="row justify-between">
                    <h3 className="card-title">Notation scientifique O(1)</h3>
                    <label className="row mono-num text-xs">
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
                  <div className="mono-num text-md font-semibold">
                    {liveSci ?? activeFrame.sci}
                  </div>
                </div>

                <div className="card">
                  <div className="row justify-between">
                    <h3 className="card-title">8 limbs de tête (hex)</h3>
                    <button
                      type="button"
                      className="btn btn--sm btn--ghost"
                      aria-label="Copier les limbs de tête"
                      disabled={activeFrame.top_limbs.length === 0}
                      onClick={() =>
                        void handleCopyText(
                          activeFrame.top_limbs.join("\n"),
                          "Limbs de tête",
                        )
                      }
                    >
                      Copier limbs
                    </button>
                  </div>
                  <div className="stack gap-1 mono-num text-xs">
                    {activeFrame.top_limbs.map((limb, idx) => (
                      <div key={idx}>
                        [{idx}] <code>{limb}</code>
                      </div>
                    ))}
                  </div>
                </div>

                <div className="card">
                  <h3 className="card-title">
                    Vérification CLI ({verifier} verify)
                  </h3>
                  <div className="row">
                    <div className="form-field">
                      <label
                        htmlFor="fibc-verifier-select"
                        className="form-label"
                      >
                        Vérificateur CLI FIBC
                      </label>
                      <select
                        id="fibc-verifier-select"
                        aria-label="Vérificateur CLI FIBC"
                        className="select mono-num"
                        value={verifier}
                        onChange={(e) =>
                          setVerifier(
                            e.target.value as "fibgpu" | "fibcpugpu",
                          )
                        }
                      >
                        <option value="fibgpu">fibgpu (FibGPU)</option>
                        <option value="fibcpugpu">fibcpugpu (FibCPUGPU)</option>
                      </select>
                    </div>
                  </div>
                  <div className="row">
                    <button
                      type="button"
                      className="btn btn--primary"
                      disabled={verifying || !selectedEntry}
                      onClick={() => {
                        void handleVerify(false);
                      }}
                    >
                      {verifier === "fibcpugpu"
                        ? "Lancer fibcpugpu verify --json"
                        : "Lancer fibgpu verify --json"}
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
                    <span className="text-xs text-muted">
                      verify --parity est désactivé pour N &gt; 10^8.
                    </span>
                  )}
                  {verifyJobId && (
                    <div className="stack gap-2">
                      <span className="mono-num text-xs text-emerald">
                        Job verify lancé : {verifyJobId}
                      </span>
                      <ActiveJobBar
                        jobId={verifyJobId}
                        title={`Suivi ${verifier} verify`}
                        onJobCompleted={handleVerifyCompleted}
                        connectFn={connectFn}
                      />
                    </div>
                  )}
                  {verifyOutput && (
                    <div
                      className={`banner ${verifyOutput.verified ? "banner--ok" : "banner--error"}`}
                      role={verifyOutput.verified ? "status" : "alert"}
                    >
                      <div className="row justify-between">
                        <StatusBadge
                          variant={
                            verifyOutput.verified ? "ready" : "verify_failed"
                          }
                          label={
                            verifyOutput.verified
                              ? "Vérification CLI réussie"
                              : "Échec vérification CLI"
                          }
                        />
                        <span className="mono-num text-xs">
                          {formatDurationMs(verifyOutput.verify_ms)}
                        </span>
                      </div>
                      <div className="kpi-grid mono-num text-xs">
                        {verifyOutput.verifier && (
                          <div className="kpi-tile">
                            <span className="kpi-label">Vérificateur</span>
                            <span className="kpi-value">
                              {verifyOutput.verifier}
                            </span>
                          </div>
                        )}
                        {verifyOutput.format && (
                          <div className="kpi-tile">
                            <span className="kpi-label">Format</span>
                            <span className="kpi-value">
                              {verifyOutput.format}
                              {verifyOutput.frame_count !== undefined
                                ? ` (${verifyOutput.frame_count} trame(s))`
                                : ""}
                            </span>
                          </div>
                        )}
                        <div className="kpi-tile">
                          <span className="kpi-label">Oracle premiers</span>
                          <span className="kpi-value">
                            {verifyOutput.challenge_primes_count} nombre(s)
                            premier(s)
                          </span>
                        </div>
                        <div className="kpi-tile">
                          <span className="kpi-label">Parité FibCPU</span>
                          <span className="kpi-value">
                            {verifyOutput.parity_ok === true
                              ? "OK"
                              : verifyOutput.parity_ok === false
                                ? "Écart"
                                : "N/A"}
                          </span>
                        </div>
                      </div>
                      {verifyOutput.command_preview && (
                        <code className="mono-num text-xs break-all">
                          {verifyOutput.command_preview}
                        </code>
                      )}
                    </div>
                  )}
                </div>
              </section>
            </div>
          )}
        </div>
      )}

      {/* Modale de confirmation de purge exports/ (<dialog> natif) */}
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
        <p className="m-0">
          Cette action supprime définitivement les fichiers exportés dans{" "}
          <code>.cockpit-data/exports/</code>. Les vecteurs versionnés en
          lecture seule du dépôt ne sont pas touchés.
        </p>
      </ModalDialog>
    </div>
  );
}
