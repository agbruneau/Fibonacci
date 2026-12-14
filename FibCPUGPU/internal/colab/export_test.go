package colab

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExportStreamAndCleanup(t *testing.T) {
	t.Parallel()

	rawPayload := []byte{'F', 'I', 'B', 'C', 1, 0, 0, 0, 0x00, 0xff, 0x0d, 0x0a, 0x1a, 0x00, 0x42}
	tmpDir := t.TempDir()
	destPath := filepath.Join(tmpDir, "out.fibc")

	mrOK := &mockRunner{
		streamFn: func(ctx context.Context, spec CommandSpec) (*Stream, error) {
			joined := strings.Join(spec.Args, " ")
			if !strings.Contains(joined, "-- cat /tmp/fibcpugpu/remote.fibc") {
				t.Fatalf("unexpected SSH cat args: %s", joined)
			}
			return &Stream{
				Stdout: io.NopCloser(bytes.NewReader(rawPayload)),
				Stderr: io.NopCloser(strings.NewReader("")),
				Wait:   func() (int, error) { return 0, nil },
			}, nil
		},
	}
	if err := StreamRemoteFile(context.Background(), NewClient(mrOK, ""), ExportOptions{
		Session:    "s1",
		RemotePath: RemoteExportTempPath("remote.fibc"),
		LocalPath:  destPath,
	}); err != nil {
		t.Fatalf("StreamRemoteFile err = %v", err)
	}
	got, err := os.ReadFile(destPath)
	if err != nil || !bytes.Equal(got, rawPayload) {
		t.Fatalf("exported bytes mismatch: got=%x want=%x err=%v", got, rawPayload, err)
	}

	// Failed SSH stream must NOT commit destPath and must leave 0 .tmp files.
	failDest := filepath.Join(tmpDir, "fail.fibc")
	mrFail := &mockRunner{
		streamFn: func(ctx context.Context, spec CommandSpec) (*Stream, error) {
			return &Stream{
				Stdout: io.NopCloser(bytes.NewReader([]byte("partial"))),
				Stderr: io.NopCloser(strings.NewReader("websocket dropped")),
				Wait:   func() (int, error) { return 255, errors.New("exit 255") },
			}, nil
		},
	}
	if err := StreamRemoteFile(context.Background(), NewClient(mrFail, ""), ExportOptions{
		Session:    "s1",
		RemotePath: "/tmp/fibcpugpu/fail.fibc",
		LocalPath:  failDest,
	}); !errors.Is(err, ErrSSH) {
		t.Fatalf("expected ErrSSH on failed stream, got %v", err)
	}
	if _, sErr := os.Stat(failDest); !errors.Is(sErr, os.ErrNotExist) {
		t.Fatalf("failed export left target file behind: %v", sErr)
	}
	entries, _ := os.ReadDir(tmpDir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Fatalf("leftover .tmp file after failed export: %s", e.Name())
		}
	}

	// RemoveRemoteTemp runs under context.WithoutCancel(30s) even when parent ctx is canceled.
	var rmHadDeadline, rmCtxCanceled bool
	var rmArgs string
	mrRM := &mockRunner{
		runFn: func(ctx context.Context, spec CommandSpec) (RunResult, error) {
			_, rmHadDeadline = ctx.Deadline()
			rmCtxCanceled = ctx.Err() != nil
			rmArgs = strings.Join(spec.Args, " ")
			return RunResult{}, nil
		},
	}
	pCtx, pCancel := context.WithCancel(context.Background())
	pCancel()
	if err := RemoveRemoteTemp(pCtx, NewClient(mrRM, ""), "s1", "/tmp/fibcpugpu/remote.fibc"); err != nil {
		t.Fatalf("RemoveRemoteTemp err = %v", err)
	}
	if !rmHadDeadline || rmCtxCanceled || !strings.Contains(rmArgs, "-- rm -f /tmp/fibcpugpu/remote.fibc") {
		t.Fatalf("RemoveRemoteTemp ctx/args invalid: hasDL=%v canceled=%v args=%q", rmHadDeadline, rmCtxCanceled, rmArgs)
	}

	// Input validation, empty TempPath, canceled context, and RemoveRemoteTemp invalid cases.
	if RemoteExportTempPath("") != "/tmp/fibcpugpu/export.tmp" {
		t.Fatalf("RemoteExportTempPath(\"\") unexpected: %q", RemoteExportTempPath(""))
	}
	for _, tc := range []struct {
		client *Client
		opts   ExportOptions
	}{
		{nil, ExportOptions{Session: "s", RemotePath: "/tmp/fibcpugpu/a", LocalPath: destPath}},
		{NewClient(mrOK, ""), ExportOptions{Session: "", RemotePath: "/tmp/fibcpugpu/a", LocalPath: destPath}},
		{NewClient(mrOK, ""), ExportOptions{Session: "s", RemotePath: "rel", LocalPath: destPath}},
		{NewClient(mrOK, ""), ExportOptions{Session: "s", RemotePath: "/tmp/fibcpugpu/a", LocalPath: ""}},
		{NewClient(mrOK, ""), ExportOptions{Session: "s", RemotePath: "/tmp/fibcpugpu/a", LocalPath: tmpDir}},
	} {
		if sErr := StreamRemoteFile(context.Background(), tc.client, tc.opts); !errors.Is(sErr, ErrInvalidCommand) {
			t.Fatalf("expected ErrInvalidCommand for (%v, %+v), got %v", tc.client == nil, tc.opts, sErr)
		}
	}
	if sErr := StreamRemoteFile(pCtx, NewClient(mrOK, ""), ExportOptions{Session: "s", RemotePath: "/tmp/fibcpugpu/a", LocalPath: failDest}); !errors.Is(sErr, ErrCanceled) {
		t.Fatalf("expected ErrCanceled, got %v", sErr)
	}
	if rErr := RemoveRemoteTemp(context.Background(), nil, "s", "/tmp/fibcpugpu/a"); !errors.Is(rErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for nil client in RemoveRemoteTemp, got %v", rErr)
	}
	if rErr := RemoveRemoteTemp(context.Background(), NewClient(mrRM, ""), "", "/tmp/fibcpugpu/a"); !errors.Is(rErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for empty session in RemoveRemoteTemp, got %v", rErr)
	}
	if rErr := RemoveRemoteTemp(context.Background(), NewClient(mrRM, ""), "s", "bad"); !errors.Is(rErr, ErrInvalidCommand) {
		t.Fatalf("expected ErrInvalidCommand for bad path in RemoveRemoteTemp, got %v", rErr)
	}
	mrStreamErr := &mockRunner{
		streamFn: func(ctx context.Context, spec CommandSpec) (*Stream, error) {
			return nil, errors.New("websocket handshake error")
		},
	}
	if sErr := StreamRemoteFile(context.Background(), NewClient(mrStreamErr, ""), ExportOptions{
		Session:    "s1",
		RemotePath: "/tmp/fibcpugpu/a.fibc",
		LocalPath:  failDest,
	}); sErr == nil {
		t.Fatal("expected error when SSHStream fails in StreamRemoteFile")
	}
	mrNilStream := &mockRunner{
		streamFn: func(ctx context.Context, spec CommandSpec) (*Stream, error) {
			return &Stream{}, nil
		},
	}
	if sErr := StreamRemoteFile(context.Background(), NewClient(mrNilStream, ""), ExportOptions{
		Session:    "s1",
		RemotePath: "/tmp/fibcpugpu/a.fibc",
		LocalPath:  failDest,
	}); !errors.Is(sErr, ErrSSH) {
		t.Fatalf("expected ErrSSH on incomplete Stream handle in export, got %v", sErr)
	}
}
