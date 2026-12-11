package fibgpu

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/agbruneau/Fibonacci/cockpit/internal/adapters"
	"github.com/agbruneau/Fibonacci/cockpit/internal/config"
	"github.com/agbruneau/Fibonacci/cockpit/internal/fibcapi"
	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

// VerifyOutput holds the parsed JSON v2 result from `fibgpu verify [--parity] --json`.
type VerifyOutput struct {
	SchemaVersion        int     `json:"schema_version"`
	File                 string  `json:"file"`
	N                    string  `json:"n"`         // uint64 decimal ASCII
	Bitlen               string  `json:"bitlen"`    // uint64 decimal ASCII
	NumLimbs             string  `json:"num_limbs"` // uint64 decimal ASCII
	SHA256               string  `json:"sha256"`
	Sci                  string  `json:"sci"`
	Verified             bool    `json:"verified"`
	ChallengePrimesCount int     `json:"challenge_primes_count"`
	FibCPUCrossCheck     *bool   `json:"fibcpu_cross_check,omitempty"`
	ParityOK             *bool   `json:"parity_ok,omitempty"`
	VerifyMS             float64 `json:"verify_ms"`
	UsedPureGoZstd       bool    `json:"used_pure_go_zstd,omitempty"`
	CommandPreview       string  `json:"command_preview,omitempty"`
}

type rawVerifyJSON struct {
	SchemaVersion        int     `json:"schema_version"`
	File                 string  `json:"file"`
	N                    uint64  `json:"n"`
	Bitlen               uint64  `json:"bitlen"`
	NumLimbs             uint64  `json:"num_limbs"`
	SHA256               string  `json:"sha256"`
	Sci                  string  `json:"sci"`
	Verified             bool    `json:"verified"`
	ChallengePrimesCount int     `json:"challenge_primes_count"`
	FibCPUCrossCheck     *bool   `json:"fibcpu_cross_check"`
	ParityOK             *bool   `json:"parity_ok"`
	VerifyMS             float64 `json:"verify_ms"`
}

// VerifyFile invokes native `fibgpu(.exe) verify [--parity] [--no-fibcpu] --json <path>`.
// Under Windows (K01/Q05), if <path> is a .fibc.zst stream and `zstd` is not
// available on PATH, it transparently decompresses in O(1) RAM via pure-Go
// fibcapi.DecompressZstdToFile into `.cockpit-data/tmp/`, verifies the
// decompressed file, and deletes the temporary file in defer.
func (a *Adapter) VerifyFile(ctx context.Context, path string, parity, noFibCPU bool) (VerifyOutput, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(path) == "" {
		return VerifyOutput{}, fmt.Errorf("fibgpu verify: empty file path")
	}

	binPath, err := a.resolveNativeBinary()
	if err != nil {
		return VerifyOutput{}, err
	}

	verifyPath := path
	usedPureGoZstd := false

	isZst, err := fileHasZstdMagic(path)
	if err != nil {
		return VerifyOutput{}, fmt.Errorf("fibgpu verify: inspect %q: %w", path, err)
	}

	if isZst && a.goos == "windows" {
		if _, lpErr := a.lookPath("zstd"); lpErr != nil {
			if a.fs == nil {
				return VerifyOutput{}, errors.New("fibgpu verify: FileStore required for pure-Go zstd fallback")
			}
			tmpFile, tmpPath, tmpErr := a.fs.CreateTemp(".fibc")
			if tmpErr != nil {
				return VerifyOutput{}, fmt.Errorf("fibgpu verify: create staging temp file: %w", tmpErr)
			}
			_ = tmpFile.Close()
			defer func() { _ = os.Remove(tmpPath) }()

			src, openErr := os.Open(path)
			if openErr != nil {
				return VerifyOutput{}, fmt.Errorf("fibgpu verify: open compressed file %q: %w", path, openErr)
			}
			_, decErr := fibcapi.DecompressZstdToFile(ctx, src, tmpPath, fibcapi.DefaultMaxDecompressedBytes)
			_ = src.Close()
			if decErr != nil {
				return VerifyOutput{}, fmt.Errorf("fibgpu verify: decompress zstd fallback: %w", decErr)
			}
			verifyPath = tmpPath
			usedPureGoZstd = true
		}
	}

	args := []string{"verify", "--json"}
	if parity {
		args = append(args, "--parity")
	}
	if noFibCPU {
		args = append(args, "--no-fibcpu")
	}
	args = append(args, verifyPath)

	spec := proc.CommandSpec{
		Bin:         binPath,
		Args:        args,
		IsWSL:       false,
		GracePeriod: proc.DefaultLocalGracePeriod,
	}
	cmdPreview := proc.RedactSecrets(formatCommandPreview(binPath, args))

	stdoutBuf := proc.NewLimitedBuffer(256 * 1024)
	execRes, runErr := a.run(
		ctx,
		spec,
		func(r io.Reader) error {
			_, _ = io.Copy(stdoutBuf, r)
			return nil
		},
		nil,
	)

	if execRes.Canceled {
		return VerifyOutput{}, context.Canceled
	}
	if execRes.TimedOut {
		return VerifyOutput{}, context.DeadlineExceeded
	}
	if execRes.ExitCode != 0 {
		norm := adapters.NormalizeExit(adapters.ModuleFibGPU, execRes.ExitCode, execRes.StderrTail, "verify")
		return VerifyOutput{CommandPreview: cmdPreview, UsedPureGoZstd: usedPureGoZstd},
			fmt.Errorf("%s: %s", norm.Code, norm.Message)
	}
	if runErr != nil {
		return VerifyOutput{CommandPreview: cmdPreview, UsedPureGoZstd: usedPureGoZstd}, runErr
	}

	var parsed rawVerifyJSON
	if err := json.Unmarshal(bytes.TrimSpace(stdoutBuf.Bytes()), &parsed); err != nil {
		return VerifyOutput{CommandPreview: cmdPreview, UsedPureGoZstd: usedPureGoZstd},
			fmt.Errorf("fibgpu verify: decode JSON v2 output: %w", err)
	}
	if parsed.SchemaVersion != expectedSchemaVersion {
		return VerifyOutput{CommandPreview: cmdPreview, UsedPureGoZstd: usedPureGoZstd},
			fmt.Errorf("fibgpu verify: unexpected schema_version %d (want %d)", parsed.SchemaVersion, expectedSchemaVersion)
	}

	return VerifyOutput{
		SchemaVersion:        parsed.SchemaVersion,
		File:                 path,
		N:                    config.FormatUint64Decimal(parsed.N),
		Bitlen:               config.FormatUint64Decimal(parsed.Bitlen),
		NumLimbs:             config.FormatUint64Decimal(parsed.NumLimbs),
		SHA256:               parsed.SHA256,
		Sci:                  parsed.Sci,
		Verified:             parsed.Verified,
		ChallengePrimesCount: parsed.ChallengePrimesCount,
		FibCPUCrossCheck:     parsed.FibCPUCrossCheck,
		ParityOK:             parsed.ParityOK,
		VerifyMS:             parsed.VerifyMS,
		UsedPureGoZstd:       usedPureGoZstd,
		CommandPreview:       cmdPreview,
	}, nil
}

func fileHasZstdMagic(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()

	var magic [4]byte
	n, err := io.ReadFull(f, magic[:])
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	return fibcapi.IsZstdPrefix(magic[:n]), nil
}
