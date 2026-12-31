package colabcli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func extractNonceFromColabArgs(args []string) string {
	for i := range len(args) - 1 {
		if args[i] != "--env" || !strings.HasPrefix(args[i+1], "FIBCOLAB_SPEC_B64=") {
			continue
		}
		b64 := strings.TrimPrefix(args[i+1], "FIBCOLAB_SPEC_B64=")
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return ""
		}
		var spec AgentSpec
		if json.Unmarshal(raw, &spec) == nil {
			return spec.Nonce
		}
	}
	return ""
}

func frameAgentJSON(jsonBody, nonce string) string {
	b, e := sentinelMarkers(nonce)
	return b + "\n" + jsonBody + "\n" + e + "\n"
}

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
		{"HTTP 412 Precondition Failed", ErrQuotaUnavailable},
		{"[colab] Allocation refused (precondition failed)", ErrQuotaUnavailable},
		{"[colab] Allocation request for H100 timed out.", ErrQuotaUnavailable},
		{"HTTPSConnectionPool: Read timed out", ErrQuotaUnavailable},
		{"RemoteDisconnected('Remote end closed connection')", ErrQuotaUnavailable},
		{"Connection aborted", ErrQuotaUnavailable},
		{"HTTP 503 capacity unavailable", ErrQuotaUnavailable},
		{"Permission denied (publickey)", ErrSSHUnavailable},
		{"ssh: connect to host 10.0.0.1 port 22: Connection timed out", ErrSSHUnavailable},
		{"unexpected crash", ErrTransport},
		{
			"╭─── Traceback (most recent call last) ───╮\n" +
				"│ /home/u/urllib3/connectionpool.py:503 in _make_request │\n" +
				"│   502   conn.request(...)                              │\n" +
				"│ ❱ 503   self._validate_conn(conn)                      │\n" +
				"╰────────────────────────────────────────────────────────╯\n" +
				"SSLError: HTTPSConnectionPool(host='8080-gpu-t4-hm-ut-euw4c0-abc-c.europe-west4.prod.r.colab.dev', port=443): [SSL: RECORD_LAYER_FAILURE] (_ssl.c:1081)",
			ErrTransport,
		},
		{
			"Traceback (most recent call last):\n" +
				"  File \"/usr/lib/python3/requests/adapters.py\", line 404, in send\n" +
				"    resp = conn.urlopen(...)\n" +
				"ssl.SSLError: [SSL: RECORD_LAYER_FAILURE] record layer failure (_ssl.c:400)\n",
			ErrTransport,
		},
	}
	for _, tc := range cases {
		if err := ClassifyCLIError(1, "", tc.msg); !errors.Is(err, tc.want) {
			t.Errorf("ClassifyCLIError(%q) = %v, want %v", tc.msg, err, tc.want)
		}
	}
	richSSL := "╭─── Traceback (most recent call last) ───╮\n" +
		strings.Repeat("│ /home/u/urllib3/connectionpool.py:503 in _make_request │\n", 12) +
		"╰────────────────────────────────────────────────────────╯\n" +
		"SSLError: [SSL: RECORD_LAYER_FAILURE] record layer failure"
	if err := ClassifyCLIError(1, "", richSSL); !errors.Is(err, ErrTransport) || !strings.Contains(err.Error(), "RECORD_LAYER_FAILURE") {
		t.Errorf("ClassifyCLIError(richSSL) = %v, want ErrTransport containing RECORD_LAYER_FAILURE", err)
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
			return "[colab] banner\n" + frameAgentJSON(`{"rc":0,"stdout":"exec-ok"}`, extractNonceFromColabArgs(args)), "", 0, nil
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
	if resp, cErr := fcMem.RunExec(t.Context(), "fc-e", AgentSpec{Op: "exec"}); cErr != nil || resp.RC != 0 {
		t.Errorf("in-mem RunExec exec = (%+v, %v)", resp, cErr)
	}
	if resp, cErr := fcMem.RunExec(t.Context(), "fc-e", AgentSpec{Op: "noop"}); cErr != nil || resp.RC != 2 {
		t.Errorf("in-mem RunExec unknown op = (%+v, %v), want rc=2", resp, cErr)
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
	if defResp, dErr := fc.RunExec(t.Context(), "fc-x", AgentSpec{Op: "unknown"}); dErr != nil || defResp.RC != 2 {
		t.Errorf("unknown op default = (%+v, %v), want rc=2", defResp, dErr)
	}
	// Verify FakeClient SSH provider mode and non-mutating purge slice.
	fc.Provider = "ssh"
	if sshInfo, nErr := fc.NewSession(t.Context(), NewSessionOptions{SessionName: "fc-ssh-1"}); nErr != nil || !strings.HasPrefix(sshInfo.Endpoint, "ssh://") || sshInfo.Variant != "SSH" {
		t.Errorf("FakeClient SSH NewSession = (%+v, %v)", sshInfo, nErr)
	}
	shredBacking := make([]string, 1, 4)
	shredBacking[0] = "/dev/shm/fibcolab-1"
	if _, pErr := fc.RunExec(t.Context(), "fc-x", AgentSpec{Op: "purge", ShredDirs: shredBacking, Dirs: []string{"/tmp/fibcolab-1"}}); pErr != nil {
		t.Fatalf("purge slice test: %v", pErr)
	}
	if len(shredBacking) != 1 || shredBacking[:2][1] != "" {
		t.Errorf("FakeClient purge mutated ShredDirs backing array: %v", shredBacking[:2])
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
			return frameAgentJSON(`{"rc":3,"error":"boom"}`, extractNonceFromColabArgs(args)), "", 1, nil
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

func TestSupportsHighMemAndWSLEnvPropagation(t *testing.T) {
	t.Parallel()

	for _, tier := range []string{"", "none", "NONE", "T4", "t4", "A100", "a100"} {
		if !SupportsHighMem(tier) {
			t.Errorf("SupportsHighMem(%q) = false, want true", tier)
		}
	}
	for _, tier := range []string{"L4", "l4", "G4", "g4", "H100", "h100"} {
		if SupportsHighMem(tier) {
			t.Errorf("SupportsHighMem(%q) = true, want false", tier)
		}
	}

	// Verify NewSession strips --high-mem for H100/G4/L4 and keeps it for A100/T4,
	// while propagating AssignRetries via context.
	var seenArgs [][]string
	var seenRetries []int
	capture := func(ctx context.Context, _ string, args []string) (string, string, int, error) {
		cp := append([]string(nil), args...)
		seenArgs = append(seenArgs, cp)
		if r, ok := assignRetriesFromContext(ctx); ok {
			seenRetries = append(seenRetries, r)
		} else {
			seenRetries = append(seenRetries, -1)
		}
		joined := strings.Join(args, " ")
		if strings.Contains(joined, " status ") {
			return "[fc-hm] m-s-hm1 | Hardware: H100 | Shape: STANDARD | Variant: GPU | Status: IDLE\n", "", 0, nil
		}
		return "[colab] Session READY.\n", "", 0, nil
	}
	client, err := NewWSLClient(t.Context(), WSLClientConfig{
		ColabBin: "/usr/bin/colab",
		GOOS:     "linux",
		RunFn:    capture,
	})
	if err != nil {
		t.Fatal(err)
	}

	zero := 0
	if _, err := client.NewSession(t.Context(), NewSessionOptions{SessionName: "fc-hm", GPUTier: "H100", HighMem: true, AssignRetries: &zero}); err != nil {
		t.Fatalf("NewSession(H100, high-mem): %v", err)
	}
	if _, err := client.NewSession(t.Context(), NewSessionOptions{SessionName: "fc-hm", GPUTier: "G4", HighMem: true, AssignRetries: &zero}); err != nil {
		t.Fatalf("NewSession(G4, high-mem): %v", err)
	}
	if _, err := client.NewSession(t.Context(), NewSessionOptions{SessionName: "fc-hm", GPUTier: "A100", HighMem: true}); err != nil {
		t.Fatalf("NewSession(A100, high-mem): %v", err)
	}

	// NewSession calls invokeColab("new", ...) then invokeColab("status", ...).
	h100New := strings.Join(seenArgs[0], " ")
	g4New := strings.Join(seenArgs[2], " ")
	a100New := strings.Join(seenArgs[4], " ")
	if strings.Contains(h100New, "--high-mem") || seenRetries[0] != 0 {
		t.Errorf("H100 new args/retries unexpected: args=%q retries=%d", h100New, seenRetries[0])
	}
	if strings.Contains(g4New, "--high-mem") || seenRetries[2] != 0 {
		t.Errorf("G4 new args/retries unexpected: args=%q retries=%d", g4New, seenRetries[2])
	}
	if !strings.Contains(a100New, "--high-mem") || seenRetries[4] != -1 {
		t.Errorf("A100 new args/retries unexpected: args=%q retries=%d", a100New, seenRetries[4])
	}

	// Verify buildColabExecEnv sets defaults and merges WSLENV on Windows without clobbering.
	envMap := func(kvs []string) map[string]string {
		m := make(map[string]string, len(kvs))
		for _, kv := range kvs {
			if k, v, ok := strings.Cut(kv, "="); ok {
				m[k] = v
			}
		}
		return m
	}

	winEnv := envMap(buildColabExecEnv([]string{"PATH=/usr/bin"}, true, nil))
	if winEnv["COLAB_CLI_ASSIGN_RETRIES"] != "1" || winEnv["COLAB_CLI_RETRY_BACKOFF"] != "5" || winEnv["COLAB_CLI_REQUEST_TIMEOUT"] != "120" {
		t.Errorf("unexpected default win env: %+v", winEnv)
	}
	if winEnv["WSLENV"] != "COLAB_CLI_ASSIGN_RETRIES:COLAB_CLI_RETRY_BACKOFF:COLAB_CLI_REQUEST_TIMEOUT" {
		t.Errorf("unexpected default WSLENV: %q", winEnv["WSLENV"])
	}

	// Override retries=0 and merge existing WSLENV without duplicating entries.
	merged := envMap(buildColabExecEnv([]string{
		"COLAB_CLI_ASSIGN_RETRIES=3",
		"COLAB_CLI_RETRY_BACKOFF=15",
		"COLAB_CLI_REQUEST_TIMEOUT=180",
		"wslenv=FOO/u:COLAB_CLI_RETRY_BACKOFF:",
	}, true, &zero))
	if merged["COLAB_CLI_ASSIGN_RETRIES"] != "0" || merged["COLAB_CLI_RETRY_BACKOFF"] != "15" || merged["COLAB_CLI_REQUEST_TIMEOUT"] != "180" {
		t.Errorf("unexpected overridden win env: %+v", merged)
	}
	if merged["WSLENV"] != "FOO/u:COLAB_CLI_RETRY_BACKOFF:COLAB_CLI_ASSIGN_RETRIES:COLAB_CLI_REQUEST_TIMEOUT" {
		t.Errorf("unexpected merged WSLENV: %q", merged["WSLENV"])
	}

	// On Linux (isWSL=false), WSLENV is not injected.
	linuxEnv := envMap(buildColabExecEnv([]string{"HOME=/home/u"}, false, nil))
	if _, hasWSL := linuxEnv["WSLENV"]; hasWSL {
		t.Errorf("unexpected WSLENV on Linux: %+v", linuxEnv)
	}
	if _, ok := assignRetriesFromContext(context.TODO()); ok {
		t.Error("expected no retries in empty context")
	}
}

func TestRemoteAgentEmitBufferlessOutStream(t *testing.T) {
	t.Parallel()

	src := string(RemoteAgentSource())
	if !strings.Contains(src, `getattr(sys.stdout, "buffer", None)`) {
		t.Fatal("remote_agent.py emit() must guard sys.stdout.buffer for IPython OutStream compatibility")
	}

	var pyBin string
	for _, cand := range []string{"python3", "python"} {
		if p, lookErr := exec.LookPath(cand); lookErr == nil {
			if exec.CommandContext(t.Context(), p, "--version").Run() == nil {
				pyBin = p
				break
			}
		}
	}
	if pyBin == "" {
		t.Skip("no working local python interpreter on PATH (structural guard already verified)")
	}
	agentPath := filepath.Join(t.TempDir(), "remote_agent.py")
	if wErr := os.WriteFile(agentPath, RemoteAgentSource(), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	specB64, err := EncodeAgentSpec(AgentSpec{Op: "unknown_noop_check"})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate Colab IPython ipykernel.iostream.OutStream (no .buffer attribute).
	driver := `
import io, os, runpy, sys
class FakeOutStream:
    def __init__(self, real):
        self._real = real
    def write(self, s):
        return self._real.write(s)
    def flush(self):
        self._real.flush()
sys.stdout = FakeOutStream(sys.stdout)
runpy.run_path(sys.argv[1], run_name="__main__")
`
	cmd := exec.CommandContext(t.Context(), pyBin, "-c", driver, agentPath)
	cmd.Env = append(os.Environ(), "FIBCOLAB_SPEC_B64="+specB64)
	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		t.Fatalf("remote_agent.py failed under bufferless OutStream: %v\noutput:\n%s", runErr, string(out))
	}
	resp, pErr := ParseAgentResponse(string(out))
	if pErr != nil || resp.RC != 2 || !strings.Contains(resp.Error, "unknown op") {
		t.Fatalf("ParseAgentResponse = (%+v, %v), raw=%q", resp, pErr, string(out))
	}
}

func TestWSLClientRunExecControlOpBoundedRetry(t *testing.T) {
	t.Parallel()

	var (
		seenTimeouts []string
		hasDeadlines []bool
		attempts     int
	)
	runner := func(ctx context.Context, _ string, args []string) (string, string, int, error) {
		attempts++
		_, ok := ctx.Deadline()
		hasDeadlines = append(hasDeadlines, ok)
		for i := range len(args) - 1 {
			if args[i] == "--timeout" {
				seenTimeouts = append(seenTimeouts, args[i+1])
			}
		}
		if attempts == 1 {
			return "", "RuntimeError: Connection was lost.", 1, nil
		}
		return frameAgentJSON(`{"rc":0}`, extractNonceFromColabArgs(args)), "", 0, nil
	}

	client, err := NewWSLClient(t.Context(), WSLClientConfig{
		ColabBin: "/usr/local/bin/colab",
		AuthMode: "adc",
		GOOS:     "linux",
		RunFn:    runner,
		SleepFn:  func(context.Context, time.Duration) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}

	resp, err := client.RunExec(t.Context(), "fc-1", AgentSpec{Op: "write_secret", Path: "/dev/shm/fibcolab-1/seed", DataB64: "AA=="})
	if err != nil || resp == nil || resp.RC != 0 {
		t.Fatalf("RunExec(write_secret) = (%+v, %v), want rc=0 after retry", resp, err)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
	if len(seenTimeouts) != 2 || seenTimeouts[0] != "30" || seenTimeouts[1] != "30" {
		t.Errorf("control op timeouts = %v, want [30 30]", seenTimeouts)
	}
	if !hasDeadlines[0] || !hasDeadlines[1] {
		t.Errorf("control op deadlines = %v, want [true true]", hasDeadlines)
	}

	// Non-control op ("exec") must keep --timeout 0 and never retry automatically.
	execCalls := 0
	execTimeout := ""
	execClient, err := NewWSLClient(t.Context(), WSLClientConfig{
		ColabBin: "/usr/local/bin/colab",
		AuthMode: "adc",
		GOOS:     "linux",
		RunFn: func(_ context.Context, _ string, args []string) (string, string, int, error) {
			execCalls++
			for i := range len(args) - 1 {
				if args[i] == "--timeout" {
					execTimeout = args[i+1]
				}
			}
			return "", "RuntimeError: Connection was lost.", 1, nil
		},
		SleepFn: func(context.Context, time.Duration) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := execClient.RunExec(t.Context(), "fc-1", AgentSpec{Op: "exec", Argv: []string{"true"}}); !errors.Is(err, ErrTransport) {
		t.Fatalf("RunExec(exec) err = %v, want ErrTransport", err)
	}
	if execCalls != 1 || execTimeout != "0" {
		t.Errorf("RunExec(exec) calls=%d timeout=%q, want calls=1 timeout=0", execCalls, execTimeout)
	}
}

func TestV100ParsersVersioningAndErrorHardening(t *testing.T) {
	t.Parallel()

	// CheckMinColabVersion >= 0.8.1 and ParseVersionOutput with prefixes.
	if got := ParseVersionOutput("google-colab-cli v0.9.2\n"); got != "0.9.2" {
		t.Errorf("ParseVersionOutput prefix = %q, want 0.9.2", got)
	}
	for _, okVer := range []string{"0.8.1", "0.8.2", "0.9.0", "1.0.0", "v1.2.3"} {
		if err := CheckMinColabVersion(okVer, MinColabCLIVersion); err != nil {
			t.Errorf("CheckMinColabVersion(%q) unexpected err: %v", okVer, err)
		}
	}
	for _, badVer := range []string{"", "dev", "0.8.0", "0.7.9", "0.0.1"} {
		if err := CheckMinColabVersion(badVer, MinColabCLIVersion); !errors.Is(err, ErrColabVersionUnsupported) {
			t.Errorf("CheckMinColabVersion(%q) = %v, want ErrColabVersionUnsupported", badVer, err)
		}
	}
	if err := CheckMinColabVersion("0.8.1", "bad-min"); !errors.Is(err, ErrColabVersionUnsupported) {
		t.Errorf("CheckMinColabVersion(invalid min) = %v", err)
	}

	// ParseUsageOutput with thousands commas.
	commaUsage := ParseUsageOutput("Current balance: 1,234.56 compute units\nUsage rate: 12.50/hr\nActive assignments: 1,024\n")
	if commaUsage.BalanceCU != 1234.56 || commaUsage.UsageRateCUHour != 12.5 || commaUsage.ActiveAssignments != 1024 {
		t.Fatalf("ParseUsageOutput commas = %+v", commaUsage)
	}

	// ParseSessionsOutput with extra future columns.
	extraCols := "[fc-9] m-s-future1 | Hardware: H100 | Shape: STANDARD | Variant: GPU | Status: BUSY | Uptime: 12m | Runtime: py312\n"
	parsed := ParseSessionsOutput(extraCols)
	if len(parsed) != 1 || parsed[0].Hardware != "H100" || parsed[0].Status != "BUSY" {
		t.Fatalf("ParseSessionsOutput extra columns = %+v", parsed)
	}

	// ParseWhoAmIOutput stops collecting scopes on unknown Key: value header.
	who := ParseWhoAmIOutput("Auth provider: adc\nScopes:\n  - openid\nProject: my-gcp-proj\nToken type: Bearer\n")
	if len(who.Scopes) != 1 || who.Scopes[0] != "openid" {
		t.Fatalf("ParseWhoAmIOutput leaked header into scopes: %+v", who.Scopes)
	}

	// Chained Rich traceback boxes preserve intermediate error text.
	chained := "╭── Box1 ──╮\n│ file.py:404 │\n╰──────────╯\nValueError: intermediate cause\n╭── Box2 ──╮\n│ file.py:503 │\n╰──────────╯\nRuntimeError: final cause"
	cleaned := stripTracebackFrames(chained)
	if !strings.Contains(cleaned, "intermediate cause") || !strings.Contains(cleaned, "final cause") || strings.Contains(cleaned, "404") {
		t.Fatalf("stripTracebackFrames chained = %q", cleaned)
	}

	// Sentinel framing: line-delimited only, intra-JSON literal does not truncate, nonce rejects spoofed frames.
	nonce := "abc123def456"
	spoofed := AgentSentinelBegin + "\n{\"rc\":0,\"stdout\":\"spoof\"}\n" + AgentSentinelEnd + "\n" +
		AgentSentinelBegin + ":" + nonce + "\n{\"rc\":0,\"stdout\":\"real " + AgentSentinelEnd + " text\"}\n" + AgentSentinelEnd + ":" + nonce + "\n"
	resp, err := ParseAgentResponseWithNonce(spoofed, nonce)
	if err != nil || resp.Stdout != "real "+AgentSentinelEnd+" text" {
		t.Fatalf("ParseAgentResponseWithNonce = (%+v, %v)", resp, err)
	}
	if _, err := ParseAgentResponseWithNonce(AgentSentinelBegin+"\n{\"rc\":0}\n"+AgentSentinelEnd+"\n", nonce); err == nil {
		t.Error("expected un-nonced sentinel to be rejected when nonce is required")
	}

	// PROTO-04 false-positive resistance in ClassifyCLIError: generic "not found" and bare numbers must stay ErrTransport.
	for _, benign := range []string{
		"bash: nvcc: command not found",
		"FileNotFoundError: config file not found",
		"Elapsed: 401 ms",
		"syntax error on line 404",
		"allocated 503 MB on device",
		"step 400 failed cleanly",
	} {
		if err := ClassifyCLIError(1, "", benign); !errors.Is(err, ErrTransport) {
			t.Errorf("ClassifyCLIError(%q) = %v, want ErrTransport (no false positive)", benign, err)
		}
	}

	// ToWSLPath UNC, control char, and drive-relative handling.
	for _, badPath := range []string{`\\server\share\file`, "//server/share/file", "C:\\bad\x00path"} {
		if _, err := ToWSLPath(badPath); err == nil {
			t.Errorf("ToWSLPath(%q) expected error", badPath)
		}
	}
	if got, err := ToWSLPath("C:relative.txt"); err != nil || !strings.HasPrefix(got, "/mnt/c/") {
		t.Errorf("ToWSLPath(drive-relative) = (%q, %v)", got, err)
	}
}

func TestWSLClientV100SecurityValidationAndEnvHardening(t *testing.T) {
	t.Parallel()

	// AuthMode and ConfigPath validation.
	if _, err := NewWSLClient(t.Context(), WSLClientConfig{ColabBin: "/usr/bin/colab", AuthMode: "--evil"}); !errors.Is(err, ErrAuthRequired) {
		t.Errorf("invalid AuthMode err = %v", err)
	}
	if _, err := NewWSLClient(t.Context(), WSLClientConfig{ColabBin: "/usr/bin/colab", AuthMode: "oauth2", ConfigPath: "-evil"}); !errors.Is(err, ErrTransport) {
		t.Errorf("leading '-' ConfigPath err = %v", err)
	}
	winCfgClient, err := NewWSLClient(t.Context(), WSLClientConfig{
		ColabBin:   "/usr/bin/colab",
		AuthMode:   "oauth2",
		ConfigPath: `C:\Temp\cfg.json`,
		GOOS:       "windows",
		RunFn: func(_ context.Context, _ string, args []string) (string, string, int, error) {
			joined := strings.Join(args, " ")
			if !strings.Contains(joined, "--config /mnt/c/Temp/cfg.json") {
				t.Errorf("expected converted Windows ConfigPath in args, got %v", args)
			}
			return "0.8.1\n", "", 0, nil
		},
	})
	if err != nil {
		t.Fatalf("NewWSLClient Windows ConfigPath: %v", err)
	}
	if _, vErr := winCfgClient.Version(t.Context()); vErr != nil {
		t.Errorf("Version: %v", vErr)
	}

	// StopSession must NOT treat "command not found" as ErrSessionNotFound success!
	stopNotFoundClient, err := NewWSLClient(t.Context(), WSLClientConfig{
		ColabBin: "/usr/bin/colab",
		GOOS:     "linux",
		RunFn: func(_ context.Context, _ string, _ []string) (string, string, int, error) {
			return "", "bash: colab: command not found", 127, nil
		},
		SleepFn: func(context.Context, time.Duration) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if sErr := stopNotFoundClient.StopSession(t.Context(), "fc-live-1"); sErr == nil || !errors.Is(sErr, ErrTransport) {
		t.Errorf("StopSession on 'command not found' = %v, want ErrTransport (must not treat as stopped)", sErr)
	}

	// RunSSH must NOT misclassify remote "nvcc: command not found" as ErrSessionNotFound,
	// and must reject flag-injecting session / remotePath / empty argv.
	sshClient, err := NewWSLClient(t.Context(), WSLClientConfig{
		ColabBin: "/usr/bin/colab",
		GOOS:     "linux",
		RunFn: func(_ context.Context, _ string, args []string) (string, string, int, error) {
			if strings.Contains(strings.Join(args, " "), " nvcc ") {
				return "", "bash: nvcc: command not found", 127, nil
			}
			return "", "", 0, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	res, rErr := sshClient.RunSSH(t.Context(), "fc-1", []string{"nvcc", "--version"})
	if rErr != nil || res == nil || res.ExitCode != 127 {
		t.Errorf("RunSSH remote command not found = (%+v, %v), want ExitCode=127 err=nil", res, rErr)
	}
	if _, e := sshClient.RunSSH(t.Context(), "-bad", []string{"true"}); e == nil {
		t.Error("expected leading '-' session rejection")
	}
	if _, e := sshClient.RunSSH(t.Context(), "fc-1", nil); e == nil {
		t.Error("expected empty argv rejection")
	}
	if e := sshClient.Upload(t.Context(), "fc-1", filepath.Join(t.TempDir(), "x"), "--inject"); e == nil {
		t.Error("expected leading '-' remotePath rejection in Upload")
	}
	if e := sshClient.Download(t.Context(), "fc-1", "--inject", filepath.Join(t.TempDir(), "x"), 64); e == nil {
		t.Error("expected leading '-' remotePath rejection in Download")
	}

	// NewSession captures endpoint from stderr fallback and uses detached status sub-context.
	newClient, err := NewWSLClient(t.Context(), WSLClientConfig{
		ColabBin: "/usr/bin/colab",
		GOOS:     "linux",
		RunFn: func(ctx context.Context, _ string, args []string) (string, string, int, error) {
			joined := strings.Join(args, " ")
			if strings.Contains(joined, " status ") {
				if ctx.Err() != nil {
					t.Errorf("post-new Status received canceled context: %v", ctx.Err())
				}
				return "", "404 session not found", 1, nil
			}
			return "[colab] Session READY.\n", "[colab] endpoint m-s-stderr77\n", 0, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	expCtx, cancel := context.WithCancel(t.Context())
	cancel()
	if info, nErr := newClient.NewSession(expCtx, NewSessionOptions{SessionName: "fc-det", GPUTier: "L4"}); nErr != nil || info.Endpoint != "m-s-stderr77" {
		t.Errorf("NewSession detached status + stderr endpoint = (%+v, %v)", info, nErr)
	}

	// ExportLog creates nested parent dir automatically.
	nestedLog := filepath.Join(t.TempDir(), "sub", "dir", "nb.ipynb")
	if e := sshClient.ExportLog(t.Context(), "fc-1", nestedLog); e != nil {
		t.Errorf("ExportLog nested dir: %v", e)
	}
	if _, stErr := os.Stat(filepath.Dir(nestedLog)); stErr != nil {
		t.Errorf("ExportLog did not create parent dir: %v", stErr)
	}

	// buildColabExecEnv: WSL_UTF8=1, case-insensitive COLAB_CLI_*, and /w stripping in WSLENV.
	zero := 0
	envOut := buildColabExecEnv([]string{
		"colab_cli_assign_retries=9",
		"WSLENV=COLAB_CLI_ASSIGN_RETRIES/w:COLAB_CLI_RETRY_BACKOFF/wu:FOO/l",
	}, true, &zero)
	envMap := make(map[string]string, len(envOut))
	for _, kv := range envOut {
		if k, v, ok := strings.Cut(kv, "="); ok {
			envMap[k] = v
		}
	}
	if envMap["WSL_UTF8"] != "1" {
		t.Errorf("expected WSL_UTF8=1, got %q", envMap["WSL_UTF8"])
	}
	if envMap["COLAB_CLI_ASSIGN_RETRIES"] != "0" {
		t.Errorf("expected case-insensitive override COLAB_CLI_ASSIGN_RETRIES=0, got %+v", envMap)
	}
	if strings.Contains(envMap["WSLENV"], "/w") {
		t.Errorf("expected /w stripped from required WSLENV entries, got %q", envMap["WSLENV"])
	}

	// limitedBuffer bounds writes without erroring.
	lb := &limitedBuffer{limit: 5}
	if n, wErr := lb.Write([]byte("hello world")); wErr != nil || n != 11 || lb.String() != "hello" || !lb.truncated {
		t.Errorf("limitedBuffer = (%q, n=%d, trunc=%t, err=%v)", lb.String(), n, lb.truncated, wErr)
	}
}

func TestLeaseStoreConcurrencySSHIsolationAndOrphanGuards(t *testing.T) {
	t.Parallel()

	leasePath := filepath.Join(t.TempDir(), "concurrent_leases.json")
	store, err := NewLeaseStore(leasePath)
	if err != nil {
		t.Fatal(err)
	}

	// Two SSH runs sharing the exact same ssh:// endpoint must coexist cleanly.
	now := time.Now().UTC()
	ep := "ssh://ubuntu@192.0.2.10:22"
	if uErr := store.Upsert(LeaseRecord{
		SessionName:  "fc-ssh-1",
		Endpoint:     ep,
		Provider:     "ssh",
		RunID:        "fibcolab-run-1",
		RemoteTmpDir: "/var/tmp/fibcolab/fibcolab-run-1",
		RemoteShmDir: "/dev/shm/fibcolab-run-1",
		CreatedAt:    now,
	}); uErr != nil {
		t.Fatalf("Upsert ssh-1: %v", uErr)
	}
	if uErr := store.Upsert(LeaseRecord{
		SessionName:  "fc-ssh-2",
		Endpoint:     ep,
		Provider:     "ssh",
		RunID:        "fibcolab-run-2",
		RemoteTmpDir: "/var/tmp/fibcolab/fibcolab-run-2",
		RemoteShmDir: "/dev/shm/fibcolab-run-2",
		CreatedAt:    now,
	}); uErr != nil {
		t.Fatalf("Upsert ssh-2: %v", uErr)
	}

	recs, err := store.Load()
	if err != nil || len(recs) != 2 {
		t.Fatalf("expected 2 isolated SSH leases on shared endpoint, got (%+v, %v)", recs, err)
	}
	// Remove("") must be a no-op; Remove(ep) must NOT wipe SSH leases on shared endpoint.
	if rErr := store.Remove(""); rErr != nil {
		t.Fatalf("Remove empty: %v", rErr)
	}
	if rErr := store.Remove(ep); rErr != nil {
		t.Fatalf("Remove ssh endpoint: %v", rErr)
	}
	if recs2, _ := store.Load(); len(recs2) != 2 {
		t.Fatalf("Remove(ssh endpoint) wiped SSH leases: %+v", recs2)
	}
	if matches, mErr := store.FindSSHMatches(ep); mErr != nil || len(matches) != 2 {
		t.Fatalf("FindSSHMatches(endpoint) = (%+v, %v), want 2", matches, mErr)
	}
	if matches, mErr := store.FindSSHMatches("fc-ssh-1"); mErr != nil || len(matches) != 1 || matches[0].RunID != "fibcolab-run-1" {
		t.Fatalf("FindSSHMatches(fc-ssh-1) = (%+v, %v)", matches, mErr)
	}
	if matches, mErr := store.FindSSHMatches(""); mErr != nil || len(matches) != 0 {
		t.Fatalf("FindSSHMatches('') = (%+v, %v)", matches, mErr)
	}
	if rErr := store.Remove("fc-ssh-1"); rErr != nil {
		t.Fatalf("Remove fc-ssh-1: %v", rErr)
	}
	if recs3, _ := store.Load(); len(recs3) != 1 || recs3[0].SessionName != "fc-ssh-2" {
		t.Fatalf("after Remove(fc-ssh-1) = %+v", recs3)
	}

	// FindOrphans must never match external "[?]" sessions even if a corrupt record has SessionName="?".
	if uErr := store.Upsert(LeaseRecord{SessionName: "?", Endpoint: "m-s-ours", CreatedAt: now}); uErr != nil {
		t.Fatal(uErr)
	}
	orphans, err := store.FindOrphans([]SessionInfo{
		{Name: "?", Endpoint: "m-s-external-user"},
		{Name: "?", Endpoint: "m-s-ours"},
	}, "", "")
	if err != nil || len(orphans) != 1 || orphans[0].Endpoint != "m-s-ours" {
		t.Fatalf("FindOrphans matched external [?] session: %+v (err=%v)", orphans, err)
	}

	// Concurrent Upsert/Load/Remove race test across multiple LeaseStore instances sharing the same file.
	const workers = 8
	var wg sync.WaitGroup
	errCh := make(chan error, workers*3)
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			st, sErr := NewLeaseStore(leasePath)
			if sErr != nil {
				errCh <- sErr
				return
			}
			name := fmt.Sprintf("fc-conc-%d", idx)
			if uErr := st.Upsert(LeaseRecord{SessionName: name, Endpoint: fmt.Sprintf("m-s-conc-%d", idx), CreatedAt: now}); uErr != nil {
				errCh <- uErr
				return
			}
			if _, lErr := st.Load(); lErr != nil {
				errCh <- lErr
				return
			}
			if rErr := st.Remove(name); rErr != nil {
				errCh <- rErr
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Errorf("concurrent LeaseStore error: %v", e)
	}
}

func TestColabCLICoverageEdgeBranches(t *testing.T) {
	t.Parallel()

	// limitedBuffer unlimited mode + second write after saturation.
	lbUnlim := &limitedBuffer{}
	if _, err := lbUnlim.Write([]byte("abc")); err != nil || lbUnlim.String() != "abc" {
		t.Errorf("unlimited buffer failed: %q %v", lbUnlim.String(), err)
	}
	lbCap := &limitedBuffer{limit: 3}
	_, _ = lbCap.Write([]byte("abcd"))
	_, _ = lbCap.Write([]byte("ef"))
	if lbCap.String() != "abc" || !lbCap.truncated {
		t.Errorf("capped buffer = (%q, %t)", lbCap.String(), lbCap.truncated)
	}

	// assignRetriesFromContext(nil) returns false.
	if _, ok := assignRetriesFromContext(context.Background()); ok {
		t.Error("expected false on empty context")
	}

	// WSLClient invalid session / config / status empty / timeout decode paths.
	if _, err := NewWSLClient(t.Context(), WSLClientConfig{ColabBin: "/usr/bin/colab", GOOS: "windows", ConfigPath: `\\server\share\cfg`}); err == nil {
		t.Error("expected Windows UNC ConfigPath error")
	}
	okStub := func(_ context.Context, _ string, _ []string) (string, string, int, error) {
		return "", "", 0, nil
	}
	c, err := NewWSLClient(t.Context(), WSLClientConfig{ColabBin: "/usr/bin/colab", GOOS: "linux", RunFn: okStub, SleepFn: func(context.Context, time.Duration) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	if _, e := c.Status(t.Context(), "-bad"); e == nil {
		t.Error("Status(-bad) expected error")
	}
	if _, e := c.Status(t.Context(), "fc-empty"); !errors.Is(e, ErrSessionNotFound) {
		t.Errorf("Status(empty output) = %v, want ErrSessionNotFound", e)
	}
	if _, e := c.NewSession(t.Context(), NewSessionOptions{SessionName: "-bad"}); e == nil {
		t.Error("NewSession(-bad) expected error")
	}
	if e := c.StopSession(t.Context(), "-bad"); e == nil {
		t.Error("StopSession(-bad) expected error")
	}
	if _, e := c.SessionURL(t.Context(), "-bad"); e == nil {
		t.Error("SessionURL(-bad) expected error")
	}
	if e := c.ExportLog(t.Context(), "-bad", filepath.Join(t.TempDir(), "a")); e == nil {
		t.Error("ExportLog(-bad) expected error")
	}
	if e := c.Upload(t.Context(), "-bad", filepath.Join(t.TempDir(), "a"), "/tmp/a"); e == nil {
		t.Error("Upload(-bad) expected error")
	}
	if e := c.Download(t.Context(), "-bad", "/tmp/a", filepath.Join(t.TempDir(), "a"), 64); e == nil {
		t.Error("Download(-bad) expected error")
	}
	if _, e := c.RunExec(t.Context(), "-bad", AgentSpec{Op: "probe"}); e == nil {
		t.Error("RunExec(-bad) expected error")
	}

	// decodeRunExecOutcome attemptTimedOut branch.
	if _, e := decodeRunExecOutcome("", "", -1, context.DeadlineExceeded, true, ""); !errors.Is(e, ErrTransport) {
		t.Errorf("decodeRunExecOutcome(attemptTimedOut) = %v, want ErrTransport", e)
	}

	// Stale lock recovery (Windows lockfile / Unix flock) + renameLeaseFile missing source error.
	leaseDir := t.TempDir()
	leasePath := filepath.Join(leaseDir, "stale_leases.json")
	lockPath := leasePath + ".lock"
	if wErr := os.WriteFile(lockPath, []byte("pid=999999\n"), 0o600); wErr != nil {
		t.Fatal(wErr)
	}
	oldTime := time.Now().Add(-2 * time.Minute)
	if cErr := os.Chtimes(lockPath, oldTime, oldTime); cErr != nil {
		t.Fatal(cErr)
	}
	staleStore, sErr := NewLeaseStore(leasePath)
	if sErr != nil {
		t.Fatal(sErr)
	}
	if uErr := staleStore.Upsert(LeaseRecord{SessionName: "fc-stale-ok", Endpoint: "m-s-stale1", CreatedAt: time.Now().UTC()}); uErr != nil {
		t.Fatalf("Upsert after stale lock failed: %v", uErr)
	}
	if rErr := renameLeaseFile(filepath.Join(leaseDir, "missing.tmp"), filepath.Join(leaseDir, "dst")); rErr == nil {
		t.Error("expected renameLeaseFile error on missing source")
	}

	// FakeClient custom handlers + missing upload source + local exec op.
	fc := NewFakeClient()
	fc.LocalRootDir = t.TempDir()
	if e := fc.Upload(t.Context(), "s", filepath.Join(t.TempDir(), "missing.bin"), "/tmp/x"); e == nil {
		t.Error("FakeClient.Upload(missing) expected error")
	}
	if resp, e := fc.RunExec(t.Context(), "s", AgentSpec{Op: "exec", Argv: []string{"true"}}); e != nil || resp.RC != 0 {
		t.Errorf("FakeClient local exec = (%+v, %v)", resp, e)
	}
	fc.SSHHandler = func(_ context.Context, _ string, _ []string) (*ExecResult, error) {
		return &ExecResult{ExitCode: 7, Stdout: "custom-ssh"}, nil
	}
	if res, e := fc.RunSSH(t.Context(), "s", []string{"x"}); e != nil || res.ExitCode != 7 {
		t.Errorf("FakeClient custom SSHHandler = (%+v, %v)", res, e)
	}
	fc.ExecHandler = func(_ context.Context, _ string, _ AgentSpec) (*AgentResponse, error) {
		return &AgentResponse{RC: 9, Stdout: "custom-exec"}, nil
	}
	if resp, e := fc.RunExec(t.Context(), "s", AgentSpec{Op: "probe"}); e != nil || resp.RC != 9 {
		t.Errorf("FakeClient custom ExecHandler = (%+v, %v)", resp, e)
	}

	// stripRichTracebackBox unclosed box + ParseSessionsOutput malformed line.
	if got := stripTracebackFrames("before ╭ unclosed box"); !strings.Contains(got, "unclosed box") {
		t.Errorf("unclosed Rich box = %q", got)
	}
	if list := ParseSessionsOutput("[fc-1] m-s-1 | NoKnownKey: val\n"); len(list) != 0 {
		t.Errorf("expected 0 sessions for unknown-key-only line, got %+v", list)
	}
	if ParseVersionOutput("Version: custom-dev\n") != "custom-dev" {
		t.Errorf("ParseVersionOutput non-semver fallback failed")
	}
}

func TestResolvePrivateStateDir(t *testing.T) {
	// Windows WSL2 path via XDG_RUNTIME_DIR.
	var calls [][]string
	winXDG, err := ResolvePrivateStateDir(t.Context(), "windows", func(_ context.Context, bin string, args []string) (string, string, int, error) {
		calls = append(calls, append([]string{bin}, args...))
		if slices.Contains(args, "XDG_RUNTIME_DIR") {
			return "/run/user/1000\n", "", 0, nil
		}
		return "", "", 0, nil
	})
	if err != nil || winXDG != "/run/user/1000/fibcolab" {
		t.Fatalf("ResolvePrivateStateDir(win XDG) = (%q, %v)", winXDG, err)
	}
	if len(calls) < 2 || !slices.Contains(calls[1], "0700") {
		t.Errorf("expected mkdir -p -m 0700 call, got %v", calls)
	}

	// Windows WSL2 fallback to HOME/.cache when XDG_RUNTIME_DIR is unset.
	winHome, err := ResolvePrivateStateDir(t.Context(), "windows", func(_ context.Context, _ string, args []string) (string, string, int, error) {
		if slices.Contains(args, "XDG_RUNTIME_DIR") {
			return "", "", 1, nil
		}
		if slices.Contains(args, "HOME") {
			return "/home/alice\n", "", 0, nil
		}
		return "", "", 0, nil
	})
	if err != nil || winHome != "/home/alice/.cache/fibcolab" {
		t.Fatalf("ResolvePrivateStateDir(win HOME) = (%q, %v)", winHome, err)
	}

	// Windows error paths (missing HOME, unsafe HOME, mkdir failure).
	if _, err := ResolvePrivateStateDir(t.Context(), "windows", func(_ context.Context, _ string, _ []string) (string, string, int, error) {
		return "", "no env", 1, nil
	}); !errors.Is(err, ErrTransport) {
		t.Errorf("expected ErrTransport on printenv failure, got %v", err)
	}
	if _, err := ResolvePrivateStateDir(t.Context(), "windows", func(_ context.Context, _ string, args []string) (string, string, int, error) {
		if slices.Contains(args, "HOME") {
			return "/home/../evil\n", "", 0, nil
		}
		return "", "", 1, nil
	}); !errors.Is(err, ErrTransport) {
		t.Errorf("expected ErrTransport on unsafe HOME, got %v", err)
	}
	if _, err := ResolvePrivateStateDir(t.Context(), "windows", func(_ context.Context, _ string, args []string) (string, string, int, error) {
		if slices.Contains(args, "XDG_RUNTIME_DIR") {
			return "/run/user/1000\n", "", 0, nil
		}
		if slices.Contains(args, "/usr/bin/mkdir") {
			return "", "perm denied", 1, nil
		}
		return "", "", 0, nil
	}); !errors.Is(err, ErrTransport) {
		t.Errorf("expected ErrTransport on mkdir failure, got %v", err)
	}

	// Native POSIX resolution via XDG_RUNTIME_DIR (only when running on POSIX paths).
	if runtime.GOOS != "windows" {
		tmp := t.TempDir()
		t.Setenv("XDG_RUNTIME_DIR", tmp)
		got, err := ResolvePrivateStateDir(t.Context(), "linux", nil)
		if err != nil || got != filepath.Join(tmp, "fibcolab") {
			t.Fatalf("ResolvePrivateStateDir(linux) = (%q, %v)", got, err)
		}
		info, stErr := os.Stat(got)
		if stErr != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("expected 0700 dir mode, got %v (err=%v)", info, stErr)
		}
	}
}
