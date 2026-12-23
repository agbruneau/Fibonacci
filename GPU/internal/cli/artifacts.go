package cli

import (
	"bytes"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/agbruneau/Fib/GPU/internal/fastpath"
	"github.com/agbruneau/Fib/GPU/internal/fibc"
	"github.com/agbruneau/Fib/GPU/internal/oracle"
)

func loadOptionalSigningKey(path string) (ed25519.PrivateKey, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	priv, err := oracle.LoadEd25519PrivateKeyFile(path)
	if err != nil {
		return nil, fmt.Errorf("%w: load signing key: %w", errVerifyIntegrity, err)
	}
	return priv, nil
}

func selectInprocWriter(wantBin bool, binBuf *bytes.Buffer, merkleWriter io.Writer) io.Writer {
	switch {
	case wantBin && merkleWriter != nil:
		return io.MultiWriter(binBuf, merkleWriter)
	case wantBin:
		return binBuf
	case merkleWriter != nil:
		return merkleWriter
	default:
		return nil
	}
}

func attachMerkleToCert(cert *oracle.TitanCertificate, chunkBytes uint64, mb *fibc.MerkleBuilder) error {
	root, _, err := mb.Sum()
	if err != nil {
		return err
	}
	cert.MerkleChunkBytes = chunkBytes
	cert.MerkleRootSHA256 = hex.EncodeToString(root[:])
	return oracle.SealCert(cert)
}

func attachPerFrameMerkle(results []*fastpath.Result, chunkBytes uint64, roots []string) error {
	if len(roots) != len(results) {
		return fmt.Errorf("%w: merkle frame count %d != results %d", errVerifyIntegrity, len(roots), len(results))
	}
	for i := 0; i < len(results) && i < len(roots); i++ {
		res := results[i]
		res.Certificate.MerkleChunkBytes = chunkBytes
		res.Certificate.MerkleRootSHA256 = roots[i]
		if err := oracle.SealCert(&res.Certificate); err != nil {
			return err
		}
	}
	return nil
}

type perFrameMerkleCollector struct {
	chunkBytes uint64
	hdrBuf     [fibc.HeaderSize]byte
	hdrLen     int
	remaining  uint64
	active     *fibc.MerkleBuilder
	roots      []string
}

func newPerFrameMerkleCollector(chunkBytes uint64) *perFrameMerkleCollector {
	return &perFrameMerkleCollector{chunkBytes: chunkBytes}
}

func (c *perFrameMerkleCollector) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		if c.active == nil {
			need := fibc.HeaderSize - c.hdrLen
			take := min(len(p), need)
			copy(c.hdrBuf[c.hdrLen:], p[:take])
			c.hdrLen += take
			p = p[take:]
			if c.hdrLen < fibc.HeaderSize {
				continue
			}
			hdr, err := fibc.DecodeHeader(c.hdrBuf[:])
			if err != nil {
				return 0, err
			}
			mb, err := fibc.NewMerkleBuilder(c.chunkBytes)
			if err != nil {
				return 0, err
			}
			_, _ = mb.Write(c.hdrBuf[:])
			c.active = mb
			c.hdrLen = 0
			c.remaining = hdr.Limbs * 8
			if c.remaining == 0 {
				if err := c.finishFrame(); err != nil {
					return 0, err
				}
			}
			continue
		}
		take := min(uint64(len(p)), c.remaining)
		_, _ = c.active.Write(p[:take])
		p = p[take:]
		c.remaining -= take
		if c.remaining == 0 {
			if err := c.finishFrame(); err != nil {
				return 0, err
			}
		}
	}
	return total, nil
}

func (c *perFrameMerkleCollector) finishFrame() error {
	root, _, err := c.active.Sum()
	if err != nil {
		return err
	}
	c.roots = append(c.roots, hex.EncodeToString(root[:]))
	c.active = nil
	return nil
}

func purgeRunArtifacts(spillDir, ckptDir string, succeeded, keepCheckpoints bool) {
	purgeSpillDir(spillDir)
	purgeCheckpointDir(ckptDir, succeeded, keepCheckpoints)
}

func purgeSpillDir(spillDir string) {
	if strings.TrimSpace(spillDir) == "" {
		return
	}
	entries, err := os.ReadDir(spillDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if isTempSpillName(e.Name()) {
			_ = os.Remove(filepath.Join(spillDir, e.Name()))
		}
	}
}

func isTempSpillName(name string) bool {
	if strings.HasPrefix(name, ".fibtitan_slab_") || strings.HasSuffix(name, ".fibc.tmp") {
		return true
	}
	return strings.HasPrefix(name, ".fibtitan-") && strings.HasSuffix(name, ".tmp")
}

func purgeCheckpointDir(ckptDir string, succeeded, keepCheckpoints bool) {
	if strings.TrimSpace(ckptDir) == "" {
		return
	}
	if entries, err := os.ReadDir(ckptDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".tmp") {
				_ = os.Remove(filepath.Join(ckptDir, e.Name()))
			}
		}
	}
	if succeeded {
		_ = os.Remove(filepath.Join(ckptDir, ".fibtitan.lock"))
		if !keepCheckpoints {
			for _, name := range []string{"state_a.fibc", "state_b.fibc", "checkpoint.json"} {
				_ = os.Remove(filepath.Join(ckptDir, name))
			}
		}
	}
}

func writeCertAtomically(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeBytesAtomically(path, data)
}

func writeBytesAtomically(path string, data []byte) error {
	absPath, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	dir := filepath.Dir(absPath)
	if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
		return mkErr
	}
	tmp, err := os.CreateTemp(dir, ".fibtitan-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	published := false
	defer func() {
		if !published {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, wErr := tmp.Write(data); wErr != nil {
		_ = tmp.Close()
		return wErr
	}
	if sErr := tmp.Sync(); sErr != nil {
		_ = tmp.Close()
		return sErr
	}
	if cErr := tmp.Close(); cErr != nil {
		return cErr
	}
	if rErr := os.Rename(tmpPath, absPath); rErr != nil {
		return rErr
	}
	published = true
	return nil
}

func emitCalcOutput(stdout io.Writer, cmd *Command, rep *CalcJSONReport) error {
	if cmd.JSON {
		return writeJSONOutput(stdout, rep)
	}
	switch cmd.Format {
	case "none":
		_, _ = fmt.Fprintf(stdout, "F(%d) bitlen=%d limbs=%d sha256=%s regime=%s engine=%s\n",
			rep.N, rep.Bitlen, rep.Limbs, rep.FIBCSHA256, rep.Regime, rep.Engine)
	default:
		_, _ = fmt.Fprintf(stdout, "F(%d) = %s (bitlen=%d, sha256=%s)\n",
			rep.N, rep.Sci, rep.Bitlen, rep.FIBCSHA256)
	}
	return nil
}

func emitListOutput(stdout io.Writer, cmd *Command, rep *ListJSONReport) error {
	if cmd.JSON {
		return writeJSONOutput(stdout, rep)
	}
	for i := range rep.Items {
		it := &rep.Items[i]
		_, _ = fmt.Fprintf(stdout, "F(%d) = %s (bitlen=%d, sha256=%s)\n",
			it.N, it.Sci, it.Bitlen, it.FIBCSHA256)
	}
	return nil
}

func emitVerifyOutput(stdout io.Writer, cmd *Command, rep *VerifyJSONReport) error {
	if cmd.JSON {
		return writeJSONOutput(stdout, rep)
	}
	if cmd.Quiet {
		return nil
	}
	_, _ = fmt.Fprintf(stdout, "%s: kind=%s items=%d N=%d sha256=%s\n",
		rep.Status, rep.TargetKind, rep.Items, rep.N, rep.FIBCSHA256)
	if rep.Notice != "" {
		_, _ = fmt.Fprintf(stdout, "notice: %s\n", rep.Notice)
	}
	return nil
}

func writeJSONOutput(w io.Writer, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = w.Write(data)
	return err
}
