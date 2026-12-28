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

func attachMerkleToCert(cert *oracle.TitanCertificate, chunkBytes uint64, roots []string) error {
	if cert.Sequence == "pair" {
		if len(roots) != 2 {
			return fmt.Errorf("%w: expected 2 merkle roots for pair, got %d", errVerifyIntegrity, len(roots))
		}
		cert.MerkleChunkBytes = chunkBytes
		cert.MerkleRootSHA256 = roots[0]
		cert.LucasMerkleRootSHA256 = roots[1]
		return oracle.SealCert(cert)
	}
	if len(roots) != 1 {
		return fmt.Errorf("%w: expected 1 merkle root, got %d", errVerifyIntegrity, len(roots))
	}
	cert.MerkleChunkBytes = chunkBytes
	if cert.Sequence == "lucas" {
		cert.LucasMerkleRootSHA256 = roots[0]
	} else {
		cert.MerkleRootSHA256 = roots[0]
	}
	return oracle.SealCert(cert)
}

func attachPerFrameMerkle(results []*fastpath.Result, chunkBytes uint64, roots []string) error {
	perItem := 1
	if len(results) > 0 && results[0].Sequence == "pair" {
		perItem = 2
	}
	if len(roots) != len(results)*perItem {
		return fmt.Errorf("%w: merkle frame count %d != expected %d", errVerifyIntegrity, len(roots), len(results)*perItem)
	}
	for i := range results {
		slice := roots[i*perItem : (i+1)*perItem]
		if err := attachMerkleToCert(&results[i].Certificate, chunkBytes, slice); err != nil {
			return err
		}
	}
	return nil
}

func decodeAnyFrameHeader(buf []byte) (fibc.Header, error) {
	if len(buf) >= 4 && string(buf[0:4]) == fibc.LucasMagic {
		return fibc.DecodeLucasHeader(buf)
	}
	return fibc.DecodeHeader(buf)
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
			hdr, err := decodeAnyFrameHeader(c.hdrBuf[:])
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
	if strings.HasPrefix(name, ".fibtitan_slab_") || strings.HasSuffix(name, ".fibc.tmp") || strings.HasSuffix(name, ".lucc.tmp") {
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
	switch rep.Sequence {
	case "lucas":
		if cmd.Format == "none" {
			_, _ = fmt.Fprintf(stdout, "L(%d) bitlen=%d limbs=%d sha256=%s regime=%s engine=%s\n",
				rep.N, rep.LucasBitlen, rep.LucasLimbs, rep.LUCCSHA256, rep.Regime, rep.Engine)
		} else {
			_, _ = fmt.Fprintf(stdout, "L(%d) = %s (bitlen=%d, sha256=%s)\n",
				rep.N, rep.LucasSci, rep.LucasBitlen, rep.LUCCSHA256)
		}
		return nil
	case "pair":
		if cmd.Format == "none" {
			_, _ = fmt.Fprintf(stdout, "F(%d) bitlen=%d sha256=%s | L(%d) bitlen=%d sha256=%s regime=%s engine=%s\n",
				rep.N, rep.Bitlen, rep.FIBCSHA256, rep.N, rep.LucasBitlen, rep.LUCCSHA256, rep.Regime, rep.Engine)
		} else {
			_, _ = fmt.Fprintf(stdout, "F(%d) = %s | L(%d) = %s (fibc=%s, lucc=%s)\n",
				rep.N, rep.Sci, rep.N, rep.LucasSci, rep.FIBCSHA256, rep.LUCCSHA256)
		}
		return nil
	default:
		if cmd.Format == "none" {
			_, _ = fmt.Fprintf(stdout, "F(%d) bitlen=%d limbs=%d sha256=%s regime=%s engine=%s\n",
				rep.N, rep.Bitlen, rep.Limbs, rep.FIBCSHA256, rep.Regime, rep.Engine)
		} else {
			_, _ = fmt.Fprintf(stdout, "F(%d) = %s (bitlen=%d, sha256=%s)\n",
				rep.N, rep.Sci, rep.Bitlen, rep.FIBCSHA256)
		}
		return nil
	}
}

func emitListOutput(stdout io.Writer, cmd *Command, rep *ListJSONReport) error {
	if cmd.JSON {
		return writeJSONOutput(stdout, rep)
	}
	for i := range rep.Items {
		it := &rep.Items[i]
		switch it.Sequence {
		case "lucas":
			_, _ = fmt.Fprintf(stdout, "L(%d) = %s (bitlen=%d, sha256=%s)\n",
				it.N, it.LucasSci, it.LucasBitlen, it.LUCCSHA256)
		case "pair":
			_, _ = fmt.Fprintf(stdout, "F(%d) = %s | L(%d) = %s (fibc=%s, lucc=%s)\n",
				it.N, it.Sci, it.N, it.LucasSci, it.FIBCSHA256, it.LUCCSHA256)
		default:
			_, _ = fmt.Fprintf(stdout, "F(%d) = %s (bitlen=%d, sha256=%s)\n",
				it.N, it.Sci, it.Bitlen, it.FIBCSHA256)
		}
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
	digest := rep.FIBCSHA256
	if digest == "" {
		digest = rep.LUCCSHA256
	}
	_, _ = fmt.Fprintf(stdout, "%s: kind=%s items=%d N=%d sha256=%s\n",
		rep.Status, rep.TargetKind, rep.Items, rep.N, digest)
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
