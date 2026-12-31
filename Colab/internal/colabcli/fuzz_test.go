package colabcli

import (
	"errors"
	"path"
	"slices"
	"strings"
	"testing"
)

func FuzzParseCLIsAndAgent(f *testing.F) {
	seeds := []string{
		"",
		"[colab] update notice\nVersion: 0.8.1\n",
		"google-colab-cli v0.9.2\n",
		"Auth provider: adc\nEmail: u@e.com\nScopes:\n  - openid\nProject: p1\n",
		"Current balance: 1,234.56 compute units\nUsage rate: 3.09/hr\nActive assignments: 2\n",
		"[fc-1] m-s-abc123 | Hardware: L4 | Shape: STANDARD | Variant: GPU | Status: IDLE | Extra: ok\n",
		"[?] m-s-orphan9 | Hardware: A100 | Shape: HIGH_RAM | Variant: GPU\n",
		"https://colab.research.google.com/notebooks/empty.ipynb\n",
		AgentSentinelBegin + "\n{\"rc\":0,\"stdout\":\"ok\"}\n" + AgentSentinelEnd + "\n",
		"╭── Traceback ──╮\n│ file.py:404 │\n╰───────────────╯\nSSLError: boom\n",
		"HTTP 401 unauthorized",
		"HTTP 429 too many ssh",
		"404 session not found",
		"bash: nvcc: command not found",
		`C:\Github\Fib\Colab`,
		`\\server\share\file`,
	}
	for _, s := range seeds {
		f.Add(s, "")
		f.Add(s, "deadbeef01")
	}

	f.Fuzz(func(t *testing.T, raw, nonce string) {
		v := ParseVersionOutput(raw)
		_ = CheckMinColabVersion(v, MinColabCLIVersion)
		_ = ParseWhoAmIOutput(raw)
		_ = ParseUsageOutput(raw)
		_ = ParseSessionsOutput(raw)
		_, _ = ParseURLOutput(raw)
		_ = ParseEndpointFromOutput(raw)
		_ = StripColabBanners(raw)
		_, _ = ExtractSentinelPayloadWithNonce(raw, nonce)
		_, _ = ParseAgentResponseWithNonce(raw, nonce)
		err := ClassifyCLIError(1, raw, raw)
		if err == nil {
			t.Fatal("ClassifyCLIError returned nil")
		}
		_, _ = ToWSLPath(raw)
	})
}

func FuzzValidateRemoteWorkDirAndSSHHost(f *testing.F) {
	dirSeeds := []string{
		"",
		"/",
		"/tmp",
		"/tmp/fibcolab",
		"/tmp/.",
		"//home",
		"//content/drive",
		"/mnt/g/spill",
		"/mnt/gpu-nvme/fibcolab",
		"/var/tmp/fibcolab",
		"/var/tmp/../etc",
		"/etc/fibcolab",
		"/dev/shm/fibcolab",
		"-work",
		"/scratch/fib;id",
	}
	hostSeeds := []string{
		"",
		"localhost",
		"gpu-vm-01.example.com",
		"192.0.2.10",
		"2001:db8::1",
		"-oProxyCommand=id",
		"fe80::1%eth0",
		"bad host",
		"a;id",
	}
	for _, d := range dirSeeds {
		for _, h := range hostSeeds[:3] {
			f.Add(d, h, "ubuntu", "ext4")
		}
	}
	for _, h := range hostSeeds {
		f.Add("/var/tmp/fibcolab", h, "-bad", "fuse.drivefs")
	}

	f.Fuzz(func(t *testing.T, workDir, host, user, fsType string) {
		if err := ValidateRemoteWorkDir(workDir); err == nil {
			if strings.HasPrefix(workDir, "-") || !strings.HasPrefix(workDir, "/") {
				t.Fatalf("ValidateRemoteWorkDir accepted unsafe root %q", workDir)
			}
			segs := strings.Split(workDir, "/")
			if slices.Contains(segs, "..") || slices.Contains(segs, ".") || strings.Contains(workDir, "//") {
				t.Fatalf("ValidateRemoteWorkDir accepted unnormalized path %q", workDir)
			}
			clean := strings.ToLower(path.Clean(workDir))
			for _, bad := range []string{"/tmp", "/dev", "/etc", "/usr", "/root", "/home", "/content/drive", "/mnt/g"} {
				if clean == bad || strings.HasPrefix(clean, bad+"/") {
					t.Fatalf("ValidateRemoteWorkDir accepted forbidden prefix %q via %q", bad, workDir)
				}
			}
		} else if !errors.Is(err, ErrInvalidSSHConfig) {
			t.Fatalf("ValidateRemoteWorkDir(%q) error not wrapped in ErrInvalidSSHConfig: %v", workDir, err)
		}

		if err := ValidateSSHHost(host); err == nil {
			if host == "" || strings.HasPrefix(host, "-") || strings.ContainsRune(host, '%') {
				t.Fatalf("ValidateSSHHost accepted unsafe host %q", host)
			}
		} else if !errors.Is(err, ErrInvalidSSHConfig) {
			t.Fatalf("ValidateSSHHost(%q) error not wrapped in ErrInvalidSSHConfig: %v", host, err)
		}

		_ = ValidateSSHUser(user)
		_ = IsUnsafeRemoteFSType(fsType)
		_ = SupportsHighMem(fsType)
	})
}
