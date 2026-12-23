package colabcli

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParsersAndBannerStripping(t *testing.T) {
	t.Parallel()

	banneredVersion := "[colab] A new version 0.9.0 is available!\nVersion: 0.8.1\n"
	if got := ParseVersionOutput(banneredVersion); got != "0.8.1" {
		t.Errorf("ParseVersionOutput = %q, want 0.8.1", got)
	}
	if got := ParseVersionOutput("0.8.1\n"); got != "0.8.1" {
		t.Errorf("ParseVersionOutput bare = %q, want 0.8.1", got)
	}

	whoamiRaw := "[colab] update notice\nAuth provider: adc\nEmail: user@example.com\nExpires in: 59m\nScopes:\n  - openid\n  - https://www.googleapis.com/auth/colaboratory\n"
	who := ParseWhoAmIOutput(whoamiRaw)
	if who.AuthProvider != "adc" || who.Email != "user@example.com" || who.ExpiresIn != "59m" || len(who.Scopes) != 2 {
		t.Fatalf("ParseWhoAmIOutput unexpected: %+v", who)
	}

	usageRaw := "[colab] notice\nCurrent balance: 6285.56 compute units\nUsage rate: 3.09/hr\nActive assignments: 1\n"
	usage := ParseUsageOutput(usageRaw)
	if usage.BalanceCU != 6285.56 || usage.UsageRateCUHour != 3.09 || usage.ActiveAssignments != 1 {
		t.Fatalf("ParseUsageOutput unexpected: %+v", usage)
	}

	sessionsRaw := "[colab] update notice\n" +
		"[fc-123] m-s-abc123 | Hardware: L4 | Shape: STANDARD | Variant: GPU | Status: IDLE\n" +
		"[?] m-s-orphan9 | Hardware: A100 | Shape: HIGH_RAM | Variant: GPU\n"
	sessions := ParseSessionsOutput(sessionsRaw)
	if len(sessions) != 2 || sessions[0].Name != "fc-123" || sessions[0].Status != "IDLE" || sessions[1].Name != "?" || sessions[1].Endpoint != "m-s-orphan9" {
		t.Fatalf("ParseSessionsOutput unexpected: %+v", sessions)
	}

	urlRaw := "[colab] notice\nhttps://colab.research.google.com/notebooks/empty.ipynb?dbu=%2Ftun%2Fm%2Fm-s-abc123\n"
	u, err := ParseURLOutput(urlRaw)
	if err != nil || !strings.HasPrefix(u, "https://colab.research.google.com/") {
		t.Fatalf("ParseURLOutput = (%q, %v)", u, err)
	}
	if _, uErr := ParseURLOutput("[colab] nothing here"); uErr == nil {
		t.Error("expected missing URL error")
	}

	if ep := ParseEndpointFromOutput("created m-s-xyz789 successfully"); ep != "m-s-xyz789" {
		t.Errorf("ParseEndpointFromOutput = %q", ep)
	}

	framed := "[colab] notice\n" + AgentSentinelBegin + "\n{\"rc\":0,\"stdout\":\"ok\",\"data\":{\"x\":1}}\n" + AgentSentinelEnd + "\n[colab] tail\n"
	resp, err := ParseAgentResponse(framed)
	if err != nil || resp.RC != 0 || resp.Stdout != "ok" || string(resp.DataJSON) != `{"x":1}` {
		t.Fatalf("ParseAgentResponse = (%+v, %v)", resp, err)
	}
	if _, err := ParseAgentResponse("no sentinels"); err == nil {
		t.Error("expected missing sentinel error")
	}
	if _, err := ParseAgentResponse(AgentSentinelBegin + "\n{bad\n" + AgentSentinelEnd); err == nil {
		t.Error("expected malformed JSON error")
	}
}

func TestClassifyCLIErrorAndToWSLPath(t *testing.T) {
	t.Parallel()

	cases := []struct {
		msg  string
		want error
	}{
		{"HTTP 401 unauthorized", ErrAuthRequired},
		{"HTTP 429 too many ssh connections", ErrRateLimited},
		{"404 session not found", ErrSessionNotFound},
		{"HTTP 400 Backend rejected accelerator", ErrQuotaUnavailable},
		{"HTTP 503 capacity unavailable", ErrQuotaUnavailable},
		{"Permission denied (publickey)", ErrSSHUnavailable},
		{"unexpected crash", ErrTransport},
	}
	for _, tc := range cases {
		if err := ClassifyCLIError(1, "", tc.msg); !errors.Is(err, tc.want) {
			t.Errorf("ClassifyCLIError(%q) = %v, want %v", tc.msg, err, tc.want)
		}
	}

	wslCases := []struct {
		in   string
		want string
	}{
		{`C:\Github\Fib\Colab`, "/mnt/c/Github/Fib/Colab"},
		{"D:/work/file.json", "/mnt/d/work/file.json"},
		{"C:\\", "/mnt/c"},
		{"/tmp/already-posix", "/tmp/already-posix"},
	}
	for _, tc := range wslCases {
		got, err := ToWSLPath(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ToWSLPath(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}
	if _, err := ToWSLPath(""); err == nil {
		t.Error("expected empty path error")
	}
}

func TestLeaseStoreAndOrphanDetection(t *testing.T) {
	t.Parallel()

	leaseFile := filepath.Join(t.TempDir(), "nested", "leases.json")
	store, err := NewLeaseStore(leaseFile)
	if err != nil || store.Path() != leaseFile {
		t.Fatalf("NewLeaseStore = (%v, %v)", store, err)
	}
	if recs, lErr := store.Load(); lErr != nil || len(recs) != 0 {
		t.Fatalf("initial Load = (%v, %v)", recs, lErr)
	}

	now := time.Now().UTC()
	if uErr := store.Upsert(LeaseRecord{SessionName: "fc-a", Endpoint: "m-s-aaa", GPUTier: "L4", CreatedAt: now}); uErr != nil {
		t.Fatalf("Upsert fc-a: %v", uErr)
	}
	if uErr := store.Upsert(LeaseRecord{SessionName: "fc-a", Endpoint: "m-s-aaa", GPUTier: "A100", CreatedAt: now}); uErr != nil {
		t.Fatalf("Upsert update fc-a: %v", uErr)
	}
	if uErr := store.Upsert(LeaseRecord{SessionName: "fc-b", Endpoint: "m-s-bbb", GPUTier: "L4", CreatedAt: now}); uErr != nil {
		t.Fatalf("Upsert fc-b: %v", uErr)
	}

	active := []SessionInfo{
		{Name: "?", Endpoint: "m-s-aaa", Hardware: "A100"},
		{Name: "fc-c", Endpoint: "m-s-ccc", Hardware: "L4"},
		{Name: "?", Endpoint: "m-s-external", Hardware: "T4"},
		{Name: "fc-b", Endpoint: "m-s-bbb", Hardware: "L4"},
	}
	orphans, err := store.FindOrphans(active, "fc-b", "m-s-bbb")
	if err != nil {
		t.Fatalf("FindOrphans: %v", err)
	}
	if len(orphans) != 2 || orphans[0].Endpoint != "m-s-aaa" || orphans[1].Endpoint != "m-s-ccc" {
		t.Fatalf("FindOrphans = %+v, want m-s-aaa and m-s-ccc (excluding external & active fc-b)", orphans)
	}

	if rErr := store.Remove("m-s-aaa"); rErr != nil {
		t.Fatalf("Remove: %v", rErr)
	}
	recs, err := store.Load()
	if err != nil || len(recs) != 1 || recs[0].SessionName != "fc-b" {
		t.Fatalf("after Remove Load = (%+v, %v)", recs, err)
	}
}

func TestWSLClientZeroShellAndRetries(t *testing.T) {
	t.Parallel()

	// Test Windows zero-shell ResolveColabBin via /usr/bin/printenv HOME + /usr/bin/test -x.
	var calls []string
	winRunner := func(_ context.Context, bin string, args []string) (string, string, int, error) {
		calls = append(calls, bin+" "+strings.Join(args, " "))
		if bin == "wsl.exe" && len(args) >= 3 && args[1] == "/usr/bin/printenv" {
			return "/home/alice\n", "", 0, nil
		}
		if bin == "wsl.exe" && len(args) >= 4 && args[1] == "/usr/bin/test" && args[3] == "/home/alice/.local/bin/colab" {
			return "", "", 0, nil
		}
		return "", "", 1, nil
	}
	resolved, err := ResolveColabBin(t.Context(), "windows", winRunner)
	if err != nil || resolved != "/home/alice/.local/bin/colab" {
		t.Fatalf("ResolveColabBin(windows) = (%q, %v)", resolved, err)
	}

	// Test full WSLClient lifecycle with scripted responses including 429 --force retry and 3-try stop backoff.
	stopAttempts := 0
	sshAttempts := 0
	dir := t.TempDir()
	localSrc := filepath.Join(dir, "upload.bin")
	if wErr := os.WriteFile(localSrc, []byte("hello"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}

	scripted := func(_ context.Context, _ string, args []string) (string, string, int, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, " version"):
			return "[colab] notice\nVersion: 0.8.1\n", "", 0, nil
		case strings.Contains(joined, " whoami"):
			return "Auth provider: adc\nEmail: a@b.c\n", "", 0, nil
		case strings.Contains(joined, " usage"):
			return "Current balance: 500.00 compute units\nUsage rate: 0.00/hr\nActive assignments: 0\n", "", 0, nil
		case strings.Contains(joined, " sessions"):
			return "[fc-1] m-s-1 | Hardware: L4 | Shape: STANDARD | Variant: GPU\n", "", 0, nil
		case strings.Contains(joined, " status "):
			return "[fc-1] m-s-1 | Hardware: L4 | Shape: STANDARD | Variant: GPU | Status: IDLE\n", "", 0, nil
		case strings.Contains(joined, " new "):
			return "[colab] Creating session 'fc-1'...\n", "", 0, nil
		case strings.Contains(joined, " url "):
			return "https://colab.research.google.com/notebooks/empty.ipynb\n", "", 0, nil
		case strings.Contains(joined, " log "):
			return "", "", 0, nil
		case strings.Contains(joined, " upload "):
			return "[colab] Uploaded\n", "", 0, nil
		case strings.Contains(joined, " download "):
			dst := args[len(args)-1]
			_ = os.WriteFile(dst, []byte("0123456789"), 0o600)
			return "[colab] Downloaded\n", "", 0, nil
		case strings.Contains(joined, " ssh "):
			sshAttempts++
			if sshAttempts == 1 {
				return "", "HTTP 429 Too many SSH connections", 1, nil
			}
			return "ssh-ok\n", "", 0, nil
		case strings.Contains(joined, " exec "):
			return "[colab] banner\n" + AgentSentinelBegin + "\n{\"rc\":0,\"stdout\":\"exec-ok\"}\n" + AgentSentinelEnd + "\n", "", 0, nil
		case strings.Contains(joined, " stop "):
			stopAttempts++
			if stopAttempts < 3 {
				return "", "transient network error", 1, nil
			}
			return "[colab] Session terminated.\n", "", 0, nil
		default:
			return "", "unknown command: " + joined, 1, nil
		}
	}

	client, err := NewWSLClient(t.Context(), WSLClientConfig{
		ColabBin:   "/home/alice/.local/bin/colab",
		AuthMode:   "adc",
		ConfigPath: "/tmp/fc-test.json",
		GOOS:       "linux",
		RunFn:      scripted,
		SleepFn:    func(context.Context, time.Duration) error { return nil },
	})
	if err != nil {
		t.Fatalf("NewWSLClient: %v", err)
	}
	if ver, cErr := client.Version(t.Context()); cErr != nil || ver != "0.8.1" {
		t.Errorf("Version = (%q, %v)", ver, cErr)
	}
	if who, cErr := client.WhoAmI(t.Context()); cErr != nil || who.Email != "a@b.c" {
		t.Errorf("WhoAmI = (%+v, %v)", who, cErr)
	}
	if usage, cErr := client.Usage(t.Context()); cErr != nil || usage.BalanceCU != 500.0 {
		t.Errorf("Usage = (%+v, %v)", usage, cErr)
	}
	if sess, cErr := client.Sessions(t.Context()); cErr != nil || len(sess) != 1 {
		t.Errorf("Sessions = (%+v, %v)", sess, cErr)
	}
	if info, cErr := client.NewSession(t.Context(), NewSessionOptions{SessionName: "fc-1", GPUTier: "L4", HighMem: true}); cErr != nil || info.Endpoint != "m-s-1" {
		t.Errorf("NewSession = (%+v, %v)", info, cErr)
	}
	if u, cErr := client.SessionURL(t.Context(), "fc-1"); cErr != nil || !strings.HasPrefix(u, "https://") {
		t.Errorf("SessionURL = (%q, %v)", u, cErr)
	}
	if cErr := client.ExportLog(t.Context(), "fc-1", filepath.Join(dir, "log.ipynb")); cErr != nil {
		t.Errorf("ExportLog: %v", cErr)
	}
	if cErr := client.Upload(t.Context(), "fc-1", localSrc, "/content/upload.bin"); cErr != nil {
		t.Errorf("Upload: %v", cErr)
	}
	// Download bounded: 10 bytes fits under 16 bytes, fails under 5 bytes.
	dlOK := filepath.Join(dir, "ok.bin")
	if cErr := client.Download(t.Context(), "fc-1", "/tmp/a", dlOK, 16); cErr != nil {
		t.Errorf("Download bounded ok failed: %v", cErr)
	}
	if cErr := client.Download(t.Context(), "fc-1", "/tmp/a", filepath.Join(dir, "too-big.bin"), 5); !errors.Is(cErr, ErrDownloadLimitExceeded) {
		t.Errorf("Download > maxBytes err = %v, want ErrDownloadLimitExceeded", cErr)
	}
	// RunSSH retries --force on 429 and succeeds.
	sshRes, err := client.RunSSH(t.Context(), "fc-1", []string{"/bin/echo", "hi"})
	if err != nil || sshRes.ExitCode != 0 || sshAttempts != 2 {
		t.Errorf("RunSSH 429 retry = (%+v, %v, attempts=%d)", sshRes, err, sshAttempts)
	}
	// RunExec sends embedded remote_agent.py.
	execRes, err := client.RunExec(t.Context(), "fc-1", AgentSpec{Op: "exec", Argv: []string{"echo", "ok"}})
	if err != nil || execRes.RC != 0 || execRes.Stdout != "exec-ok" {
		t.Errorf("RunExec = (%+v, %v)", execRes, err)
	}
	// StopSession succeeds on 3rd attempt.
	if err := client.StopSession(t.Context(), "fc-1"); err != nil || stopAttempts != 3 {
		t.Errorf("StopSession = (%v, attempts=%d)", err, stopAttempts)
	}

	if len(RemoteAgentSource()) == 0 {
		t.Error("RemoteAgentSource returned empty slice")
	}
	if err := validateColabBinPath("relative/colab"); err == nil {
		t.Error("expected relative colab path rejection")
	}
}

func TestFakeClientLocalMode(t *testing.T) {
	t.Parallel()

	fc := NewFakeClient()
	fc.LocalRootDir = t.TempDir()

	if fc.BinaryPath() == "" {
		t.Error("expected non-empty BinaryPath")
	}
	if v, cErr := fc.Version(t.Context()); cErr != nil || v != "0.8.1" {
		t.Errorf("Version = (%q, %v)", v, cErr)
	}
	if who, cErr := fc.WhoAmI(t.Context()); cErr != nil || who.Email == "" {
		t.Errorf("WhoAmI = (%+v, %v)", who, cErr)
	}
	if u, cErr := fc.Usage(t.Context()); cErr != nil || u.BalanceCU != 100.0 {
		t.Errorf("Usage = (%+v, %v)", u, cErr)
	}
	if _, cErr := fc.NewSession(t.Context(), NewSessionOptions{SessionName: "fc-x", GPUTier: "L4"}); cErr != nil {
		t.Fatal(cErr)
	}
	if _, cErr := fc.NewSession(t.Context(), NewSessionOptions{SessionName: "fc-cpu", GPUTier: "none"}); cErr != nil {
		t.Fatal(cErr)
	}
	if list, cErr := fc.Sessions(t.Context()); cErr != nil || len(list) != 2 {
		t.Errorf("Sessions = (%d, %v)", len(list), cErr)
	}
	if st, cErr := fc.Status(t.Context(), "fc-x"); cErr != nil || st.Name != "fc-x" {
		t.Errorf("Status(fc-x) = (%+v, %v)", st, cErr)
	}
	if _, cErr := fc.Status(t.Context(), "missing"); !errors.Is(cErr, ErrSessionNotFound) {
		t.Errorf("Status(missing) err = %v", cErr)
	}
	if urlStr, cErr := fc.SessionURL(t.Context(), "fc-x"); cErr != nil || !strings.HasPrefix(urlStr, "https://") {
		t.Errorf("SessionURL = (%q, %v)", urlStr, cErr)
	}

	tmpDir := t.TempDir()
	logPath := filepath.Join(tmpDir, "nb", "out.ipynb")
	if cErr := fc.ExportLog(t.Context(), "fc-x", logPath); cErr != nil {
		t.Errorf("ExportLog: %v", cErr)
	}
	srcFile := filepath.Join(tmpDir, "data.bin")
	if wErr := os.WriteFile(srcFile, []byte("payload-12345"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	if cErr := fc.Upload(t.Context(), "fc-x", srcFile, "/content/data.bin"); cErr != nil {
		t.Fatalf("Upload: %v", cErr)
	}
	dlFile := filepath.Join(tmpDir, "dl", "data.bin")
	if cErr := fc.Download(t.Context(), "fc-x", "/content/data.bin", dlFile, 64); cErr != nil {
		t.Fatalf("Download: %v", cErr)
	}
	if cErr := fc.Download(t.Context(), "fc-x", "/content/data.bin", filepath.Join(tmpDir, "small.bin"), 4); !errors.Is(cErr, ErrDownloadLimitExceeded) {
		t.Errorf("Download limit err = %v", cErr)
	}
	if res, cErr := fc.RunSSH(t.Context(), "fc-x", []string{"true"}); cErr != nil || res.ExitCode != 0 {
		t.Errorf("RunSSH default = (%+v, %v)", res, cErr)
	}

	// Error injection paths on FakeClient.
	fcMem := NewFakeClient()
	fcMem.WhoAmIErr = ErrAuthRequired
	fcMem.UsageErr = ErrTransport
	fcMem.SessionsErr = ErrTransport
	fcMem.NewErrQueue = []error{ErrQuotaUnavailable}
	fcMem.StopErrQueue = []error{ErrTransport}
	fcMem.ExportLogErr = ErrTransport
	fcMem.UploadErr = ErrTransport
	fcMem.DownloadErr = ErrTransport
	if _, cErr := fcMem.WhoAmI(t.Context()); !errors.Is(cErr, ErrAuthRequired) {
		t.Error("expected WhoAmIErr")
	}
	if _, cErr := fcMem.Usage(t.Context()); !errors.Is(cErr, ErrTransport) {
		t.Error("expected UsageErr")
	}
	if _, cErr := fcMem.Sessions(t.Context()); !errors.Is(cErr, ErrTransport) {
		t.Error("expected SessionsErr")
	}
	if _, cErr := fcMem.NewSession(t.Context(), NewSessionOptions{SessionName: "fc-e"}); !errors.Is(cErr, ErrQuotaUnavailable) {
		t.Error("expected NewErrQueue error")
	}
	if cErr := fcMem.StopSession(t.Context(), "fc-e"); !errors.Is(cErr, ErrTransport) {
		t.Error("expected StopErrQueue error")
	}
	if cErr := fcMem.ExportLog(t.Context(), "fc-e", logPath); !errors.Is(cErr, ErrTransport) {
		t.Error("expected ExportLogErr")
	}
	if cErr := fcMem.Upload(t.Context(), "fc-e", srcFile, "/content/x"); !errors.Is(cErr, ErrTransport) {
		t.Error("expected UploadErr")
	}
	if cErr := fcMem.Download(t.Context(), "fc-e", "/content/x", dlFile, 10); !errors.Is(cErr, ErrTransport) {
		t.Error("expected DownloadErr")
	}
	fcMem.DownloadErr = nil
	if cErr := fcMem.Download(t.Context(), "fc-e", "/content/missing", dlFile, 10); !errors.Is(cErr, ErrTransport) {
		t.Error("expected missing remote file error")
	}
	fcMem.UploadedFiles["/content/big"] = []byte("0123456789")
	if cErr := fcMem.Download(t.Context(), "fc-e", "/content/big", dlFile, 4); !errors.Is(cErr, ErrDownloadLimitExceeded) {
		t.Error("expected in-mem Download limit error")
	}
	if cErr := fcMem.Download(t.Context(), "fc-e", "/content/big", dlFile, 32); cErr != nil {
		t.Errorf("in-mem Download ok failed: %v", cErr)
	}
	if resp, cErr := fcMem.RunExec(t.Context(), "fc-e", AgentSpec{Op: "noop"}); cErr != nil || resp.RC != 0 {
		t.Errorf("in-mem RunExec default = (%+v, %v)", resp, cErr)
	}

	resp, err := fc.RunExec(t.Context(), "fc-x", AgentSpec{
		Op:      "write_secret",
		Path:    "/dev/shm/fibcolab-1/ed25519.seed",
		DataB64: base64.StdEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")),
	})
	if err != nil || resp.RC != 0 {
		t.Fatalf("write_secret failed: %+v %v", resp, err)
	}
	badSecretResp, bErr := fc.RunExec(t.Context(), "fc-x", AgentSpec{Op: "write_secret", Path: "/dev/shm/fibcolab-1/x", DataB64: "!!!bad-b64"})
	if bErr != nil || badSecretResp.RC == 0 {
		t.Errorf("expected bad base64 rc != 0, got %+v %v", badSecretResp, bErr)
	}
	probeResp, pErr := fc.RunExec(t.Context(), "fc-x", AgentSpec{Op: "probe"})
	if pErr != nil || probeResp.RC != 0 || len(probeResp.DataJSON) == 0 {
		t.Fatalf("probe failed: %+v %v", probeResp, pErr)
	}
	purgeResp, puErr := fc.RunExec(t.Context(), "fc-x", AgentSpec{
		Op:        "purge",
		ShredDirs: []string{"/dev/shm/fibcolab-1"},
	})
	if puErr != nil || purgeResp.RC != 0 {
		t.Fatalf("purge failed: %+v %v", purgeResp, puErr)
	}
	if defResp, dErr := fc.RunExec(t.Context(), "fc-x", AgentSpec{Op: "unknown"}); dErr != nil || defResp.RC != 0 {
		t.Errorf("unknown op default = (%+v, %v)", defResp, dErr)
	}
	if sErr := fc.StopSession(t.Context(), "fc-x"); sErr != nil {
		t.Fatalf("StopSession: %v", sErr)
	}
}

func TestWSLClientEdgePathsAndHelpers(t *testing.T) {
	t.Parallel()

	// DefaultLeaseFilePath and NewLeaseStore("")
	if defPath, pErr := DefaultLeaseFilePath(); pErr != nil || !strings.HasSuffix(filepath.ToSlash(defPath), ".config/fibcolab/leases.json") {
		t.Errorf("DefaultLeaseFilePath = (%q, %v)", defPath, pErr)
	}
	if st, sErr := NewLeaseStore(""); sErr != nil || st.Path() == "" {
		t.Errorf("NewLeaseStore('') = (%v, %v)", st, sErr)
	}

	// ParseWhoAmI inline scopes, standalone scope line, and compactErrText truncation.
	inlineWho := ParseWhoAmIOutput("Auth provider: adc\nScopes: openid, email\nhttps://www.googleapis.com/auth/colaboratory\n")
	if len(inlineWho.Scopes) != 3 {
		t.Errorf("inline ParseWhoAmIOutput scopes = %v", inlineWho.Scopes)
	}
	if long := compactErrText(strings.Repeat("x", 500), ""); len(long) != 403 {
		t.Errorf("compactErrText truncation len = %d", len(long))
	}
	if empty := compactErrText("", ""); empty != "no error output" {
		t.Errorf("compactErrText empty = %q", empty)
	}
	if _, dErr := ToWSLPath("1:/bad"); dErr == nil {
		t.Error("expected invalid drive letter error")
	}
	if relWSL, rErr := ToWSLPath("relative.txt"); rErr != nil || !strings.HasPrefix(relWSL, "/") {
		t.Errorf("ToWSLPath(relative) = (%q, %v)", relWSL, rErr)
	}

	// ResolveColabBin failure on Windows (printenv failure and no executable found).
	failPrintenv := func(_ context.Context, _ string, _ []string) (string, string, int, error) {
		return "", "no wsl", 1, errors.New("wsl missing")
	}
	if _, rErr := ResolveColabBin(t.Context(), "windows", failPrintenv); !errors.Is(rErr, ErrColabNotFound) {
		t.Errorf("ResolveColabBin printenv fail = %v", rErr)
	}
	noExecWin := func(_ context.Context, _ string, args []string) (string, string, int, error) {
		if len(args) >= 2 && args[1] == "/usr/bin/printenv" {
			return "/home/nobody\n", "", 0, nil
		}
		return "", "", 1, nil
	}
	if _, rErr := ResolveColabBin(t.Context(), "windows", noExecWin); !errors.Is(rErr, ErrColabNotFound) {
		t.Errorf("ResolveColabBin no candidate = %v", rErr)
	}

	// Windows invocation path + error branches + StopSession 404 early exit + canceled sleep.
	winStub := func(_ context.Context, bin string, args []string) (string, string, int, error) {
		if bin != "wsl.exe" {
			t.Errorf("expected wsl.exe on windows, got %q", bin)
		}
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, " stop "):
			return "", "404 session not found", 1, nil
		case strings.Contains(joined, " ssh "):
			if strings.Contains(joined, "--force") {
				return "", "HTTP 429 still limited", 1, nil
			}
			return "", "HTTP 429 too many ssh", 1, nil
		case strings.Contains(joined, " exec "):
			return AgentSentinelBegin + "\n{\"rc\":3,\"error\":\"boom\"}\n" + AgentSentinelEnd + "\n", "", 1, nil
		case strings.Contains(joined, " new "):
			return "[colab] assigned m-s-direct99\n", "", 0, nil
		case strings.Contains(joined, " status "):
			return "", "404 not found", 1, nil
		default:
			return "", "HTTP 401 unauthorized", 1, nil
		}
	}
	wc, err := NewWSLClient(t.Context(), WSLClientConfig{
		ColabBin: "/home/alice/.local/bin/colab",
		GOOS:     "windows",
		RunFn:    winStub,
		SleepFn:  func(context.Context, time.Duration) error { return nil },
	})
	if err != nil {
		t.Fatalf("NewWSLClient windows: %v", err)
	}
	if wc.BinaryPath() != "/home/alice/.local/bin/colab" {
		t.Errorf("BinaryPath = %q", wc.BinaryPath())
	}
	if _, vErr := wc.Version(t.Context()); !errors.Is(vErr, ErrAuthRequired) {
		t.Errorf("Version 401 = %v", vErr)
	}
	if _, wErr := wc.WhoAmI(t.Context()); !errors.Is(wErr, ErrAuthRequired) {
		t.Errorf("WhoAmI 401 = %v", wErr)
	}
	if _, uErr := wc.Usage(t.Context()); !errors.Is(uErr, ErrAuthRequired) {
		t.Errorf("Usage 401 = %v", uErr)
	}
	if _, sErr := wc.Sessions(t.Context()); !errors.Is(sErr, ErrAuthRequired) {
		t.Errorf("Sessions 401 = %v", sErr)
	}
	if info, nErr := wc.NewSession(t.Context(), NewSessionOptions{SessionName: "fc-w", GPUTier: "L4"}); nErr != nil || info.Endpoint != "m-s-direct99" {
		t.Errorf("NewSession fallback parse = (%+v, %v)", info, nErr)
	}
	if stErr := wc.StopSession(t.Context(), "fc-w"); stErr != nil {
		t.Errorf("StopSession 404 should succeed idempotently, got %v", stErr)
	}
	if _, rErr := wc.RunSSH(t.Context(), "fc-w", []string{"echo"}); !errors.Is(rErr, ErrRateLimited) {
		t.Errorf("RunSSH double 429 = %v", rErr)
	}
	if resp, eErr := wc.RunExec(t.Context(), "fc-w", AgentSpec{Op: "exec", Argv: []string{"false"}}); eErr != nil || resp.RC != 3 {
		t.Errorf("RunExec non-zero rc framed = (%+v, %v)", resp, eErr)
	}

	// sleepWithContext and defaultExecRunner (0 CU local go version).
	if sErr := sleepWithContext(t.Context(), time.Millisecond); sErr != nil {
		t.Errorf("sleepWithContext 1ms failed: %v", sErr)
	}
	cctx, cancel := context.WithCancel(t.Context())
	cancel()
	if sErr := sleepWithContext(cctx, time.Second); !errors.Is(sErr, context.Canceled) {
		t.Errorf("sleepWithContext canceled = %v", sErr)
	}
	if out, _, rc, dErr := defaultExecRunner(t.Context(), "go", []string{"version"}); dErr != nil || rc != 0 || !strings.Contains(out, "go version") {
		t.Errorf("defaultExecRunner(go version) = (%q, rc=%d, err=%v)", out, rc, dErr)
	}
	if _, _, rc, dErr := defaultExecRunner(t.Context(), "go", []string{"nonexistent-subcommand-xyz"}); dErr != nil || rc == 0 {
		t.Errorf("defaultExecRunner failing subcommand expected non-zero rc, got rc=%d err=%v", rc, dErr)
	}
	if _, _, rc, dErr := defaultExecRunner(t.Context(), filepath.Join(t.TempDir(), "no-such-binary"), nil); dErr == nil || rc != -1 {
		t.Errorf("defaultExecRunner missing binary expected err and rc=-1, got rc=%d err=%v", rc, dErr)
	}

	// Cover transport-level error propagation across WSLClient methods and corrupt leases.json.
	errRunner := func(_ context.Context, _ string, _ []string) (string, string, int, error) {
		return "", "", -1, errors.New("exec boom")
	}
	ec, cErr := NewWSLClient(t.Context(), WSLClientConfig{
		ColabBin: "/usr/bin/colab",
		GOOS:     "linux",
		RunFn:    errRunner,
		SleepFn:  func(context.Context, time.Duration) error { return context.Canceled },
	})
	if cErr != nil {
		t.Fatalf("NewWSLClient errRunner: %v", cErr)
	}
	if _, e := ec.Version(t.Context()); e == nil {
		t.Error("expected Version err")
	}
	if _, e := ec.WhoAmI(t.Context()); e == nil {
		t.Error("expected WhoAmI err")
	}
	if _, e := ec.Usage(t.Context()); e == nil {
		t.Error("expected Usage err")
	}
	if _, e := ec.Sessions(t.Context()); e == nil {
		t.Error("expected Sessions err")
	}
	if _, e := ec.Status(t.Context(), "fc-1"); e == nil {
		t.Error("expected Status err")
	}
	if _, e := ec.NewSession(t.Context(), NewSessionOptions{SessionName: "fc-1"}); e == nil {
		t.Error("expected NewSession err")
	}
	if e := ec.StopSession(t.Context(), "fc-1"); e == nil {
		t.Error("expected StopSession err")
	}
	if _, e := ec.SessionURL(t.Context(), "fc-1"); e == nil {
		t.Error("expected SessionURL err")
	}
	if e := ec.ExportLog(t.Context(), "fc-1", filepath.Join(t.TempDir(), "a.ipynb")); e == nil {
		t.Error("expected ExportLog err")
	}
	if e := ec.Upload(t.Context(), "fc-1", filepath.Join(t.TempDir(), "a.bin"), "/content/a"); e == nil {
		t.Error("expected Upload err")
	}
	if e := ec.Download(t.Context(), "fc-1", "/tmp/a", filepath.Join(t.TempDir(), "a.bin"), 64); e == nil {
		t.Error("expected Download err")
	}
	if _, e := ec.RunSSH(t.Context(), "fc-1", []string{"true"}); e == nil {
		t.Error("expected RunSSH err")
	}
	if _, e := ec.RunExec(t.Context(), "fc-1", AgentSpec{Op: "probe"}); e == nil {
		t.Error("expected RunExec err")
	}

	// Cover rc != 0 on URL, ExportLog, Upload, Download, RunSSH (401), RunExec (no sentinel).
	rcFailRunner := func(_ context.Context, _ string, _ []string) (string, string, int, error) {
		return "", "HTTP 401 unauthorized", 1, nil
	}
	rcClient, rErr := NewWSLClient(t.Context(), WSLClientConfig{ColabBin: "/usr/bin/colab", GOOS: "linux", RunFn: rcFailRunner})
	if rErr != nil {
		t.Fatal(rErr)
	}
	if _, e := rcClient.SessionURL(t.Context(), "fc-1"); !errors.Is(e, ErrAuthRequired) {
		t.Errorf("SessionURL 401 = %v", e)
	}
	if e := rcClient.ExportLog(t.Context(), "fc-1", filepath.Join(t.TempDir(), "l.ipynb")); !errors.Is(e, ErrAuthRequired) {
		t.Errorf("ExportLog 401 = %v", e)
	}
	if e := rcClient.Upload(t.Context(), "fc-1", filepath.Join(t.TempDir(), "f"), "/content/f"); !errors.Is(e, ErrAuthRequired) {
		t.Errorf("Upload 401 = %v", e)
	}
	if e := rcClient.Download(t.Context(), "fc-1", "/tmp/f", filepath.Join(t.TempDir(), "f"), 64); !errors.Is(e, ErrAuthRequired) {
		t.Errorf("Download 401 = %v", e)
	}
	if _, e := rcClient.RunSSH(t.Context(), "fc-1", []string{"true"}); !errors.Is(e, ErrAuthRequired) {
		t.Errorf("RunSSH 401 = %v", e)
	}
	if _, e := rcClient.RunExec(t.Context(), "fc-1", AgentSpec{Op: "probe"}); !errors.Is(e, ErrAuthRequired) {
		t.Errorf("RunExec 401 = %v", e)
	}
	if _, e := NewWSLClient(t.Context(), WSLClientConfig{ColabBin: "bad path with space"}); e == nil {
		t.Error("expected invalid ColabBin path error")
	}

	// Corrupt leases.json returns JSON error.
	badLeasePath := filepath.Join(t.TempDir(), "bad_leases.json")
	if wErr := os.WriteFile(badLeasePath, []byte("{corrupt"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	badStore, _ := NewLeaseStore(badLeasePath)
	if _, lErr := badStore.Load(); lErr == nil {
		t.Error("expected corrupt leases.json error")
	}
	if _, e := badStore.FindOrphans(nil, "", ""); e == nil {
		t.Error("expected FindOrphans error on corrupt leases.json")
	}
	if e := badStore.Remove("x"); e == nil {
		t.Error("expected Remove error on corrupt leases.json")
	}
	if e := badStore.Upsert(LeaseRecord{SessionName: "x"}); e == nil {
		t.Error("expected Upsert error on corrupt leases.json")
	}

	// ParseVersionOutput empty and ParseEndpointFromOutput empty/session-line.
	if ParseVersionOutput("[colab] banner only\n") != "" {
		t.Error("expected empty ParseVersionOutput")
	}
	if ParseEndpointFromOutput("[fc-1] m-s-line1 | Hardware: L4 | Shape: STANDARD | Variant: GPU") != "m-s-line1" {
		t.Error("expected endpoint from session line")
	}
	if ParseEndpointFromOutput("nothing") != "" {
		t.Error("expected empty ParseEndpointFromOutput")
	}
	if _, ok := ExtractSentinelPayload(AgentSentinelBegin + "   " + AgentSentinelEnd); ok {
		t.Error("expected empty sentinel payload to fail")
	}

	// Cover ResolveColabBin Linux path (returns error or finds installed colab, never panics).
	_, _ = ResolveColabBin(t.Context(), "linux", nil)
	if _, e := NewWSLClient(t.Context(), WSLClientConfig{
		GOOS: "windows",
		RunFn: func(_ context.Context, _ string, _ []string) (string, string, int, error) {
			return "", "fail", 1, errors.New("no wsl")
		},
	}); !errors.Is(e, ErrColabNotFound) {
		t.Errorf("NewWSLClient auto-resolve fail = %v", e)
	}
}
