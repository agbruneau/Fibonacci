package colab_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/agbruneau/Fibonacci/FibAccel/internal/colab"
)

func TestEnsureBinaryDeployedCacheHitAndMiss(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "fib_flint")
	payload := []byte("\x7fELF-fake-fib-flint-binary-payload-v1")
	if err := os.WriteFile(binPath, payload, 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}
	sum := sha256.Sum256(payload)
	wantHash := hex.EncodeToString(sum[:])

	t.Run("cache_hit_skips_upload", func(t *testing.T) {
		t.Parallel()
		var streamCalled bool
		runner := &fakeRunner{
			handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
				if spec.Program != "colab" {
					t.Fatalf("program = %q, want colab", spec.Program)
				}
				wantPrefix := []string{"--auth=adc", "--config", "/tmp/cfg.json", "ssh", "-s", "sess-warm", "--"}
				if len(spec.Args) <= len(wantPrefix) || !slices.Equal(spec.Args[:len(wantPrefix)], wantPrefix) {
					t.Fatalf("unexpected colab ssh args: %v", spec.Args)
				}
				if !spec.NullStdin {
					t.Fatalf("expected NullStdin=true for sha256sum probe")
				}
				if !strings.Contains(spec.Args[len(wantPrefix)], "sha256sum /tmp/fibaccel/fib_flint") {
					t.Fatalf("unexpected probe command: %q", spec.Args[len(wantPrefix)])
				}
				return colab.RunResult{Stdout: wantHash + "  /tmp/fibaccel/fib_flint\n"}, nil
			},
			streamFn: func(_ context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
				streamCalled = true
				return nil, errors.New("unexpected StartStream on SHA-256 hit")
			},
		}

		client := colab.NewClient(runner, "/tmp/cfg.json")
		res, err := colab.EnsureBinaryDeployed(t.Context(), client, colab.DeployOptions{
			Session:   "sess-warm",
			LocalPath: binPath,
		})
		if err != nil {
			t.Fatalf("EnsureBinaryDeployed error: %v", err)
		}
		if streamCalled {
			t.Fatalf("StartStream must not be called on SHA-256 cache hit")
		}
		if res.Uploaded || res.SHA256 != wantHash || res.RemotePath != "/tmp/fibaccel/fib_flint" {
			t.Fatalf("unexpected DeployResult: %+v", res)
		}
	})

	t.Run("cache_miss_remote_absent_uploads_atomically", func(t *testing.T) {
		t.Parallel()
		var uploaded bytes.Buffer
		var uploadArgs []string
		var uploadNullStdin bool

		runner := &fakeRunner{
			handler: func(_ context.Context, _ colab.CommandSpec) (colab.RunResult, error) {
				return colab.RunResult{Stdout: ""}, nil
			},
			streamFn: func(_ context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
				uploadArgs = slices.Clone(spec.Args)
				uploadNullStdin = spec.NullStdin
				inR, inW := io.Pipe()
				outR, outW := io.Pipe()
				errR, errW := io.Pipe()
				var copyWG sync.WaitGroup
				copyWG.Add(1)
				go func() {
					defer copyWG.Done()
					_, _ = io.Copy(&uploaded, inR)
					_ = outW.Close()
					_ = errW.Close()
				}()
				return &colab.Stream{
					Stdin:  inW,
					Stdout: outR,
					Stderr: errR,
					Wait: func() (int, error) {
						copyWG.Wait()
						return 0, nil
					},
				}, nil
			},
		}

		client := colab.NewClient(runner, "/tmp/agent-2.json")
		res, err := colab.EnsureBinaryDeployed(t.Context(), client, colab.DeployOptions{
			Session:   "sess-1",
			LocalPath: binPath,
		})
		if err != nil {
			t.Fatalf("EnsureBinaryDeployed error: %v", err)
		}
		if !res.Uploaded || res.SHA256 != wantHash || res.RemotePath != "/tmp/fibaccel/fib_flint" {
			t.Fatalf("unexpected DeployResult: %+v", res)
		}
		if uploadNullStdin {
			t.Fatalf("upload stream must not set NullStdin=true")
		}
		wantArgs := []string{
			"--auth=adc",
			"--config", "/tmp/agent-2.json",
			"ssh", "-s", "sess-1", "--",
			"mkdir -p /tmp/fibaccel && cat > /tmp/fibaccel/fib_flint.tmp && chmod +x /tmp/fibaccel/fib_flint.tmp && mv -f /tmp/fibaccel/fib_flint.tmp /tmp/fibaccel/fib_flint",
		}
		if !slices.Equal(uploadArgs, wantArgs) {
			t.Fatalf("upload args = %v, want %v", uploadArgs, wantArgs)
		}
		if !bytes.Equal(uploaded.Bytes(), payload) {
			t.Fatalf("uploaded bytes mismatch: got %d bytes, want %d", uploaded.Len(), len(payload))
		}
	})

	t.Run("sha256_mismatch_reuploads_even_same_size", func(t *testing.T) {
		t.Parallel()
		differentHash := strings.Repeat("0", 64)
		var streamCount int
		runner := &fakeRunner{
			handler: func(_ context.Context, _ colab.CommandSpec) (colab.RunResult, error) {
				return colab.RunResult{Stdout: differentHash + "  /tmp/fibaccel/fib_flint\n"}, nil
			},
			streamFn: func(_ context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
				streamCount++
				inR, inW := io.Pipe()
				outR, outW := io.Pipe()
				errR, errW := io.Pipe()
				var wg sync.WaitGroup
				wg.Add(1)
				go func() {
					defer wg.Done()
					_, _ = io.Copy(io.Discard, inR)
					_ = outW.Close()
					_ = errW.Close()
				}()
				return &colab.Stream{
					Stdin:  inW,
					Stdout: outR,
					Stderr: errR,
					Wait: func() (int, error) {
						wg.Wait()
						return 0, nil
					},
				}, nil
			},
		}

		client := colab.NewClient(runner, "")
		res, err := colab.EnsureBinaryDeployed(t.Context(), client, colab.DeployOptions{
			Session:   "sess-2",
			LocalPath: binPath,
		})
		if err != nil {
			t.Fatalf("EnsureBinaryDeployed error: %v", err)
		}
		if streamCount != 1 || !res.Uploaded {
			t.Fatalf("expected 1 upload on SHA-256 mismatch, got streamCount=%d uploaded=%v", streamCount, res.Uploaded)
		}
	})
}

func TestDeployBinaryAndRemotePathExtensible(t *testing.T) {
	t.Parallel()

	if got := colab.RemoteWorkerPath("fib_cuda"); got != "/tmp/fibaccel/fib_cuda" {
		t.Fatalf("RemoteWorkerPath(fib_cuda) = %q", got)
	}
	if got := colab.RemoteWorkerPath(""); got != colab.DefaultRemoteDir {
		t.Fatalf("RemoteWorkerPath('') = %q", got)
	}

	tmpDir := t.TempDir()
	cudaPath := filepath.Join(tmpDir, "fib_cuda")
	if err := os.WriteFile(cudaPath, []byte("cuda-fatbin"), 0o755); err != nil {
		t.Fatalf("write fake cuda binary: %v", err)
	}

	var gotCmd string
	runner := &fakeRunner{
		streamFn: func(_ context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
			gotCmd = spec.Args[len(spec.Args)-1]
			inR, inW := io.Pipe()
			outR, outW := io.Pipe()
			errR, errW := io.Pipe()
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = io.Copy(io.Discard, inR)
				_ = outW.Close()
				_ = errW.Close()
			}()
			return &colab.Stream{
				Stdin:  inW,
				Stdout: outR,
				Stderr: errR,
				Wait: func() (int, error) {
					wg.Wait()
					return 0, nil
				},
			}, nil
		},
	}

	client := colab.NewClient(runner, "")
	res, err := colab.DeployBinary(t.Context(), client, colab.DeployOptions{
		Session:    "sess-gpu",
		LocalPath:  cudaPath,
		RemotePath: colab.RemoteWorkerPath("fib_cuda"),
	})
	if err != nil {
		t.Fatalf("DeployBinary error: %v", err)
	}
	if !res.Uploaded || res.RemotePath != "/tmp/fibaccel/fib_cuda" {
		t.Fatalf("unexpected DeployBinary result: %+v", res)
	}
	if !strings.Contains(gotCmd, "/tmp/fibaccel/fib_cuda.tmp") || !strings.Contains(gotCmd, "mv -f /tmp/fibaccel/fib_cuda.tmp /tmp/fibaccel/fib_cuda") {
		t.Fatalf("unexpected cuda deploy command: %q", gotCmd)
	}
}

func TestDeployErrorsAndEdgeCases(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "fib_flint")
	if err := os.WriteFile(binPath, []byte("abc"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}

	runner := &fakeRunner{}
	client := colab.NewClient(runner, "")

	if _, err := colab.EnsureBinaryDeployed(t.Context(), nil, colab.DeployOptions{Session: "s", LocalPath: binPath}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("nil client err = %v, want ErrInvalidCommand", err)
	}
	if _, err := colab.DeployBinary(t.Context(), nil, colab.DeployOptions{Session: "s", LocalPath: binPath}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("DeployBinary nil client err = %v, want ErrInvalidCommand", err)
	}
	if _, err := colab.EnsureBinaryDeployed(t.Context(), client, colab.DeployOptions{Session: "", LocalPath: binPath}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("empty session err = %v, want ErrInvalidCommand", err)
	}
	if _, err := colab.EnsureBinaryDeployed(t.Context(), client, colab.DeployOptions{Session: "s", LocalPath: ""}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("empty local path err = %v, want ErrInvalidCommand", err)
	}
	if _, err := colab.EnsureBinaryDeployed(t.Context(), client, colab.DeployOptions{Session: "s", LocalPath: binPath, RemotePath: "relative/bin"}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("relative remote path err = %v, want ErrInvalidCommand", err)
	}
	if _, err := colab.EnsureBinaryDeployed(t.Context(), client, colab.DeployOptions{Session: "s", LocalPath: tmpDir}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("directory local path err = %v, want ErrInvalidCommand", err)
	}
	if _, err := colab.EnsureBinaryDeployed(t.Context(), client, colab.DeployOptions{Session: "s", LocalPath: filepath.Join(tmpDir, "missing")}); !errors.Is(err, colab.ErrInfra) {
		t.Errorf("missing local path err = %v, want ErrInfra", err)
	}

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := colab.EnsureBinaryDeployed(canceledCtx, client, colab.DeployOptions{Session: "s", LocalPath: binPath}); !errors.Is(err, colab.ErrCanceled) {
		t.Errorf("canceled EnsureBinaryDeployed err = %v, want ErrCanceled", err)
	}
	if _, err := colab.DeployBinary(canceledCtx, client, colab.DeployOptions{Session: "s", LocalPath: binPath}); !errors.Is(err, colab.ErrCanceled) {
		t.Errorf("canceled DeployBinary err = %v, want ErrCanceled", err)
	}

	// Probe SSH failure propagates ErrSSH.
	sshFailRunner := &fakeRunner{
		alwaysResult: colab.RunResult{ExitCode: 255, Stderr: "Connection closed"},
		alwaysErr:    errors.New("exit 255"),
	}
	if _, err := colab.EnsureBinaryDeployed(t.Context(), colab.NewClient(sshFailRunner, ""), colab.DeployOptions{
		Session:   "s",
		LocalPath: binPath,
	}); !errors.Is(err, colab.ErrSSH) {
		t.Errorf("probe ssh fail err = %v, want ErrSSH", err)
	}

	// StartStream failure classifies cleanly.
	streamFailRunner := &fakeRunner{
		handler: func(_ context.Context, _ colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{}, nil
		},
		streamFn: func(_ context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
			return nil, errors.New("broken tunnel")
		},
	}
	if _, err := colab.EnsureBinaryDeployed(t.Context(), colab.NewClient(streamFailRunner, ""), colab.DeployOptions{
		Session:   "s",
		LocalPath: binPath,
	}); !errors.Is(err, colab.ErrInfra) {
		t.Errorf("stream start fail err = %v, want ErrInfra", err)
	}

	// Remote exit code 255 during upload wait returns ErrSSH.
	uploadFailRunner := &fakeRunner{
		handler: func(_ context.Context, _ colab.CommandSpec) (colab.RunResult, error) {
			return colab.RunResult{}, nil
		},
		streamFn: func(_ context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
			inR, inW := io.Pipe()
			outR, outW := io.Pipe()
			errR, errW := io.Pipe()
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = io.Copy(io.Discard, inR)
				_, _ = io.WriteString(errW, "Permission denied (publickey)")
				_ = outW.Close()
				_ = errW.Close()
			}()
			return &colab.Stream{
				Stdin:  inW,
				Stdout: outR,
				Stderr: errR,
				Wait: func() (int, error) {
					wg.Wait()
					return 255, errors.New("exit 255")
				},
			}, nil
		},
	}
	if _, err := colab.EnsureBinaryDeployed(t.Context(), colab.NewClient(uploadFailRunner, ""), colab.DeployOptions{
		Session:   "s",
		LocalPath: binPath,
	}); !errors.Is(err, colab.ErrSSH) {
		t.Errorf("upload exit 255 err = %v, want ErrSSH", err)
	}

	// Incomplete stream handle is rejected cleanly.
	nilStreamRunner := &fakeRunner{
		streamFn: func(_ context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
			return &colab.Stream{}, nil
		},
	}
	if _, err := colab.DeployBinary(t.Context(), colab.NewClient(nilStreamRunner, ""), colab.DeployOptions{
		Session:    "s",
		LocalPath:  binPath,
		RemotePath: "/tmp/custom dir/fib flint",
	}); !errors.Is(err, colab.ErrSSH) {
		t.Errorf("nil stream fields err = %v, want ErrSSH", err)
	}
}
