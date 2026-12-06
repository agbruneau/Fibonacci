package colab_test

import (
	"archive/tar"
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

func TestDeployRemoteBuildSuccessAndTarPayload(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "engines", "cuda")
	for _, dir := range []string{
		filepath.Join(srcDir, "include"),
		filepath.Join(srcDir, "src"),
		filepath.Join(srcDir, "build"),
		filepath.Join(srcDir, ".git"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	wantFiles := map[string]string{
		"Makefile":              "remote-build:\n\tnvcc -std=c++20 -O3 -arch=native --cudart static -lcufft -lzstd src/main.cu -o ../../build/fib_cuda\n",
		"include/carry_cub.cuh": "#pragma once\n",
		"src/main.cu":           "int main() { return 0; }\n",
	}
	for rel, content := range wantFiles {
		if err := os.WriteFile(filepath.Join(srcDir, rel), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	if err := os.WriteFile(filepath.Join(srcDir, "build", "stale.o"), []byte("stale"), 0o644); err != nil {
		t.Fatalf("write stale build file: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatalf("write .git file: %v", err)
	}

	var gotSpec colab.CommandSpec
	var streamedTar bytes.Buffer
	runner := &fakeRunner{
		streamFn: func(_ context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
			gotSpec = spec
			gotSpec.Args = slices.Clone(spec.Args)
			inR, inW := io.Pipe()
			outR, outW := io.Pipe()
			errR, errW := io.Pipe()
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = io.Copy(&streamedTar, inR)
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

	client := colab.NewClient(runner, "/tmp/rb-cfg.json")
	res, err := colab.DeployRemoteBuild(t.Context(), client, colab.RemoteBuildOptions{
		Session:   "sess-rb",
		SourceDir: srcDir,
	})
	if err != nil {
		t.Fatalf("DeployRemoteBuild failed: %v", err)
	}
	if !res.Uploaded || res.RemotePath != "/tmp/fibaccel/fib_cuda" || len(res.SHA256) != 64 {
		t.Fatalf("unexpected DeployRemoteBuild result: %+v", res)
	}
	if gotSpec.Program != "colab" || gotSpec.NullStdin {
		t.Fatalf("unexpected CommandSpec program/NullStdin: %+v", gotSpec)
	}
	wantPrefix := []string{"--auth=adc", "--config", "/tmp/rb-cfg.json", "ssh", "-s", "sess-rb", "--"}
	if len(gotSpec.Args) != len(wantPrefix)+1 || !slices.Equal(gotSpec.Args[:len(wantPrefix)], wantPrefix) {
		t.Fatalf("remote-build args = %v, want prefix %v", gotSpec.Args, wantPrefix)
	}
	remoteCmd := gotSpec.Args[len(gotSpec.Args)-1]
	for _, needle := range []string{
		"tar -xf - -C /tmp/fibaccel/src",
		"make -C /tmp/fibaccel/src/engines/cuda remote-build",
		"mv -f /tmp/fibaccel/src/build/fib_cuda /tmp/fibaccel/fib_cuda",
	} {
		if !strings.Contains(remoteCmd, needle) {
			t.Errorf("remote command %q missing %q", remoteCmd, needle)
		}
	}

	// Verify tar archive entries and contents; excluded dirs must not appear.
	tr := tar.NewReader(bytes.NewReader(streamedTar.Bytes()))
	archived := make(map[string]string)
	for {
		hdr, tErr := tr.Next()
		if errors.Is(tErr, io.EOF) {
			break
		}
		if tErr != nil {
			t.Fatalf("read streamed tar: %v", tErr)
		}
		if strings.Contains(hdr.Name, "/build") || strings.Contains(hdr.Name, "/.git") {
			t.Errorf("unexpected excluded entry in tar: %q", hdr.Name)
		}
		if hdr.Typeflag == tar.TypeReg {
			data, rErr := io.ReadAll(tr)
			if rErr != nil {
				t.Fatalf("read tar entry %q: %v", hdr.Name, rErr)
			}
			archived[hdr.Name] = string(data)
		}
	}
	if len(archived) != len(wantFiles) {
		t.Fatalf("archived regular files count = %d, want %d (%v)", len(archived), len(wantFiles), archived)
	}
	for rel, wantContent := range wantFiles {
		tarName := "engines/cuda/" + rel
		if gotContent, ok := archived[tarName]; !ok || gotContent != wantContent {
			t.Errorf("tar entry %q = (%q, %t), want %q", tarName, gotContent, ok, wantContent)
		}
	}
}

func TestDeployRemoteBuildErrorsAndGuardCleanup(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcDir := filepath.Join(tmpDir, "cuda")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("mkdir srcDir: %v", err)
	}
	fileNotDir := filepath.Join(tmpDir, "regular-file")
	if err := os.WriteFile(fileNotDir, []byte("x"), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	runner := &fakeRunner{}
	client := colab.NewClient(runner, "")

	if _, err := colab.DeployRemoteBuild(t.Context(), nil, colab.RemoteBuildOptions{Session: "s", SourceDir: srcDir}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("nil client err = %v, want ErrInvalidCommand", err)
	}
	if _, err := colab.DeployRemoteBuild(t.Context(), client, colab.RemoteBuildOptions{Session: "", SourceDir: srcDir}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("empty session err = %v, want ErrInvalidCommand", err)
	}
	if _, err := colab.DeployRemoteBuild(t.Context(), client, colab.RemoteBuildOptions{Session: "s", SourceDir: ""}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("empty SourceDir err = %v, want ErrInvalidCommand", err)
	}
	if _, err := colab.DeployRemoteBuild(t.Context(), client, colab.RemoteBuildOptions{Session: "s", SourceDir: fileNotDir}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("file SourceDir err = %v, want ErrInvalidCommand", err)
	}
	if _, err := colab.DeployRemoteBuild(t.Context(), client, colab.RemoteBuildOptions{Session: "s", SourceDir: filepath.Join(tmpDir, "missing")}); !errors.Is(err, colab.ErrInfra) {
		t.Errorf("missing SourceDir err = %v, want ErrInfra", err)
	}
	// SourceDir without Makefile -> ErrInfra.
	if _, err := colab.DeployRemoteBuild(t.Context(), client, colab.RemoteBuildOptions{Session: "s", SourceDir: srcDir}); !errors.Is(err, colab.ErrInfra) {
		t.Errorf("missing Makefile err = %v, want ErrInfra", err)
	}

	if err := os.WriteFile(filepath.Join(srcDir, "Makefile"), []byte("remote-build:\n\t@true\n"), 0o644); err != nil {
		t.Fatalf("write Makefile: %v", err)
	}
	if _, err := colab.DeployRemoteBuild(t.Context(), client, colab.RemoteBuildOptions{Session: "s", SourceDir: srcDir, RemotePath: "rel/fib_cuda"}); !errors.Is(err, colab.ErrInvalidCommand) {
		t.Errorf("relative RemotePath err = %v, want ErrInvalidCommand", err)
	}

	canceledCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := colab.DeployRemoteBuild(canceledCtx, client, colab.RemoteBuildOptions{Session: "s", SourceDir: srcDir}); !errors.Is(err, colab.ErrCanceled) {
		t.Errorf("canceled context err = %v, want ErrCanceled", err)
	}

	// Simulate nvcc compilation failure during `make remote-build` after ProvisionSession,
	// verifying ErrInfra propagation and SessionGuard.Close() stop invocation.
	var stopCalls int
	nvccFailRunner := &fakeRunner{
		handler: func(_ context.Context, spec colab.CommandSpec) (colab.RunResult, error) {
			switch {
			case slices.Contains(spec.Args, "new"):
				return colab.RunResult{Stdout: "[colab] READY\n"}, nil
			case slices.Contains(spec.Args, "stop"):
				stopCalls++
				return colab.RunResult{Stdout: "[colab] STOPPED\n"}, nil
			default:
				return colab.RunResult{}, nil
			}
		},
		streamFn: func(_ context.Context, spec colab.CommandSpec) (*colab.Stream, error) {
			if len(spec.Args) < 4 || spec.Args[0] != "--auth=adc" || spec.Args[1] != "ssh" {
				t.Errorf("expected --auth=adc before ssh, got %v", spec.Args)
			}
			inR, inW := io.Pipe()
			outR, outW := io.Pipe()
			errR, errW := io.Pipe()
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = io.Copy(io.Discard, inR)
				_, _ = io.WriteString(errW, "src/cufft_fp64.cu(42): error: nvcc compilation failed\n")
				_ = outW.Close()
				_ = errW.Close()
			}()
			return &colab.Stream{
				Stdin:  inW,
				Stdout: outR,
				Stderr: errR,
				Wait: func() (int, error) {
					wg.Wait()
					return 2, errors.New("exit status 2")
				},
			}, nil
		},
	}

	nvccClient := colab.NewClient(nvccFailRunner, "")
	guard, _, provErr := colab.ProvisionSession(t.Context(), nvccClient, colab.ProvisionOptions{
		Session:     "sess-nvcc-fail",
		Accelerator: "A100",
	}, io.Discard)
	if provErr != nil {
		t.Fatalf("ProvisionSession failed: %v", provErr)
	}
	_, rbErr := colab.DeployRemoteBuild(t.Context(), nvccClient, colab.RemoteBuildOptions{
		Session:   guard.SessionName(),
		SourceDir: srcDir,
	})
	_ = guard.Close()

	if !errors.Is(rbErr, colab.ErrInfra) {
		t.Errorf("nvcc failure err = %v, want ErrInfra", rbErr)
	}
	if !strings.Contains(rbErr.Error(), "nvcc compilation failed") {
		t.Errorf("nvcc failure err = %q, want stderr diagnostic", rbErr.Error())
	}
	if stopCalls != 1 {
		t.Errorf("SessionGuard.Close stopCalls = %d, want 1", stopCalls)
	}

	// Simulate SSH transport exit 255 -> ErrSSH / ErrInfra.
	sshFailRunner := &fakeRunner{
		streamFn: func(_ context.Context, _ colab.CommandSpec) (*colab.Stream, error) {
			inR, inW := io.Pipe()
			outR, outW := io.Pipe()
			errR, errW := io.Pipe()
			var wg sync.WaitGroup
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _ = io.Copy(io.Discard, inR)
				_, _ = io.WriteString(errW, "Connection closed by remote host\n")
				_ = outW.Close()
				_ = errW.Close()
			}()
			return &colab.Stream{
				Stdin:  inW,
				Stdout: outR,
				Stderr: errR,
				Wait: func() (int, error) {
					wg.Wait()
					return 255, errors.New("exit status 255")
				},
			}, nil
		},
	}
	_, sshErr := colab.DeployRemoteBuild(t.Context(), colab.NewClient(sshFailRunner, ""), colab.RemoteBuildOptions{
		Session:   "sess-ssh-fail",
		SourceDir: srcDir,
	})
	if !errors.Is(sshErr, colab.ErrSSH) || !errors.Is(sshErr, colab.ErrInfra) {
		t.Errorf("SSH failure err = %v, want ErrSSH and ErrInfra", sshErr)
	}
}
