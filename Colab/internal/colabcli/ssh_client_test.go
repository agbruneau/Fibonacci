package colabcli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const fakeSSHProgramSource = `package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	begin = "FIBCOLAB_AGENT_BEGIN_7F3A"
	end   = "FIBCOLAB_AGENT_END_7F3A"
)

type spec struct {
	Op        string   ` + "`json:\"op\"`" + `
	Argv      []string ` + "`json:\"argv,omitempty\"`" + `
	Path      string   ` + "`json:\"path,omitempty\"`" + `
	Dirs      []string ` + "`json:\"dirs,omitempty\"`" + `
	ShredDirs []string ` + "`json:\"shred_dirs,omitempty\"`" + `
	WorkDir   string   ` + "`json:\"work_dir,omitempty\"`" + `
	MaxBytes  int64    ` + "`json:\"max_bytes,omitempty\"`" + `
	Mode      uint32   ` + "`json:\"mode,omitempty\"`" + `
}

func emit(v any) {
	b, _ := json.Marshal(v)
	fmt.Printf("%s\n%s\n%s\n", begin, string(b), end)
}

func readFrame(br *bufio.Reader) ([]byte, error) {
	line, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil || n < 0 {
		return nil, fmt.Errorf("bad frame len %q", line)
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(br, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func mapPath(root, remote string) string {
	trimmed := strings.TrimPrefix(filepath.ToSlash(remote), "/")
	return filepath.Join(root, filepath.FromSlash(trimmed))
}

func main() {
	args := os.Args[1:]
	if logPath := os.Getenv("FAKE_SSH_ARGV_LOG"); logPath != "" {
		raw, _ := json.Marshal(args)
		f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err == nil {
			_, _ = f.Write(append(raw, '\n'))
			_ = f.Close()
		}
	}
	if len(args) == 1 && args[0] == "-V" {
		fmt.Fprintln(os.Stderr, "OpenSSH_9.6p1 Ubuntu-3ubuntu13, OpenSSL 3.0.13")
		return
	}
	if codeStr := os.Getenv("FAKE_SSH_FAIL_RC"); codeStr != "" {
		rc, _ := strconv.Atoi(codeStr)
		fmt.Fprintln(os.Stderr, os.Getenv("FAKE_SSH_FAIL_MSG"))
		os.Exit(rc)
	}

	root := os.Getenv("FAKE_SSH_ROOT")
	br := bufio.NewReader(os.Stdin)
	if _, err := readFrame(br); err != nil {
		emit(map[string]any{"rc": 2, "error": "agent frame: " + err.Error()})
		return
	}
	specRaw, err := readFrame(br)
	if err != nil {
		emit(map[string]any{"rc": 2, "error": "spec frame: " + err.Error()})
		return
	}
	var sp spec
	if err := json.Unmarshal(specRaw, &sp); err != nil {
		emit(map[string]any{"rc": 2, "error": "spec json: " + err.Error()})
		return
	}

	switch sp.Op {
	case "probe":
		fsType := os.Getenv("FAKE_SSH_WORK_FS")
		if fsType == "" {
			fsType = "ext4"
		}
		emit(map[string]any{
			"rc": 0,
			"data": map[string]any{
				"arch":            "aarch64",
				"work_dir":        sp.WorkDir,
				"work_fs_type":    fsType,
				"work_free_bytes": uint64(2) << 40,
				"gpu_name":        "NVIDIA H100",
				"punch_hole_ok":   true,
			},
		})
	case "exec":
		emit(map[string]any{
			"rc":     0,
			"stdout": "exec:" + strings.Join(sp.Argv, "|"),
			"stderr": "",
		})
	case "purge":
		for _, d := range append(sp.ShredDirs, sp.Dirs...) {
			_ = os.RemoveAll(mapPath(root, d))
		}
		emit(map[string]any{"rc": 0, "residual_bytes": 0})
	case "upload_stream":
		payload, pErr := readFrame(br)
		if pErr != nil {
			emit(map[string]any{"rc": 2, "error": pErr.Error()})
			return
		}
		dst := mapPath(root, sp.Path)
		if mkErr := os.MkdirAll(filepath.Dir(dst), 0o700); mkErr != nil {
			emit(map[string]any{"rc": 1, "error": mkErr.Error()})
			return
		}
		if wErr := os.WriteFile(dst, payload, 0o600); wErr != nil {
			emit(map[string]any{"rc": 1, "error": wErr.Error()})
			return
		}
		emit(map[string]any{"rc": 0, "data": map[string]any{"bytes": len(payload)}})
	case "download_stream":
		src := mapPath(root, sp.Path)
		raw, rErr := os.ReadFile(src)
		if rErr != nil {
			emit(map[string]any{"rc": 1, "error": rErr.Error()})
			return
		}
		if sp.MaxBytes > 0 && int64(len(raw)) > sp.MaxBytes {
			emit(map[string]any{"rc": 4, "error": "exceeds max_bytes"})
			return
		}
		emit(map[string]any{"rc": 0, "data": map[string]any{"size": len(raw)}})
		fmt.Printf("%d\n", len(raw))
		_, _ = os.Stdout.Write(raw)
	default:
		emit(map[string]any{"rc": 2, "error": "unknown op"})
	}
}
`

func buildFakeSSHBinary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "main.go")
	if err := os.WriteFile(srcPath, []byte(fakeSSHProgramSource), 0o600); err != nil {
		t.Fatalf("write fake ssh source: %v", err)
	}
	binName := "fake-ssh"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(dir, binName)
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", binPath, srcPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake ssh binary: %v\n%s", err, string(out))
	}
	return binPath
}

func makeTempSSHKey(t *testing.T, perm os.FileMode) string {
	t.Helper()
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, []byte("-----BEGIN OPENSSH PRIVATE KEY-----\ntest\n-----END OPENSSH PRIVATE KEY-----\n"), perm); err != nil {
		t.Fatalf("write key: %v", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(keyPath, perm); err != nil {
			t.Fatalf("chmod key: %v", err)
		}
	}
	return keyPath
}

func assertHardenedSSHArgs(args []string) error {
	requiredPairs := [][2]string{
		{"-F", "none"},
		{"-o", "BatchMode=yes"},
		{"-o", "StrictHostKeyChecking=yes"},
		{"-o", "IdentitiesOnly=yes"},
		{"-o", "ConnectTimeout=15"},
		{"-o", "ServerAliveInterval=30"},
		{"-o", "ServerAliveCountMax=3"},
		{"-o", "LogLevel=ERROR"},
		{"-o", "ClearAllForwardings=yes"},
		{"-o", "PermitLocalCommand=no"},
	}
	if !slices.Contains(args, "-T") {
		return errors.New("missing -T flag")
	}
	for _, pair := range requiredPairs {
		found := false
		for i := 0; i+1 < len(args); i++ {
			if args[i] == pair[0] && args[i+1] == pair[1] {
				found = true
				break
			}
		}
		if !found {
			return errors.New("missing hardened SSH option " + pair[0] + " " + pair[1])
		}
	}
	ddIdx := slices.Index(args, "--")
	if ddIdx < 0 || ddIdx+2 >= len(args) {
		return errors.New("missing '-- <user>@<host> <bootstrap>' terminator")
	}
	if args[ddIdx+2] != SSHRemoteBootstrapCmd {
		return errors.New("remote command does not match constant SSHRemoteBootstrapCmd")
	}
	return nil
}

func TestSSHValidatorsAndPROTO04Rejections(t *testing.T) {
	t.Parallel()

	// Valid hostnames and IP literals.
	for _, h := range []string{"gpu-vm-01.example.com", "192.0.2.10", "2001:db8::1", "localhost"} {
		if err := ValidateSSHHost(h); err != nil {
			t.Errorf("ValidateSSHHost(%q) unexpected error: %v", h, err)
		}
	}
	// PROTO-04 negative witnesses: option injection & control characters in --ssh-host / --ssh-user.
	for _, badHost := range []string{"", "-oProxyCommand=id", "-v", "host name", "host\nid", "fe80::1%eth0", "a;id"} {
		if err := ValidateSSHHost(badHost); !errors.Is(err, ErrInvalidSSHConfig) {
			t.Errorf("ValidateSSHHost(%q) = %v, want ErrInvalidSSHConfig", badHost, err)
		}
	}
	for _, goodUser := range []string{"ubuntu", "root", "_svc", "user_1-test"} {
		if err := ValidateSSHUser(goodUser); err != nil {
			t.Errorf("ValidateSSHUser(%q) unexpected error: %v", goodUser, err)
		}
	}
	for _, badUser := range []string{"", "-oProxyCommand=id", "Root", "user name", "a;id", strings.Repeat("a", 33)} {
		if err := ValidateSSHUser(badUser); !errors.Is(err, ErrInvalidSSHConfig) {
			t.Errorf("ValidateSSHUser(%q) = %v, want ErrInvalidSSHConfig", badUser, err)
		}
	}
	for _, badPort := range []int{-1, 0, 65536, 100000} {
		if err := ValidateSSHPort(badPort); !errors.Is(err, ErrInvalidSSHConfig) {
			t.Errorf("ValidateSSHPort(%d) = %v, want ErrInvalidSSHConfig", badPort, err)
		}
	}
	if err := ValidateSSHPort(2222); err != nil {
		t.Errorf("ValidateSSHPort(2222) = %v", err)
	}

	// Key path validation: 0600 valid, directory/missing/relative/leading '-' rejected; 0644 rejected on POSIX.
	goodKey := makeTempSSHKey(t, 0o600)
	if err := ValidateSSHKeyPath(goodKey, runtime.GOOS); err != nil {
		t.Errorf("ValidateSSHKeyPath(0600) = %v", err)
	}
	for _, badKey := range []string{"", "-oProxyCommand=id", "relative/id_ed25519", filepath.Join(t.TempDir(), "missing"), t.TempDir()} {
		if err := ValidateSSHKeyPath(badKey, runtime.GOOS); !errors.Is(err, ErrInvalidSSHConfig) {
			t.Errorf("ValidateSSHKeyPath(%q) = %v, want ErrInvalidSSHConfig", badKey, err)
		}
	}
	if runtime.GOOS != "windows" {
		openKey := makeTempSSHKey(t, 0o644)
		if err := ValidateSSHKeyPath(openKey, "linux"); !errors.Is(err, ErrInvalidSSHConfig) {
			t.Errorf("PROTO-04: ValidateSSHKeyPath(0644 on linux) = %v, want ErrInvalidSSHConfig", err)
		}
		linkPath := filepath.Join(t.TempDir(), "key-link")
		if sErr := os.Symlink(goodKey, linkPath); sErr == nil {
			if err := ValidateSSHKeyPath(linkPath, "linux"); !errors.Is(err, ErrInvalidSSHConfig) {
				t.Errorf("PROTO-04: ValidateSSHKeyPath(symlink) = %v, want ErrInvalidSSHConfig", err)
			}
		}
	}

	// Known hosts validation.
	khFile := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(khFile, []byte("gpu.example.com ssh-ed25519 AAAA\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ValidateSSHKnownHostsPath(khFile); err != nil {
		t.Errorf("ValidateSSHKnownHostsPath(valid) = %v", err)
	}
	for _, badKH := range []string{"", "-oX", "relative/known_hosts", filepath.Join(t.TempDir(), "absent"), t.TempDir()} {
		if err := ValidateSSHKnownHostsPath(badKH); !errors.Is(err, ErrInvalidSSHConfig) {
			t.Errorf("ValidateSSHKnownHostsPath(%q) = %v, want ErrInvalidSSHConfig", badKH, err)
		}
	}

	// Remote work dir validation (PROTO-04).
	for _, goodDir := range []string{"/var/tmp/fibcolab", "/mnt/nvme0/fibcolab", "/scratch/fib"} {
		if err := ValidateRemoteWorkDir(goodDir); err != nil {
			t.Errorf("ValidateRemoteWorkDir(%q) = %v", goodDir, err)
		}
	}
	for _, badDir := range []string{
		"", "-work", "var/tmp/fibcolab", "/", "/tmp", "/home", "/home/alice/work",
		"/mnt/g", "/mnt/g/spill", "/content/drive", "/content/drive/MyDrive",
		"/var/tmp/../etc", "/var/tmp/fib colab", "/var/tmp/fib;id",
	} {
		if err := ValidateRemoteWorkDir(badDir); !errors.Is(err, ErrInvalidSSHConfig) {
			t.Errorf("PROTO-04: ValidateRemoteWorkDir(%q) = %v, want ErrInvalidSSHConfig", badDir, err)
		}
	}

	// Unsafe remote FS check.
	for _, badFS := range []string{"vfat", "msdos", "FAT32", "fuse.drivefs"} {
		if !IsUnsafeRemoteFSType(badFS) {
			t.Errorf("IsUnsafeRemoteFSType(%q) = false, want true", badFS)
		}
	}
	if IsUnsafeRemoteFSType("ext4") || IsUnsafeRemoteFSType("xfs") {
		t.Error("ext4/xfs must not be marked unsafe")
	}

	// PROTO-04 negative witness on hardened argv assertion helper itself.
	if err := assertHardenedSSHArgs([]string{"-T", "--", "u@h", SSHRemoteBootstrapCmd}); err == nil {
		t.Error("expected assertHardenedSSHArgs to reject argv missing -F none and StrictHostKeyChecking=yes")
	}
}

func TestSSHClientWithFakeSSHBinaryZeroUSD(t *testing.T) {
	fakeSSH := buildFakeSSHBinary(t)
	keyPath := makeTempSSHKey(t, 0o600)
	khPath := filepath.Join(t.TempDir(), "known_hosts")
	if err := os.WriteFile(khPath, []byte("gpu.example.com ssh-ed25519 AAAA\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	remoteRoot := t.TempDir()
	argvLog := filepath.Join(t.TempDir(), "argv.jsonl")
	t.Setenv("FAKE_SSH_ROOT", remoteRoot)
	t.Setenv("FAKE_SSH_ARGV_LOG", argvLog)

	leasePath := filepath.Join(t.TempDir(), "leases.json")
	store, err := NewLeaseStore(leasePath)
	if err != nil {
		t.Fatal(err)
	}

	client, err := NewSSHClient(SSHClientConfig{
		SSHBin:        fakeSSH,
		Host:          "gpu-vm.example.com",
		Port:          2222,
		User:          "ubuntu",
		KeyPath:       keyPath,
		KnownHosts:    khPath,
		RemoteWorkDir: DefaultRemoteWorkDir,
		LeaseStore:    store,
	})
	if err != nil {
		t.Fatalf("NewSSHClient: %v", err)
	}

	if client.BinaryPath() != fakeSSH || client.Host() != "gpu-vm.example.com" ||
		client.User() != "ubuntu" || client.Port() != 2222 || client.RemoteWorkDir() != DefaultRemoteWorkDir {
		t.Fatalf("SSHClient accessors mismatch")
	}

	// Verify hardened argv directly (including optional UserKnownHostsFile).
	builtArgs := client.BuildSSHArgs(SSHRemoteBootstrapCmd)
	if aErr := assertHardenedSSHArgs(builtArgs); aErr != nil {
		t.Fatalf("BuildSSHArgs failed hardened check: %v (%v)", aErr, builtArgs)
	}
	if !slices.Contains(builtArgs, "UserKnownHostsFile="+khPath) {
		t.Errorf("BuildSSHArgs missing UserKnownHostsFile: %v", builtArgs)
	}

	// Version, WhoAmI, Usage, SessionURL, ExportLog.
	if ver, vErr := client.Version(t.Context()); vErr != nil || !strings.Contains(ver, "OpenSSH") {
		t.Errorf("Version = (%q, %v)", ver, vErr)
	}
	if who, wErr := client.WhoAmI(t.Context()); wErr != nil || who.AuthProvider != "ssh" || who.Email != "ubuntu@gpu-vm.example.com" {
		t.Errorf("WhoAmI = (%+v, %v)", who, wErr)
	}
	if usage, uErr := client.Usage(t.Context()); uErr != nil || usage.BalanceCU != 0 {
		t.Errorf("Usage = (%+v, %v)", usage, uErr)
	}
	if u, uErr := client.SessionURL(t.Context(), "fibcolab-1"); uErr != nil || u != "ssh://ubuntu@gpu-vm.example.com:2222" {
		t.Errorf("SessionURL = (%q, %v)", u, uErr)
	}
	logFile := filepath.Join(t.TempDir(), "ssh-log.json")
	if lErr := client.ExportLog(t.Context(), "fibcolab-1", logFile); lErr != nil {
		t.Errorf("ExportLog: %v", lErr)
	}

	// NewSession validates reachability + safe work_dir and writes provider="ssh" lease.
	sess, err := client.NewSession(t.Context(), NewSessionOptions{SessionName: "fibcolab-test-1", GPUTier: "H100"})
	if err != nil || sess.Endpoint != "ssh://ubuntu@gpu-vm.example.com:2222" || sess.Variant != "SSH" {
		t.Fatalf("NewSession = (%+v, %v)", sess, err)
	}
	list, err := client.Sessions(t.Context())
	if err != nil || len(list) != 1 || list[0].Name != "fibcolab-test-1" {
		t.Fatalf("Sessions = (%+v, %v)", list, err)
	}
	if st, sErr := client.Status(t.Context(), "fibcolab-test-1"); sErr != nil || st.Status != "READY" {
		t.Errorf("Status = (%+v, %v)", st, sErr)
	}

	// Upload + Download binary payload with NUL bytes, plus Download > maxBytes rejection.
	payload := []byte{0x00, 0x01, 'F', 'I', 'B', 'C', 0xff, 0x0a, 0x0d, 0x7f, 'z'}
	localSrc := filepath.Join(t.TempDir(), "bin.fibc")
	if wErr := os.WriteFile(localSrc, payload, 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	remoteFile := DefaultRemoteWorkDir + "/fibcolab-test-1/bin.fibc"
	if uErr := client.Upload(t.Context(), "fibcolab-test-1", localSrc, remoteFile); uErr != nil {
		t.Fatalf("Upload: %v", uErr)
	}
	localDst := filepath.Join(t.TempDir(), "out", "bin.fibc")
	if dErr := client.Download(t.Context(), "fibcolab-test-1", remoteFile, localDst, 1024); dErr != nil {
		t.Fatalf("Download: %v", dErr)
	}
	gotBytes, err := os.ReadFile(localDst)
	if err != nil || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("Download payload mismatch: got %x want %x (err=%v)", gotBytes, payload, err)
	}
	if dErr := client.Download(t.Context(), "fibcolab-test-1", remoteFile, filepath.Join(t.TempDir(), "too-big.bin"), 4); !errors.Is(dErr, ErrDownloadLimitExceeded) {
		t.Errorf("Download > maxBytes = %v, want ErrDownloadLimitExceeded", dErr)
	}

	// RunSSH routes argv safely via remote_agent.py op=exec (never touches remote shell).
	sshRes, err := client.RunSSH(t.Context(), "fibcolab-test-1", []string{"/usr/bin/echo", "$(id);hello"})
	if err != nil || sshRes.ExitCode != 0 || sshRes.Stdout != "exec:/usr/bin/echo|$(id);hello" {
		t.Fatalf("RunSSH = (%+v, %v)", sshRes, err)
	}

	// Seed simulated /dev/shm/fibcolab-test-1 + stop session -> both purged & lease removed.
	shmFile := filepath.Join(remoteRoot, "dev", "shm", "fibcolab-test-1", "ed25519.seed")
	if mkErr := os.MkdirAll(filepath.Dir(shmFile), 0o700); mkErr != nil {
		t.Fatal(mkErr)
	}
	if wErr := os.WriteFile(shmFile, []byte("secret"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	if sErr := client.StopSession(t.Context(), "fibcolab-test-1"); sErr != nil {
		t.Fatalf("StopSession: %v", sErr)
	}
	if _, stErr := os.Stat(filepath.Dir(shmFile)); !errors.Is(stErr, os.ErrNotExist) {
		t.Errorf("expected /dev/shm/fibcolab-test-1 purged, stat err=%v", stErr)
	}
	if listAfter, _ := client.Sessions(t.Context()); len(listAfter) != 0 {
		t.Errorf("expected 0 SSH leases after StopSession, got %+v", listAfter)
	}

	// Inspect EVERY recorded argv invocation from fake-ssh log.
	logBytes, err := os.ReadFile(argvLog)
	if err != nil {
		t.Fatalf("read argv log: %v", err)
	}
	checked := 0
	for line := range strings.SplitSeq(strings.TrimSpace(string(logBytes)), "\n") {
		var recorded []string
		if uErr := json.Unmarshal([]byte(line), &recorded); uErr != nil {
			t.Fatalf("unmarshal argv log line: %v", uErr)
		}
		if len(recorded) == 1 && recorded[0] == "-V" {
			continue
		}
		if aErr := assertHardenedSSHArgs(recorded); aErr != nil {
			t.Errorf("recorded fake-ssh argv failed hardened check: %v (%v)", aErr, recorded)
		}
		checked++
	}
	if checked < 5 {
		t.Errorf("expected >= 5 recorded SSH invocations, got %d", checked)
	}

	// PROTO-04: NewSession rejects unsafe remote work_fs_type (vfat).
	t.Setenv("FAKE_SSH_WORK_FS", "vfat")
	if _, vErr := client.NewSession(t.Context(), NewSessionOptions{SessionName: "fibcolab-bad-fs"}); !errors.Is(vErr, ErrInvalidSSHConfig) {
		t.Errorf("PROTO-04: NewSession on vfat = %v, want ErrInvalidSSHConfig", vErr)
	}
	t.Setenv("FAKE_SSH_WORK_FS", "")

	// OpenSSH error classification (host key verification failed -> ErrSSHUnavailable).
	t.Setenv("FAKE_SSH_FAIL_RC", "255")
	t.Setenv("FAKE_SSH_FAIL_MSG", "Host key verification failed.")
	if _, hErr := client.RunExec(t.Context(), "s", AgentSpec{Op: "probe"}); !errors.Is(hErr, ErrSSHUnavailable) {
		t.Errorf("Host key verification failed err = %v, want ErrSSHUnavailable", hErr)
	}
}

func TestLeaseStoreBackwardCompatV1AndSSHV2(t *testing.T) {
	t.Parallel()

	leasePath := filepath.Join(t.TempDir(), "leases.json")
	v1Raw := `[{"session_name":"fc-legacy","endpoint":"m-s-legacy1","gpu_tier":"L4","created_at":"2026-12-23T12:00:00Z"}]` + "\n"
	if err := os.WriteFile(leasePath, []byte(v1Raw), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := NewLeaseStore(leasePath)
	if err != nil {
		t.Fatal(err)
	}
	recs, err := store.Load()
	if err != nil || len(recs) != 1 || recs[0].SessionName != "fc-legacy" || recs[0].Provider != "" {
		t.Fatalf("Load v1 leases = (%+v, %v)", recs, err)
	}
	if uErr := store.Upsert(LeaseRecord{
		SessionName:   "fibcolab-ssh-1",
		Endpoint:      "ssh://ubuntu@192.0.2.1:22",
		GPUTier:       "H100",
		Provider:      "ssh",
		SSHHost:       "192.0.2.1",
		RemoteWorkDir: DefaultRemoteWorkDir,
		CreatedAt:     time.Now().UTC(),
	}); uErr != nil {
		t.Fatalf("Upsert SSH lease: %v", uErr)
	}
	recs2, err := store.Load()
	if err != nil || len(recs2) != 2 || recs2[1].Provider != "ssh" || recs2[1].SSHHost != "192.0.2.1" || recs2[1].RemoteWorkDir != DefaultRemoteWorkDir {
		t.Fatalf("Load v1+v2 leases = (%+v, %v)", recs2, err)
	}
}

func TestResolveSSHBinEnvOverride(t *testing.T) {
	fakeSSH := buildFakeSSHBinary(t)
	t.Setenv("FIBCOLAB_SSH_BIN", fakeSSH)
	got, err := ResolveSSHBin(runtime.GOOS)
	if err != nil || got != fakeSSH {
		t.Fatalf("ResolveSSHBin(env) = (%q, %v), want %q", got, err, fakeSSH)
	}

	t.Setenv("FIBCOLAB_SSH_BIN", filepath.Join(t.TempDir(), "missing-ssh"))
	if _, mErr := ResolveSSHBin(runtime.GOOS); !errors.Is(mErr, ErrSSHUnavailable) {
		t.Errorf("ResolveSSHBin(missing env) = %v, want ErrSSHUnavailable", mErr)
	}
}

func TestRemoteAgentPythonWorkDirProbeStreamAndPurgePROTO04(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("real python3 POSIX remote_agent.py execution runs on Linux/WSL2")
	}
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found on PATH")
	}

	runViaBootstrap := func(t *testing.T, spec AgentSpec, extraStdin []byte) (stdout string, stderr string, rc int) {
		t.Helper()
		specJSON, mErr := json.Marshal(spec)
		if mErr != nil {
			t.Fatal(mErr)
		}
		var stdinBuf bytes.Buffer
		stdinBuf.Write(EncodeLengthPrefixedFrame(RemoteAgentSource()))
		stdinBuf.Write(EncodeLengthPrefixedFrame(specJSON))
		if len(extraStdin) > 0 {
			stdinBuf.Write(extraStdin)
		}
		// Execute the exact Python bootstrap expression directly via python3 -I -c (no shell).
		const pyExpr = `import sys;n=int(sys.stdin.buffer.readline());exec(compile(sys.stdin.buffer.read(n),"remote_agent.py","exec"),{"__name__":"__main__"})`
		cmd := exec.CommandContext(t.Context(), pyBin, "-I", "-c", pyExpr)
		cmd.Stdin = &stdinBuf
		var outBuf, errBuf bytes.Buffer
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf
		runErr := cmd.Run()
		code := 0
		if runErr != nil {
			var ee *exec.ExitError
			if errors.As(runErr, &ee) {
				code = ee.ExitCode()
			} else {
				t.Fatalf("run python3 bootstrap: %v", runErr)
			}
		}
		return outBuf.String(), errBuf.String(), code
	}

	workDir := filepath.Join(t.TempDir(), "work")
	if mkErr := os.MkdirAll(workDir, 0o700); mkErr != nil {
		t.Fatal(mkErr)
	}

	// 1. op_probe(work_dir) via stdin bootstrap returns arch, work_dir, work_fs_type, work_free_bytes, punch_hole_ok.
	out, stderr, rc := runViaBootstrap(t, AgentSpec{Op: "probe", WorkDir: workDir}, nil)
	if rc != 0 {
		t.Fatalf("probe bootstrap rc=%d stderr=%s", rc, stderr)
	}
	resp, err := ParseAgentResponse(out)
	if err != nil || resp.RC != 0 {
		t.Fatalf("ParseAgentResponse(probe) = (%+v, %v)", resp, err)
	}
	var probeData struct {
		Arch          string `json:"arch"`
		WorkDir       string `json:"work_dir"`
		WorkFSType    string `json:"work_fs_type"`
		WorkFreeBytes uint64 `json:"work_free_bytes"`
		TmpFSType     string `json:"tmp_fs_type"`
		TmpFreeBytes  uint64 `json:"tmp_free_bytes"`
	}
	if uErr := json.Unmarshal(resp.DataJSON, &probeData); uErr != nil {
		t.Fatalf("unmarshal probe data: %v", uErr)
	}
	if probeData.Arch == "" || probeData.WorkDir != workDir || probeData.WorkFSType == "" || probeData.WorkFreeBytes == 0 || probeData.TmpFSType == "" {
		t.Errorf("unexpected probe data: %+v", probeData)
	}

	// 2. Also verify legacy FIBCOLAB_SPEC_B64 env mode stays 100% backward-compatible.
	agentFile := filepath.Join(t.TempDir(), "remote_agent.py")
	if wErr := os.WriteFile(agentFile, RemoteAgentSource(), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	b64Spec, err := EncodeAgentSpec(AgentSpec{Op: "probe", WorkDir: workDir})
	if err != nil {
		t.Fatal(err)
	}
	envCmd := exec.CommandContext(t.Context(), pyBin, "-I", agentFile)
	envCmd.Env = append(os.Environ(), "FIBCOLAB_SPEC_B64="+b64Spec)
	envOut, err := envCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("legacy env mode failed: %v\n%s", err, string(envOut))
	}
	if envResp, pErr := ParseAgentResponse(string(envOut)); pErr != nil || envResp.RC != 0 {
		t.Fatalf("legacy env ParseAgentResponse = (%+v, %v)", envResp, pErr)
	}

	// 3. upload_stream + download_stream (nominal + max_bytes overflow -> rc=4).
	remoteTarget := filepath.Join(workDir, "fibcolab-stream-1", "payload.bin")
	sample := []byte{0x00, 0xde, 0xad, 0xbe, 0xef, '\n', 0x42}
	upOut, upErr, upRC := runViaBootstrap(t, AgentSpec{Op: "upload_stream", Path: remoteTarget, Mode: 0o600}, EncodeLengthPrefixedFrame(sample))
	if upRC != 0 {
		t.Fatalf("upload_stream rc=%d stderr=%s", upRC, upErr)
	}
	if upResp, pErr := ParseAgentResponse(upOut); pErr != nil || upResp.RC != 0 {
		t.Fatalf("upload_stream resp = (%+v, %v)", upResp, pErr)
	}
	dlOut, dlErr, dlRC := runViaBootstrap(t, AgentSpec{Op: "download_stream", Path: remoteTarget, MaxBytes: 64}, nil)
	if dlRC != 0 {
		t.Fatalf("download_stream rc=%d stderr=%s", dlRC, dlErr)
	}
	stagePath, rErr := receiveBoundedDownload(strings.NewReader(dlOut), t.TempDir(), 64)
	if rErr != nil {
		t.Fatalf("receiveBoundedDownload: %v", rErr)
	}
	defer func() { _ = os.Remove(stagePath) }()
	dlBytes, err := os.ReadFile(stagePath)
	if err != nil || !bytes.Equal(dlBytes, sample) {
		t.Fatalf("download_stream bytes = %x, want %x (err=%v)", dlBytes, sample, err)
	}
	bigOut, _, _ := runViaBootstrap(t, AgentSpec{Op: "download_stream", Path: remoteTarget, MaxBytes: 3}, nil)
	if bigResp, pErr := ParseAgentResponse(bigOut); pErr != nil || bigResp.RC != 4 {
		t.Errorf("download_stream max_bytes exceeded = (%+v, %v), want rc=4", bigResp, pErr)
	}

	// 4. op_purge nominal deletes <work_dir>/fibcolab-<id> with residual_bytes == 0.
	runDir := filepath.Join(workDir, "fibcolab-stream-1")
	purgeOut, _, _ := runViaBootstrap(t, AgentSpec{Op: "purge", WorkDir: workDir, Dirs: []string{runDir}}, nil)
	if pResp, pErr := ParseAgentResponse(purgeOut); pErr != nil || pResp.RC != 0 || pResp.Residual != 0 {
		t.Fatalf("nominal op_purge = (%+v, %v)", pResp, pErr)
	}
	if _, stErr := os.Stat(runDir); !errors.Is(stErr, os.ErrNotExist) {
		t.Errorf("expected %s deleted, stat err=%v", runDir, stErr)
	}

	// 5. PROTO-04 negative witnesses on op_purge: /, /home, ../escape, non-fibcolab child, and symlink outside work_dir.
	outsideDir := filepath.Join(t.TempDir(), "outside")
	if mkErr := os.MkdirAll(outsideDir, 0o700); mkErr != nil {
		t.Fatal(mkErr)
	}
	sentinelFile := filepath.Join(outsideDir, "keep.txt")
	if wErr := os.WriteFile(sentinelFile, []byte("precious"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	symlinkTarget := filepath.Join(workDir, "fibcolab-evil-link")
	if sErr := os.Symlink(outsideDir, symlinkTarget); sErr != nil {
		t.Fatalf("create symlink: %v", sErr)
	}
	nonFibDir := filepath.Join(workDir, "other-dir")
	if mkErr := os.MkdirAll(nonFibDir, 0o700); mkErr != nil {
		t.Fatal(mkErr)
	}

	for _, forbidden := range []string{
		"/",
		"/home",
		workDir + "/../outside",
		nonFibDir,
		symlinkTarget,
		symlinkTarget + "/",
	} {
		negOut, _, _ := runViaBootstrap(t, AgentSpec{Op: "purge", WorkDir: workDir, Dirs: []string{forbidden}}, nil)
		negResp, pErr := ParseAgentResponse(negOut)
		if pErr != nil || negResp.RC != 2 {
			t.Errorf("PROTO-04: op_purge(%q) = (%+v, %v), want rc=2 rejection", forbidden, negResp, pErr)
		}
	}
	if _, stErr := os.Stat(sentinelFile); stErr != nil {
		t.Errorf("PROTO-04: symlink target outside work_dir was modified: %v", stErr)
	}
	if _, stErr := os.Stat(nonFibDir); stErr != nil {
		t.Errorf("PROTO-04: non-fibcolab dir was deleted: %v", stErr)
	}

	// Verify unused import guard: keep base64 referenced via write_secret rejection test.
	badSecOut, _, _ := runViaBootstrap(t, AgentSpec{
		Op:      "write_secret",
		Path:    "/tmp/not-shm/seed",
		DataB64: base64.StdEncoding.EncodeToString([]byte("x")),
	}, nil)
	if secResp, pErr := ParseAgentResponse(badSecOut); pErr != nil || secResp.RC != 2 {
		t.Errorf("write_secret outside /dev/shm = (%+v, %v), want rc=2", secResp, pErr)
	}
}

func TestFakeClientSSHPurgeAndProbeFields(t *testing.T) {
	t.Parallel()

	fc := NewFakeClient()
	fc.LocalRootDir = t.TempDir()
	fc.RemoteArch = "aarch64"
	fc.WorkFSType = "xfs"
	fc.WorkFreeBytes = uint64(1) << 40

	resp, err := fc.RunExec(t.Context(), "s", AgentSpec{Op: "probe", WorkDir: DefaultRemoteWorkDir})
	if err != nil || resp.RC != 0 {
		t.Fatalf("FakeClient probe: %+v %v", resp, err)
	}
	var m map[string]any
	if uErr := json.Unmarshal(resp.DataJSON, &m); uErr != nil {
		t.Fatal(uErr)
	}
	if m["arch"] != "aarch64" || m["work_dir"] != DefaultRemoteWorkDir || m["work_fs_type"] != "xfs" {
		t.Errorf("FakeClient probe fields mismatch: %+v", m)
	}
	badPurge, err := fc.RunExec(t.Context(), "s", AgentSpec{Op: "purge", Dirs: []string{"/"}})
	if err != nil || badPurge.RC != 2 {
		t.Errorf("FakeClient purge('/') = (%+v, %v), want rc=2", badPurge, err)
	}

	// Verify SSH error patterns classify to ErrSSHUnavailable.
	for _, msg := range []string{
		"Host key verification failed.",
		"Connection refused",
		"Could not resolve hostname bad.example",
		"Bad permissions on key",
	} {
		if cErr := ClassifyCLIError(255, "", msg); !errors.Is(cErr, ErrSSHUnavailable) {
			t.Errorf("ClassifyCLIError(%q) = %v, want ErrSSHUnavailable", msg, cErr)
		}
	}
}

func TestSSHClientEdgeCasesAndCoverage(t *testing.T) {
	fakeSSH := buildFakeSSHBinary(t)
	keyPath := makeTempSSHKey(t, 0o600)

	// NewSSHClient defaults (Port=0 -> 22, RemoteWorkDir="" -> DefaultRemoteWorkDir, SSHBin="" via FIBCOLAB_SSH_BIN).
	t.Setenv("FIBCOLAB_SSH_BIN", fakeSSH)
	defClient, err := NewSSHClient(SSHClientConfig{
		Host:    "192.0.2.5",
		User:    "ubuntu",
		KeyPath: keyPath,
	})
	if err != nil || defClient.Port() != DefaultSSHPort || defClient.RemoteWorkDir() != DefaultRemoteWorkDir || defClient.BinaryPath() != fakeSSH {
		t.Fatalf("NewSSHClient defaults = (%+v, %v)", defClient, err)
	}
	if list, lErr := defClient.Sessions(t.Context()); lErr != nil || list != nil {
		t.Errorf("Sessions(nil store) = (%v, %v)", list, lErr)
	}

	// NewSSHClient validation error matrix.
	badConfigs := []SSHClientConfig{
		{SSHBin: fakeSSH, Host: "-bad", User: "ubuntu", KeyPath: keyPath},
		{SSHBin: fakeSSH, Host: "192.0.2.5", User: "BadUser", KeyPath: keyPath},
		{SSHBin: fakeSSH, Host: "192.0.2.5", User: "ubuntu", Port: 70000, KeyPath: keyPath},
		{SSHBin: fakeSSH, Host: "192.0.2.5", User: "ubuntu", KeyPath: filepath.Join(t.TempDir(), "missing")},
		{SSHBin: fakeSSH, Host: "192.0.2.5", User: "ubuntu", KeyPath: keyPath, KnownHosts: filepath.Join(t.TempDir(), "missing_kh")},
		{SSHBin: fakeSSH, Host: "192.0.2.5", User: "ubuntu", KeyPath: keyPath, RemoteWorkDir: "/tmp"},
		{SSHBin: filepath.Join(t.TempDir(), "no-ssh"), Host: "192.0.2.5", User: "ubuntu", KeyPath: keyPath},
		{SSHBin: "-badbin", Host: "192.0.2.5", User: "ubuntu", KeyPath: keyPath},
	}
	for i, bc := range badConfigs {
		if _, cErr := NewSSHClient(bc); cErr == nil {
			t.Errorf("badConfigs[%d] unexpectedly succeeded", i)
		}
	}

	// Non-executable bin check on POSIX.
	if runtime.GOOS != "windows" {
		nonExec := filepath.Join(t.TempDir(), "nonexec-ssh")
		_ = os.WriteFile(nonExec, []byte("x"), 0o600)
		if vErr := validateSSHBinPath(nonExec, "linux"); !errors.Is(vErr, ErrSSHUnavailable) {
			t.Errorf("non-exec ssh bin err = %v, want ErrSSHUnavailable", vErr)
		}
	}

	// ResolveSSHBin default lookup (with empty env).
	t.Setenv("FIBCOLAB_SSH_BIN", "")
	_, _ = ResolveSSHBin("")
	if isAbsoluteLocalPath("/var/tmp/x", "linux") != true {
		t.Error("expected POSIX absolute path true on linux")
	}
	if !hasControlChar("a\x00b") || hasControlChar("clean") {
		t.Error("hasControlChar mismatch")
	}

	// Sessions ignores non-ssh leases in shared LeaseStore.
	store, err := NewLeaseStore(filepath.Join(t.TempDir(), "shared-leases.json"))
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Upsert(LeaseRecord{SessionName: "fc-colab", Endpoint: "m-s-1", Provider: "colab", CreatedAt: time.Now().UTC()})
	_ = store.Upsert(LeaseRecord{SessionName: "fibcolab-ssh", Endpoint: "ssh://u@h:22", Provider: "ssh", CreatedAt: time.Now().UTC()})
	t.Setenv("FAKE_SSH_ROOT", t.TempDir())
	cWithStore, err := NewSSHClient(SSHClientConfig{
		SSHBin:     fakeSSH,
		Host:       "192.0.2.5",
		User:       "ubuntu",
		KeyPath:    keyPath,
		LeaseStore: store,
	})
	if err != nil {
		t.Fatal(err)
	}
	sshSess, err := cWithStore.Sessions(t.Context())
	if err != nil || len(sshSess) != 1 || sshSess[0].Name != "fibcolab-ssh" {
		t.Fatalf("Sessions filtered = (%+v, %v)", sshSess, err)
	}

	// Upload error branches: missing file, directory as file, and remote ssh failure.
	if uErr := cWithStore.Upload(t.Context(), "s", filepath.Join(t.TempDir(), "nope"), "/var/tmp/fibcolab/x"); uErr == nil {
		t.Error("expected Upload missing file error")
	}
	if uErr := cWithStore.Upload(t.Context(), "s", t.TempDir(), "/var/tmp/fibcolab/x"); uErr == nil {
		t.Error("expected Upload directory error")
	}
	missingDownload := filepath.Join(t.TempDir(), "missing-dl.bin")
	if dErr := cWithStore.Download(t.Context(), "s", "/var/tmp/fibcolab/does-not-exist", missingDownload, 64); !errors.Is(dErr, ErrTransport) {
		t.Errorf("Download missing remote file = %v, want ErrTransport", dErr)
	}

	// StopSession on non-fibcolab name still removes lease without remote purge call.
	if sErr := cWithStore.StopSession(t.Context(), "fc-colab"); sErr != nil {
		t.Errorf("StopSession(non-runid) = %v", sErr)
	}

	// receiveBoundedDownload edge cases (banner prefix, rc=1, rc=4, bad length, size > maxBytes, truncated stream, missing sentinel).
	stageDir := t.TempDir()
	bannered := "welcome banner\n" + AgentSentinelBegin + "\n{\"rc\":0,\"data\":{\"size\":3}}\n" + AgentSentinelEnd + "\n3\nabc"
	p, err := receiveBoundedDownload(strings.NewReader(bannered), stageDir, 10)
	if err != nil {
		t.Fatalf("bannered receiveBoundedDownload: %v", err)
	}
	_ = os.Remove(p)

	dlErrCases := []struct {
		raw      string
		maxBytes int64
		wantErr  error
	}{
		{"no sentinels at all\n", 10, ErrTransport},
		{AgentSentinelBegin + "\n{\"rc\":4,\"error\":\"too big\"}\n" + AgentSentinelEnd + "\n", 10, ErrDownloadLimitExceeded},
		{AgentSentinelBegin + "\n{\"rc\":1,\"error\":\"boom\"}\n" + AgentSentinelEnd + "\n", 10, ErrTransport},
		{AgentSentinelBegin + "\n{\"rc\":0}\n" + AgentSentinelEnd + "\n", 10, ErrTransport},
		{AgentSentinelBegin + "\n{\"rc\":0}\n" + AgentSentinelEnd + "\nnot-a-num\n", 10, ErrTransport},
		{AgentSentinelBegin + "\n{\"rc\":0}\n" + AgentSentinelEnd + "\n100\nabc", 10, ErrDownloadLimitExceeded},
		{AgentSentinelBegin + "\n{\"rc\":0}\n" + AgentSentinelEnd + "\n10\nabc", 64, ErrTransport},
	}
	for i, tc := range dlErrCases {
		stPath, rErr := receiveBoundedDownload(strings.NewReader(tc.raw), stageDir, tc.maxBytes)
		if stPath != "" {
			_ = os.Remove(stPath)
		}
		if !errors.Is(rErr, tc.wantErr) {
			t.Errorf("dlErrCases[%d] = %v, want %v", i, rErr, tc.wantErr)
		}
	}

	// Failure paths when fake ssh exits non-zero (Version, Status, RunSSH, StopSession).
	t.Setenv("FAKE_SSH_FAIL_RC", "255")
	t.Setenv("FAKE_SSH_FAIL_MSG", "Connection refused")
	if _, stErr := cWithStore.Status(t.Context(), "s"); !errors.Is(stErr, ErrSSHUnavailable) {
		t.Errorf("Status(fail) = %v, want ErrSSHUnavailable", stErr)
	}
	if _, rsErr := cWithStore.RunSSH(t.Context(), "s", []string{"true"}); !errors.Is(rsErr, ErrSSHUnavailable) {
		t.Errorf("RunSSH(fail) = %v, want ErrSSHUnavailable", rsErr)
	}
	if spErr := cWithStore.StopSession(t.Context(), "fibcolab-fail-1"); !errors.Is(spErr, ErrSSHUnavailable) {
		t.Errorf("StopSession(fail) = %v, want ErrSSHUnavailable", spErr)
	}
	if dlErr := cWithStore.Download(t.Context(), "s", "/var/tmp/fibcolab/a", filepath.Join(t.TempDir(), "x"), 64); dlErr == nil {
		t.Error("Download(fail) expected error")
	}
	goodFile := filepath.Join(t.TempDir(), "ok.bin")
	_ = os.WriteFile(goodFile, []byte("ok"), 0o600)
	if upErr := cWithStore.Upload(t.Context(), "s", goodFile, "/var/tmp/fibcolab/ok.bin"); !errors.Is(upErr, ErrSSHUnavailable) {
		t.Errorf("Upload(fail) = %v, want ErrSSHUnavailable", upErr)
	}
}
