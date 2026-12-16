package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/preflight"
	"github.com/agbruneau/Fibonacci/cockpit/internal/scheduler"
	"github.com/agbruneau/Fibonacci/cockpit/internal/store"
)

type apiFibcFileEntry struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Source        string `json:"source"`
	SizeBytes     string `json:"size_bytes"`
	CompressedZst bool   `json:"compressed_zst"`
	ModifiedAt    string `json:"modified_at,omitempty"`
}

func scopeToFrontendSource(scope string) string {
	switch scope {
	case fibcapi.ScopeFibGPUContracts:
		return "fibgpu_contracts"
	case fibcapi.ScopeFibPolyContracts:
		return "fibpoly_contracts"
	case fibcapi.ScopeFibCPUGPUContracts:
		return "fibcpugpu_contracts"
	default:
		return scope
	}
}

func normalizeInspectScope(raw string) string {
	switch strings.TrimSpace(raw) {
	case "", "exports":
		return fibcapi.ScopeExports
	case "fibgpu_contracts", fibcapi.ScopeFibGPUContracts:
		return fibcapi.ScopeFibGPUContracts
	case "fibpoly_contracts", fibcapi.ScopeFibPolyContracts:
		return fibcapi.ScopeFibPolyContracts
	case "fibcpugpu_contracts", fibcapi.ScopeFibCPUGPUContracts:
		return fibcapi.ScopeFibCPUGPUContracts
	default:
		return raw
	}
}

func (s *Server) handleGetFibcFiles(w http.ResponseWriter, r *http.Request) {
	out := []apiFibcFileEntry{}
	if s.deps.Files != nil {
		list, err := s.deps.Files.ListInspectable()
		if err != nil {
			writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
			return
		}
		for _, item := range list {
			out = append(out, apiFibcFileEntry{
				ID:            item.FileID,
				Name:          item.FileID,
				Source:        scopeToFrontendSource(item.Scope),
				SizeBytes:     item.SizeBytes,
				CompressedZst: item.Compressed,
				ModifiedAt:    item.ModTime,
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": out})
}

func parseInspectQueryOpts(r *http.Request) fibcapi.InspectOptions {
	opts := fibcapi.InspectOptions{
		Precision: fibcapi.DefaultSciPrecision,
		Page:      fibcapi.DefaultPage,
		PageSize:  fibcapi.DefaultPageSize,
		FilterN:   strings.TrimSpace(r.URL.Query().Get("filter_n")),
	}
	if p, err := strconv.Atoi(r.URL.Query().Get("precision")); err == nil && p > 0 {
		opts.Precision = p
	}
	if pg, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && pg > 0 {
		opts.Page = pg
	}
	if ps, err := strconv.Atoi(r.URL.Query().Get("page_size")); err == nil && ps > 0 {
		opts.PageSize = ps
	}
	return opts
}

func (s *Server) handlePostFibcInspect(w http.ResponseWriter, r *http.Request) {
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	maxBytes := s.deps.Options.MaxUploadBytes
	if maxBytes <= 0 {
		maxBytes = config.DefaultMaxUploadBytes
	}

	// 1. Multipart upload via r.MultipartReader() + http.MaxBytesReader (NEVER ParseMultipartForm, SEC-FS-01, AC-10).
	if strings.HasPrefix(ct, "multipart/form-data") {
		if r.ContentLength > maxBytes {
			writeError(w, http.StatusRequestEntityTooLarge, config.ErrUploadTooLarge,
				fmt.Sprintf("taille de téléversement (%d o) supérieure au plafond (%d o)", r.ContentLength, maxBytes))
			return
		}
		opts := parseInspectQueryOpts(r)
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
		mr, err := r.MultipartReader()
		if err != nil {
			writeInspectError(w, err)
			return
		}
		var resp config.FibcInspectResponse
		foundFile := false
		for {
			part, nextErr := mr.NextPart()
			if errors.Is(nextErr, io.EOF) {
				break
			}
			if nextErr != nil {
				writeInspectError(w, nextErr)
				return
			}
			if part.FormName() == "file" || part.FileName() != "" {
				foundFile = true
				resp, err = fibcapi.InspectStream(r.Context(), part, opts)
				_ = part.Close()
				if err != nil {
					writeInspectError(w, err)
					return
				}
				break
			}
			_ = part.Close()
		}
		if !foundFile {
			writeError(w, http.StatusBadRequest, config.ErrUsage, "aucune pièce jointe 'file' trouvée dans le flux multipart")
			return
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	// 2. Raw binary stream upload (application/octet-stream).
	if strings.HasPrefix(ct, "application/octet-stream") {
		if r.ContentLength > maxBytes {
			writeError(w, http.StatusRequestEntityTooLarge, config.ErrUploadTooLarge,
				fmt.Sprintf("taille de téléversement (%d o) supérieure au plafond (%d o)", r.ContentLength, maxBytes))
			return
		}
		opts := parseInspectQueryOpts(r)
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
		resp, err := fibcapi.InspectStream(r.Context(), r.Body, opts)
		if err != nil {
			writeInspectError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

	// 3. Whitelisted local file reference JSON ({file_id, source|scope, page, page_size, precision, filter_n}).
	if s.deps.Files == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "FileStore non configuré")
		return
	}
	var req struct {
		FileID    string `json:"file_id"`
		Source    string `json:"source"`
		Scope     string `json:"scope"`
		Page      int    `json:"page"`
		PageSize  int    `json:"page_size"`
		Precision int    `json:"precision"`
		FilterN   string `json:"filter_n"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, config.ErrUsage, "corps JSON inspect invalide : "+err.Error())
		return
	}
	rawScope := req.Source
	if rawScope == "" {
		rawScope = req.Scope
	}
	scope := normalizeInspectScope(rawScope)
	f, err := s.deps.Files.OpenInspectable(scope, req.FileID)
	if err != nil {
		writeFileStoreError(w, err)
		return
	}
	defer func() { _ = f.Close() }()

	opts := fibcapi.InspectOptions{
		Precision: req.Precision,
		Page:      req.Page,
		PageSize:  req.PageSize,
		FilterN:   req.FilterN,
	}
	resp, err := fibcapi.InspectStream(r.Context(), f, opts)
	if err != nil {
		writeInspectError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func writeInspectError(w http.ResponseWriter, err error) {
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) || errors.Is(err, fibcapi.ErrUploadTooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, config.ErrUploadTooLarge, err.Error())
		return
	}
	code := fibcapi.ErrorCodeOf(err)
	status := http.StatusUnprocessableEntity
	if code == config.ErrUploadTooLarge {
		status = http.StatusRequestEntityTooLarge
	} else if code == config.ErrTimeout {
		status = http.StatusRequestTimeout
	}
	writeError(w, status, code, err.Error())
}

func (s *Server) handlePostFibcSci(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Bitlen    string   `json:"bitlen"`
		TopLimbs  []string `json:"top_limbs"`
		Precision int      `json:"precision"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "corps JSON sci invalide : "+err.Error())
		return
	}
	bitlen, err := preflight.ParseUint64Strict(req.Bitlen)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "bitlen invalide : "+err.Error())
		return
	}
	limbs := make([]uint64, len(req.TopLimbs))
	for i, raw := range req.TopLimbs {
		hexStr := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(raw), "0x"), "0X")
		v, parseErr := strconv.ParseUint(hexStr, 16, 64)
		if parseErr != nil {
			writeError(w, http.StatusUnprocessableEntity, config.ErrUsage,
				fmt.Sprintf("top_limbs[%d] hexadécimal invalide %q", i, raw))
			return
		}
		limbs[i] = v
	}
	precision := req.Precision
	if precision == 0 {
		precision = fibcapi.DefaultSciPrecision
	}
	sci, err := fibcapi.FormatSciFromWindow(bitlen, limbs, precision)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sci":       sci,
		"precision": precision,
	})
}

func (s *Server) handlePostFibcVerify(w http.ResponseWriter, r *http.Request) {
	if s.deps.Scheduler == nil || s.deps.Files == nil {
		writeError(w, http.StatusServiceUnavailable, config.ErrRuntimeIO, "ordonnanceur ou FileStore non configuré")
		return
	}

	var req struct {
		FileID   string `json:"file_id"`
		Source   string `json:"source"`
		Scope    string `json:"scope"`
		Parity   bool   `json:"parity"`
		NoFibCPU bool   `json:"no_fibcpu"`
		Verifier string `json:"verifier"`
	}
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "corps JSON verify invalide : "+err.Error())
		return
	}

	verifier := strings.ToLower(strings.TrimSpace(req.Verifier))
	var verifyFn func(ctx context.Context, filePath string, parity, noFibCPU bool) (any, error)
	switch verifier {
	case "", "fibgpu":
		if s.deps.FibGPUVerifier == nil {
			writeError(w, http.StatusServiceUnavailable, config.ErrBinaryMissing, "vérificateur fibgpu verify non configuré")
			return
		}
		verifyFn = s.deps.FibGPUVerifier.VerifyFile
	case "fibcpugpu":
		if s.deps.FibCPUGPUExpert == nil {
			writeError(w, http.StatusServiceUnavailable, config.ErrBinaryMissing, "vérificateur fibcpugpu verify non configuré")
			return
		}
		verifyFn = s.deps.FibCPUGPUExpert.VerifyFile
	default:
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage,
			fmt.Sprintf("vérificateur invalide %q (attendu fibgpu ou fibcpugpu)", req.Verifier))
		return
	}

	if req.Parity && req.NoFibCPU {
		writeError(w, http.StatusUnprocessableEntity, config.ErrUsage, "--parity est incompatible avec --no-fibcpu (règle D2)")
		return
	}
	rawScope := req.Source
	if rawScope == "" {
		rawScope = req.Scope
	}
	scope := normalizeInspectScope(rawScope)
	resolvedPath, err := s.deps.Files.ResolveInspectablePath(scope, req.FileID)
	if err != nil {
		writeFileStoreError(w, err)
		return
	}

	jobID := store.NewUUIDv7()
	id, err := s.deps.Scheduler.SubmitGenericJob(
		config.JobRecord{
			ID:            jobID,
			Kind:          config.JobKindVerify,
			EnvProvenance: s.buildEnvProvenance("", false),
			Request:       req,
		},
		scheduler.LockSet{CPUSlots: true},
		func(ctx context.Context, h *scheduler.JobHandle) error {
			out, vErr := verifyFn(ctx, resolvedPath, req.Parity, req.NoFibCPU)
			publishExpertResult(h, config.ExtraKindFibcVerify, out, vErr)
			return vErr
		},
	)
	if err != nil {
		if errors.Is(err, scheduler.ErrShuttingDown) {
			writeError(w, http.StatusServiceUnavailable, config.ErrCanceled, "le serveur est en cours d'arrêt")
			return
		}
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"job_id":     id,
		"stream_url": "/api/v1/jobs/" + id + "/events",
	})
}

func (s *Server) handleGetFibcExport(w http.ResponseWriter, r *http.Request) {
	if s.deps.Files == nil {
		writeError(w, http.StatusNotFound, config.ErrNotFound, "FileStore non configuré")
		return
	}
	fileID := r.PathValue("fileId")
	f, err := s.deps.Files.OpenExport(fileID)
	if err != nil {
		writeFileStoreError(w, err)
		return
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", fileID))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, fileID, info.ModTime(), f)
}

func writeFileStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, fibcapi.ErrSymlinkRejected):
		writeError(w, http.StatusForbidden, config.ErrForbidden, err.Error())
	case errors.Is(err, fibcapi.ErrInvalidFileID), errors.Is(err, fibcapi.ErrInvalidScope):
		writeError(w, http.StatusNotFound, config.ErrNotFound, err.Error())
	case errors.Is(err, os.ErrNotExist):
		writeError(w, http.StatusNotFound, config.ErrNotFound, "fichier introuvable")
	default:
		writeError(w, http.StatusInternalServerError, config.ErrRuntimeIO, err.Error())
	}
}
