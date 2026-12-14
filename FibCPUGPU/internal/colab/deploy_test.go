package colab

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
	"strings"
	"testing"
)

func createTestRepoForBuild(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	for _, rel := range []string{
		"engines/common/primes_3p64.hpp",
		"engines/cuda/Makefile",
		"engines/cuda/src/main.cu",
		"engines/cuda/build/skip_dir.o",
		"engines/cuda/stale.o",
		"outside/secret.txt",
	} {
		full := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("content:"+rel+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func TestDeployTwoLevelAndRemoteBuildOpenRoot(t *testing.T) {
	t.Parallel()

	// 1. ArchiveRemoteBuildSources strictly bounded by os.OpenRoot to engines/{common,cuda}.
	repo := createTestRepoForBuild(t)
	tarBytes, tarSHA, err := ArchiveRemoteBuildSources(repo)
	if err != nil {
		t.Fatalf("ArchiveRemoteBuildSources err = %v", err)
	}
	if len(tarSHA) != 64 {
		t.Fatalf("unexpected tarSHA %q", tarSHA)
	}
	tr := tar.NewReader(bytes.NewReader(tarBytes))
	var names []string
	for {
		hdr, tErr := tr.Next()
		if errors.Is(tErr, io.EOF) {
			break
		}
		if tErr != nil {
			t.Fatalf("read tar: %v", tErr)
		}
		names = append(names, hdr.Name)
		if strings.Contains(hdr.Name, "outside") || strings.Contains(hdr.Name, "secret") {
			t.Fatalf("archive escaped engines/{common,cuda}: %q", hdr.Name)
		}
	}
	joinedNames := strings.Join(names, "|")
	if !strings.Contains(joinedNames, "engines/common/primes_3p64.hpp") || !strings.Contains(joinedNames, "engines/cuda/Makefile") {
		t.Fatalf("missing expected sources in tar: %v", names)
	}

	// Local fatbinary file for level-1 tests.
	localBinDir := t.TempDir()
	localBin := filepath.Join(localBinDir, "fibcpugpu-cuda")
	binPayload := []byte("ELF-FATBINARY-MOCK")
	if wErr := os.WriteFile(localBin, binPayload, 0o755); wErr != nil {
		t.Fatal(wErr)
	}
	sum := sha256.Sum256(binPayload)
	localSHA := hex.EncodeToString(sum[:])

	// 2. Level-1 fatbinary skipped when remote sha256 matches and glibc >= 2.39 && driver >= 580.
	mrHit := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			switch {
			case strings.Contains(joined, "nvidia-smi"):
				return RunResult{Stdout: "580.82.07\n"}, nil
			case strings.Contains(joined, "ldd --version"):
				return RunResult{Stdout: "ldd (Ubuntu GLIBC 2.39-0ubuntu8.4) 2.39\n"}, nil
			case strings.Contains(joined, "sha256sum /tmp/fibcpugpu/fibcpugpu-cuda"):
				return RunResult{Stdout: localSHA + "  /tmp/fibcpugpu/fibcpugpu-cuda\n"}, nil
			default:
				return RunResult{ExitCode: 1}, errors.New("unexpected upload on SHA-256 match: " + joined)
			}
		},
	}
	resHit, err := DeployCUDAWorker(context.Background(), NewClient(mrHit, ""), CUDADeployOptions{
		Session:         "s-l4",
		LocalBinaryPath: localBin,
		RepoRoot:        repo,
	})
	if err != nil {
		t.Fatalf("fatbinary cache hit err = %v", err)
	}
	if resHit.Uploaded || !resHit.CacheHit || resHit.RemoteBuilt || resHit.SHA256 != localSHA {
		t.Fatalf("unexpected fatbinary hit res = %+v", resHit)
	}

	// 3. Level-1 upload when remote binary missing; verify ZERO shell operators in SSH args.
	var uploadBuf bytes.Buffer
	mrUpload := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			for _, op := range []string{"&&", "||", ";", ">", "export "} {
				if strings.Contains(joined, op) {
					t.Fatalf("shell operator %q found in SSH command: %s", op, joined)
				}
			}
			switch {
			case strings.Contains(joined, "nvidia-smi"):
				return RunResult{Stdout: "580.82.07\n"}, nil
			case strings.Contains(joined, "ldd --version"):
				return RunResult{Stdout: "ldd (Ubuntu GLIBC 2.39) 2.39\n"}, nil
			case strings.Contains(joined, "sha256sum"):
				return RunResult{ExitCode: 1, Stderr: "No such file"}, errors.New("exit 1")
			default:
				return RunResult{}, nil
			}
		},
		streamFn: func(ctx context.Context, spec CommandSpec) (*Stream, error) {
			prIn, pwIn := io.Pipe()
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = io.Copy(&uploadBuf, prIn)
				_ = prIn.Close()
			}()
			return &Stream{
				Stdin:  pwIn,
				Stdout: io.NopCloser(strings.NewReader("")),
				Stderr: io.NopCloser(strings.NewReader("")),
				Wait: func() (int, error) {
					<-done
					return 0, nil
				},
			}, nil
		},
	}
	resUp, err := DeployCUDAWorker(context.Background(), NewClient(mrUpload, ""), CUDADeployOptions{
		Session:         "s-l4",
		LocalBinaryPath: localBin,
		RepoRoot:        repo,
	})
	if err != nil || !resUp.Uploaded || resUp.RemoteBuilt {
		t.Fatalf("fatbinary upload got (%+v, %v)", resUp, err)
	}
	if uploadBuf.String() != string(binPayload) {
		t.Fatalf("uploaded fatbinary mismatch: %q", uploadBuf.String())
	}

	// 4. Automatic fallback to DeployRemoteCUDABuild when glibc < 2.39 or driver < 580 or local absent.
	for _, tc := range []struct {
		name      string
		driverOut string
		glibcOut  string
		localPath string
	}{
		{"old_glibc", "580.82.07\n", "ldd (Ubuntu GLIBC 2.35) 2.35\n", localBin},
		{"old_driver", "550.54.15\n", "ldd (Ubuntu GLIBC 2.39) 2.39\n", localBin},
		{"missing_local_bin", "580.82.07\n", "ldd (Ubuntu GLIBC 2.39) 2.39\n", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sawMakeRemoteBuild bool
			mrFB := &mockRunner{
				runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
					joined := strings.Join(spec.Args, " ")
					for _, op := range []string{"&&", "||", ";", ">", "export "} {
						if strings.Contains(joined, op) {
							t.Fatalf("shell operator %q in remote-build SSH command: %s", op, joined)
						}
					}
					switch {
					case strings.Contains(joined, "nvidia-smi"):
						return RunResult{Stdout: tc.driverOut}, nil
					case strings.Contains(joined, "ldd --version"):
						return RunResult{Stdout: tc.glibcOut}, nil
					case strings.Contains(joined, "test -f /tmp/fibcpugpu/.build-"+tarSHA[:16]):
						return RunResult{ExitCode: 1}, errors.New("cache miss")
					case strings.Contains(joined, "make -C /tmp/fibcpugpu/src/engines/cuda remote-build"):
						sawMakeRemoteBuild = true
						return RunResult{}, nil
					default:
						return RunResult{}, nil
					}
				},
				streamFn: func(ctx context.Context, spec CommandSpec) (*Stream, error) {
					prIn, pwIn := io.Pipe()
					done := make(chan struct{})
					go func() {
						defer close(done)
						_, _ = io.Copy(io.Discard, prIn)
						_ = prIn.Close()
					}()
					return &Stream{
						Stdin:  pwIn,
						Stdout: io.NopCloser(strings.NewReader("")),
						Stderr: io.NopCloser(strings.NewReader("")),
						Wait: func() (int, error) {
							<-done
							return 0, nil
						},
					}, nil
				},
			}
			fbRes, fbErr := DeployCUDAWorker(context.Background(), NewClient(mrFB, ""), CUDADeployOptions{
				Session:         "s-fb",
				LocalBinaryPath: tc.localPath,
				RepoRoot:        repo,
			})
			if fbErr != nil || !fbRes.RemoteBuilt || !fbRes.Uploaded || !sawMakeRemoteBuild {
				t.Fatalf("%s fallback res=%+v err=%v sawMake=%v", tc.name, fbRes, fbErr, sawMakeRemoteBuild)
			}
		})
	}

	// 5. Cache hit on .build-<sha16> skips tar upload and make remote-build.
	mrCacheHit := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			if strings.Contains(joined, "test -f /tmp/fibcpugpu/.build-"+tarSHA[:16]) || strings.Contains(joined, "test -x /tmp/fibcpugpu/fibcpugpu-cuda") {
				return RunResult{}, nil
			}
			return RunResult{ExitCode: 1}, errors.New("unexpected rebuild on cache hit: " + joined)
		},
	}
	cacheRes, err := DeployRemoteCUDABuild(context.Background(), NewClient(mrCacheHit, ""), RemoteBuildOptions{
		Session:  "s-cache",
		RepoRoot: repo,
	})
	if err != nil || !cacheRes.CacheHit || cacheRes.Uploaded || !cacheRes.RemoteBuilt {
		t.Fatalf("remote-build cache hit res=%+v err=%v", cacheRes, err)
	}

	// 6. ValidateRemotePath rejects traversal and shell metacharacters.
	for _, bad := range []string{"", "relative/path", "/", "/tmp/", "/tmp/../etc/passwd", "/tmp/a;rm", "/tmp/a b"} {
		if vErr := ValidateRemotePath(bad); !errors.Is(vErr, ErrInvalidCommand) {
			t.Fatalf("ValidateRemotePath(%q) = %v, want ErrInvalidCommand", bad, vErr)
		}
	}

	// 7. EnsureBinaryDeployed for CPU worker (upload + SHA-256 skip + error paths).
	cpuUploads := 0
	mrCPU := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			if strings.Contains(joined, "sha256sum") {
				if cpuUploads == 0 {
					return RunResult{ExitCode: 1, Stderr: "missing"}, errors.New("exit 1")
				}
				return RunResult{Stdout: localSHA + "  /tmp/fibcpugpu/fibcpugpu-cpu\n"}, nil
			}
			return RunResult{}, nil
		},
		streamFn: func(ctx context.Context, spec CommandSpec) (*Stream, error) {
			cpuUploads++
			prIn, pwIn := io.Pipe()
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = io.Copy(io.Discard, prIn)
				_ = prIn.Close()
			}()
			return &Stream{
				Stdin:  pwIn,
				Stdout: io.NopCloser(strings.NewReader("")),
				Stderr: io.NopCloser(strings.NewReader("")),
				Wait: func() (int, error) {
					<-done
					return 0, nil
				},
			}, nil
		},
	}
	cCPU := NewClient(mrCPU, "")
	dRes1, dErr1 := EnsureBinaryDeployed(context.Background(), cCPU, DeployOptions{
		Session:    "s-cpu",
		LocalPath:  localBin,
		RemotePath: RemoteWorkerPath("fibcpugpu-cpu"),
	})
	if dErr1 != nil || !dRes1.Uploaded || dRes1.CacheHit {
		t.Fatalf("EnsureBinaryDeployed upload = (%+v, %v)", dRes1, dErr1)
	}
	dRes2, dErr2 := EnsureBinaryDeployed(context.Background(), cCPU, DeployOptions{
		Session:    "s-cpu",
		LocalPath:  localBin,
		RemotePath: RemoteWorkerPath("fibcpugpu-cpu"),
	})
	if dErr2 != nil || dRes2.Uploaded || !dRes2.CacheHit {
		t.Fatalf("EnsureBinaryDeployed cache hit = (%+v, %v)", dRes2, dErr2)
	}
	if _, dErrBad := EnsureBinaryDeployed(context.Background(), cCPU, DeployOptions{Session: "", LocalPath: localBin}); !errors.Is(dErrBad, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for empty session, got %v", dErrBad)
	}
	if _, dErrDir := EnsureBinaryDeployed(context.Background(), cCPU, DeployOptions{Session: "s", LocalPath: localBinDir}); !errors.Is(dErrDir, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for dir LocalPath, got %v", dErrDir)
	}
	closeStreamPipes(&Stream{
		Stdin:  nopWriteCloser{},
		Stdout: io.NopCloser(strings.NewReader("")),
		Stderr: io.NopCloser(strings.NewReader("")),
	})

	// 8. RemoteWorkerPath, ProbeRemoteRuntime validation, and remote-build failure paths.
	if RemoteWorkerPath("") != DefaultRemoteDir || RemoteWorkerPath("fibcpugpu-cuda") != "/tmp/fibcpugpu/fibcpugpu-cuda" {
		t.Fatal("RemoteWorkerPath mismatch")
	}
	if _, pErr := ProbeRemoteRuntime(context.Background(), cCPU, "", "/tmp/fibcpugpu/bin"); !errors.Is(pErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for empty session in ProbeRemoteRuntime, got %v", pErr)
	}
	if _, dErr := DeployCUDAWorker(context.Background(), nil, CUDADeployOptions{Session: "s"}); !errors.Is(dErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for nil client, got %v", dErr)
	}
	if _, dErr := DeployCUDAWorker(context.Background(), cCPU, CUDADeployOptions{Session: ""}); !errors.Is(dErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for empty session, got %v", dErr)
	}
	if _, rErr := DeployRemoteCUDABuild(context.Background(), nil, RemoteBuildOptions{Session: "s", RepoRoot: repo}); !errors.Is(rErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for nil client in DeployRemoteCUDABuild, got %v", rErr)
	}
	if _, rErr := DeployRemoteCUDABuild(context.Background(), cCPU, RemoteBuildOptions{Session: "s", RepoRoot: ""}); !errors.Is(rErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for empty RepoRoot, got %v", rErr)
	}
	mrMakeFail := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			if strings.Contains(joined, "test -f ") {
				return RunResult{ExitCode: 1}, errors.New("miss")
			}
			if strings.Contains(joined, "make -C ") {
				return RunResult{ExitCode: 2, Stderr: "nvcc error"}, errors.New("exit 2")
			}
			return RunResult{}, nil
		},
		streamFn: func(ctx context.Context, spec CommandSpec) (*Stream, error) {
			prIn, pwIn := io.Pipe()
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = io.Copy(io.Discard, prIn)
				_ = prIn.Close()
			}()
			return &Stream{
				Stdin:  pwIn,
				Stdout: io.NopCloser(strings.NewReader("")),
				Stderr: io.NopCloser(strings.NewReader("")),
				Wait:   func() (int, error) { <-done; return 0, nil },
			}, nil
		},
	}
	if _, mErr := DeployRemoteCUDABuild(context.Background(), NewClient(mrMakeFail, ""), RemoteBuildOptions{Session: "s1", RepoRoot: repo}); !errors.Is(mErr, ErrInfra) {
		t.Fatalf("expected ErrInfra on remote make failure, got %v", mErr)
	}
	mrSHAMismatch := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			joined := strings.Join(spec.Args, " ")
			if strings.Contains(joined, "sha256sum") {
				return RunResult{Stdout: strings.Repeat("0", 64) + "  /tmp/fibcpugpu/fibcpugpu-cpu\n"}, nil
			}
			return RunResult{}, nil
		},
		streamFn: mrMakeFail.streamFn,
	}
	dMismatch, sErr := EnsureBinaryDeployed(context.Background(), NewClient(mrSHAMismatch, ""), DeployOptions{
		Session:    "s1",
		LocalPath:  localBin,
		RemotePath: "/tmp/fibcpugpu/fibcpugpu-cpu",
	})
	if sErr != nil || !dMismatch.Uploaded || dMismatch.CacheHit {
		t.Fatalf("expected upload when remote SHA mismatches, got (%+v, %v)", dMismatch, sErr)
	}
	mrStreamFail := &mockRunner{
		runFn: mrSHAMismatch.runFn,
		streamFn: func(ctx context.Context, spec CommandSpec) (*Stream, error) {
			return &Stream{
				Stdin:  nopWriteCloser{},
				Stdout: io.NopCloser(strings.NewReader("")),
				Stderr: io.NopCloser(strings.NewReader("websocket dropped")),
				Wait:   func() (int, error) { return 255, errors.New("exit 255") },
			}, nil
		},
	}
	if _, sfErr := EnsureBinaryDeployed(context.Background(), NewClient(mrStreamFail, ""), DeployOptions{
		Session:    "s1",
		LocalPath:  localBin,
		RemotePath: "/tmp/fibcpugpu/fibcpugpu-cpu",
	}); !errors.Is(sfErr, ErrSSH) {
		t.Fatalf("expected ErrSSH on upload stream failure, got %v", sfErr)
	}

	// 9. ForceRemoteBuild + custom RemotePath + GLIBC edge cases + ProbeRemoteRuntime fatal SSH.
	resForce, fErr := DeployCUDAWorker(context.Background(), NewClient(mrCacheHit, ""), CUDADeployOptions{
		Session:          "s-force",
		LocalBinaryPath:  localBin,
		RepoRoot:         repo,
		ForceRemoteBuild: true,
	})
	if fErr != nil || !resForce.RemoteBuilt || !resForce.CacheHit {
		t.Fatalf("ForceRemoteBuild cache hit = (%+v, %v)", resForce, fErr)
	}
	if isGLIBCAtLeast239("2.38") || !isGLIBCAtLeast239("3.0") || isGLIBCAtLeast239("bad") {
		t.Fatal("isGLIBCAtLeast239 edge mismatch")
	}
	mrFatalProbe := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			return RunResult{ExitCode: 255, Stderr: "Permission denied (publickey)"}, errors.New("exit 255")
		},
	}
	if _, pErr := ProbeRemoteRuntime(context.Background(), NewClient(mrFatalProbe, ""), "s1", "/tmp/fibcpugpu/bin"); !errors.Is(pErr, ErrSSH) {
		t.Fatalf("ProbeRemoteRuntime fatal SSH = %v, want ErrSSH", pErr)
	}
	for _, failToken := range []string{"mkdir", "rm", "chmod", "mv"} {
		token := failToken
		mrStepFail := &mockRunner{
			runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
				joined := strings.Join(spec.Args, " ")
				if strings.Contains(joined, "test -f ") {
					return RunResult{ExitCode: 1}, errors.New("miss")
				}
				if strings.Contains(joined, token) {
					return RunResult{ExitCode: 1, Stderr: "step fail " + token}, errors.New("exit 1")
				}
				return RunResult{}, nil
			},
			streamFn: mrMakeFail.streamFn,
		}
		if _, sErr := DeployRemoteCUDABuild(context.Background(), NewClient(mrStepFail, ""), RemoteBuildOptions{
			Session:    "s1",
			RepoRoot:   repo,
			RemotePath: "/tmp/custom_cuda/fibcpugpu-cuda",
		}); !errors.Is(sErr, ErrInfra) {
			t.Fatalf("expected step %q error, got %v", token, sErr)
		}
	}
	canceledCtx, cancelNow := context.WithCancel(context.Background())
	cancelNow()
	if _, cErr := DeployCUDAWorker(canceledCtx, cCPU, CUDADeployOptions{Session: "s1"}); !errors.Is(cErr, ErrCanceled) {
		t.Fatalf("expected ErrCanceled in DeployCUDAWorker, got %v", cErr)
	}
	if _, _, aErr := ArchiveRemoteBuildSources(filepath.Join(repo, "missing")); !errors.Is(aErr, ErrInfra) {
		t.Fatalf("expected ErrInfra for missing repo root, got %v", aErr)
	}
	noCommon := t.TempDir()
	_ = os.MkdirAll(filepath.Join(noCommon, "engines", "cuda"), 0o755)
	_ = os.WriteFile(filepath.Join(noCommon, "engines", "cuda", "Makefile"), []byte("all:\n"), 0o644)
	if _, _, aErr := ArchiveRemoteBuildSources(noCommon); !errors.Is(aErr, ErrInfra) {
		t.Fatalf("expected ErrInfra for missing engines/common, got %v", aErr)
	}
	noCuda := t.TempDir()
	_ = os.MkdirAll(filepath.Join(noCuda, "engines", "common"), 0o755)
	if _, _, aErr := ArchiveRemoteBuildSources(noCuda); !errors.Is(aErr, ErrInfra) {
		t.Fatalf("expected ErrInfra for missing engines/cuda/Makefile, got %v", aErr)
	}
	if sErr := streamReaderOverSSH(context.Background(), NewClient(&mockRunner{
		streamFn: func(ctx context.Context, spec CommandSpec) (*Stream, error) {
			return &Stream{}, nil
		},
	}, ""), "s1", strings.NewReader("x"), "dd"); !errors.Is(sErr, ErrSSH) {
		t.Fatalf("expected ErrSSH on incomplete stream handle, got %v", sErr)
	}
}

type nopWriteCloser struct{}

func (nopWriteCloser) Write(p []byte) (int, error) { return len(p), nil }
func (nopWriteCloser) Close() error                { return nil }
