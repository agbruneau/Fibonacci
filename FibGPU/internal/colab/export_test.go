package colab_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/agbruneau/Fibonacci/FibGPU/internal/colab"
)

type streamSeqRunner struct {
	runFn    func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error)
	streamFn func(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error)
}

func (r *streamSeqRunner) Run(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
	if r.runFn != nil {
		return r.runFn(ctx, spec)
	}
	return colab.RunResult{}, nil
}

func (r *streamSeqRunner) StartStream(ctx context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
	if r.streamFn != nil {
		return r.streamFn(ctx, spec)
	}
	return nil, errors.New("unexpected StartStream call")
}

type failingTailReader struct {
	prefix []byte
	pos    int
	err    error
}

func (r *failingTailReader) Read(p []byte) (int, error) {
	if r.pos < len(r.prefix) {
		n := copy(p, r.prefix[r.pos:])
		r.pos += n
		return n, nil
	}
	return 0, r.err
}

func (r *failingTailReader) Close() error { return nil }

func TestStreamRemoteFileByteExactRawBinary(t *testing.T) {
	t.Parallel()

	rawPayload := []byte{
		'F', 'I', 'B', 'C', 1, 0, 0, 0,
		0x00, 0x0A, 0x0D, 0x1A, 0xFF, 0xFE, 0x00, 0x0D,
		0x0A, 0x1A, 0x00, 0xFF, 0x7F, 0x80, 0x81, 0x04,
	}

	var seenArgs []string
	var seenNullStdin bool
	runner := &streamSeqRunner{
		streamFn: func(_ context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
			seenArgs = slices.Clone(spec.Args)
			seenNullStdin = spec.NullStdin
			return &colab.Stream{
				Stdout: io.NopCloser(bytes.NewReader(rawPayload)),
				Stderr: io.NopCloser(strings.NewReader("")),
				Wait:   func() (int, error) { return 0, nil },
			}, nil
		},
	}

	client := colab.NewClient(runner, "/tmp/cfg.json")
	dest := filepath.Join(t.TempDir(), "out.fibc")

	if err := colab.StreamRemoteFile(t.Context(), client, colab.ExportOptions{
		Session:    "fibgpu-j3",
		RemotePath: "/tmp/fibgpu/export-123.fibc",
		LocalPath:  dest,
	}); err != nil {
		t.Fatalf("StreamRemoteFile failed: %v", err)
	}

	if !seenNullStdin {
		t.Error("expected NullStdin=true (</dev/null) on non-PTY cat stream")
	}
	wantArgs := []string{"--auth=adc", "--config", "/tmp/cfg.json", "ssh", "-s", "fibgpu-j3", "--", "cat", "/tmp/fibgpu/export-123.fibc"}
	if !slices.Equal(seenArgs, wantArgs) {
		t.Errorf("ssh args = %v, want %v", seenArgs, wantArgs)
	}

	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read exported file: %v", err)
	}
	if !bytes.Equal(got, rawPayload) {
		t.Errorf("raw binary mismatch: got %x, want %x", got, rawPayload)
	}

	entries, err := os.ReadDir(filepath.Dir(dest))
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "out.fibc" {
		t.Errorf("unexpected temp artifacts left in dest dir: %+v", entries)
	}
}

func TestStreamRemoteFileFailureLeavesNoLocalFileAndCleansTmp(t *testing.T) {
	t.Parallel()

	destDir := t.TempDir()

	cases := []struct {
		name     string
		streamFn func(context.Context, colab.CommandSpec) (*colab.Stream, error)
		wantErr  error
	}{
		{
			name: "midstream_ssh_exit_255",
			streamFn: func(context.Context, colab.CommandSpec) (*colab.Stream, error) {
				return &colab.Stream{
					Stdout: io.NopCloser(bytes.NewReader([]byte("partial-header"))),
					Stderr: io.NopCloser(strings.NewReader("Connection reset by peer")),
					Wait:   func() (int, error) { return 255, errors.New("exit status 255") },
				}, nil
			},
			wantErr: colab.ErrSSH,
		},
		{
			name: "midstream_read_io_error",
			streamFn: func(context.Context, colab.CommandSpec) (*colab.Stream, error) {
				return &colab.Stream{
					Stdout: &failingTailReader{prefix: []byte{0x00, 0xFF}, err: io.ErrUnexpectedEOF},
					Stderr: io.NopCloser(strings.NewReader("")),
					Wait:   func() (int, error) { return 0, nil },
				}, nil
			},
			wantErr: colab.ErrSSH,
		},
		{
			name: "start_stream_error",
			streamFn: func(context.Context, colab.CommandSpec) (*colab.Stream, error) {
				return nil, errors.New("ssh handshake timeout")
			},
			wantErr: colab.ErrInfra,
		},
		{
			name: "incomplete_stream_handle",
			streamFn: func(context.Context, colab.CommandSpec) (*colab.Stream, error) {
				return &colab.Stream{}, nil
			},
			wantErr: colab.ErrSSH,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			subDir := filepath.Join(destDir, tc.name)
			if err := os.MkdirAll(subDir, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			target := filepath.Join(subDir, "broken.fibc")
			client := colab.NewClient(&streamSeqRunner{streamFn: tc.streamFn}, "")
			err := colab.StreamRemoteFile(t.Context(), client, colab.ExportOptions{
				Session:    "s1",
				RemotePath: "/tmp/fibgpu/export.fibc",
				LocalPath:  target,
			})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("got err=%v, want %v", err, tc.wantErr)
			}
			if _, statErr := os.Stat(target); !errors.Is(statErr, os.ErrNotExist) {
				t.Errorf("partial local target %s must not exist on failure (stat=%v)", target, statErr)
			}
			entries, rErr := os.ReadDir(subDir)
			if rErr != nil {
				t.Fatalf("readdir: %v", rErr)
			}
			if len(entries) != 0 {
				t.Errorf("staging temp file was not cleaned up: %+v", entries)
			}
		})
	}
}

func TestRemoveRemoteTempUsesWithoutCancel(t *testing.T) {
	t.Parallel()

	var cleanedCmd string
	var ctxWasActive bool
	var ctxHasDeadline bool
	runner := &streamSeqRunner{
		runFn: func(ctx context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			ctxWasActive = (ctx.Err() == nil)
			_, ctxHasDeadline = ctx.Deadline()
			cleanedCmd = strings.Join(spec.Args, " ")
			if !spec.NullStdin {
				t.Error("expected NullStdin=true on RemoveRemoteTemp")
			}
			return colab.RunResult{}, nil
		},
	}

	client := colab.NewClient(runner, "")
	canceled, cancel := context.WithCancel(t.Context())
	cancel()

	if err := colab.RemoveRemoteTemp(canceled, client, "fibgpu-j3", "/tmp/fibgpu/export-abc.fibc"); err != nil {
		t.Fatalf("RemoveRemoteTemp under canceled ctx failed: %v", err)
	}
	if !ctxWasActive {
		t.Error("expected RemoveRemoteTemp to pass non-canceled WithoutCancel context to runner")
	}
	if !ctxHasDeadline {
		t.Error("expected RemoveRemoteTemp to bound cleanup context with DefaultStopTimeout (GO-ANOM-08)")
	}
	if !strings.Contains(cleanedCmd, "rm -f /tmp/fibgpu/export-abc.fibc") {
		t.Errorf("unexpected cleanup cmd: %q", cleanedCmd)
	}
}

func TestExportHelpersAndValidation(t *testing.T) {
	t.Parallel()

	if got := colab.RemoteExportTempPath("dir/file.fibc"); got != "/tmp/fibgpu/file.fibc" {
		t.Errorf("RemoteExportTempPath = %q, want /tmp/fibgpu/file.fibc", got)
	}
	if got := colab.RemoteExportTempPath("   "); got != "/tmp/fibgpu/export.tmp" {
		t.Errorf("RemoteExportTempPath blank = %q, want /tmp/fibgpu/export.tmp", got)
	}

	client := colab.NewClient(&streamSeqRunner{}, "")
	if err := colab.StreamRemoteFile(t.Context(), nil, colab.ExportOptions{Session: "s1", RemotePath: "/tmp/a", LocalPath: "b"}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("nil client err = %v", err)
	}
	if err := colab.StreamRemoteFile(t.Context(), client, colab.ExportOptions{Session: "", RemotePath: "/tmp/a", LocalPath: "b"}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("empty session err = %v", err)
	}
	if err := colab.StreamRemoteFile(t.Context(), client, colab.ExportOptions{Session: "s1", RemotePath: "rel/path", LocalPath: "b"}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("relative remote path err = %v", err)
	}
	if err := colab.StreamRemoteFile(t.Context(), client, colab.ExportOptions{Session: "s1", RemotePath: "/tmp/a", LocalPath: t.TempDir()}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("dir local dest err = %v", err)
	}
	if err := colab.StreamRemoteFile(t.Context(), client, colab.ExportOptions{Session: "s1", RemotePath: "/tmp/a", LocalPath: filepath.Join(t.TempDir(), "missing", "f.fibc")}); !errors.Is(err, colab.ErrInfra) {
		t.Errorf("missing parent dir err = %v", err)
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if err := colab.StreamRemoteFile(canceled, client, colab.ExportOptions{Session: "s1", RemotePath: "/tmp/a", LocalPath: filepath.Join(t.TempDir(), "f.fibc")}); !errors.Is(err, colab.ErrCanceled) {
		t.Errorf("canceled stream err = %v", err)
	}

	if err := colab.RemoveRemoteTemp(t.Context(), nil, "s1", "/tmp/a"); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("RemoveRemoteTemp nil client err = %v", err)
	}
	if err := colab.RemoveRemoteTemp(t.Context(), client, "", "/tmp/a"); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("RemoveRemoteTemp empty session err = %v", err)
	}
	if err := colab.RemoveRemoteTemp(t.Context(), client, "s1", "/"); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("RemoveRemoteTemp root path err = %v", err)
	}
}
