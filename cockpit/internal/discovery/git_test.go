package discovery

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initTempGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available on PATH")
	}
	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Cockpit Test",
			"GIT_AUTHOR_EMAIL=cockpit@example.local",
			"GIT_COMMITTER_NAME=Cockpit Test",
			"GIT_COMMITTER_EMAIL=cockpit@example.local",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o600); err != nil {
		t.Fatalf("write README: %v", err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "initial commit")
	runGit("tag", "v0.1.0")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello v2\n"), 0o600); err != nil {
		t.Fatalf("update README: %v", err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "second commit")
	return dir
}

func TestGitRefsAndInvalidRefRejection(t *testing.T) {
	repo := initTempGitRepo(t)
	ctx := context.Background()

	refs, err := ListGitRefs(ctx, repo)
	if err != nil {
		t.Fatalf("ListGitRefs failed: %v", err)
	}

	var hasBranch, hasTag, commitCount bool
	var commits int
	for _, r := range refs {
		switch r.Kind {
		case "branch":
			if r.Name == "main" {
				hasBranch = true
			}
		case "tag":
			if r.Name == "v0.1.0" {
				hasTag = true
			}
		case "commit":
			commits++
		}
	}
	commitCount = commits == 2
	if !hasBranch || !hasTag || !commitCount {
		t.Fatalf("unexpected ListGitRefs result (branch=%v tag=%v commits=%d): %+v", hasBranch, hasTag, commits, refs)
	}

	// Valid refs resolve to a 40-char hex commit SHA.
	sha, err := VerifyGitCommit(ctx, repo, "HEAD")
	if err != nil {
		t.Fatalf("VerifyGitCommit(HEAD) failed: %v", err)
	}
	if len(sha) != 40 {
		t.Fatalf("expected 40-char SHA, got %q", sha)
	}
	if _, err := VerifyGitCommit(ctx, repo, "HEAD~1"); err != nil {
		t.Fatalf("VerifyGitCommit(HEAD~1) failed: %v", err)
	}
	if _, err := VerifyGitCommit(ctx, repo, "v0.1.0"); err != nil {
		t.Fatalf("VerifyGitCommit(v0.1.0) failed: %v", err)
	}

	// Malicious / invalid refs rejected before invoking git (SEC-VAL-01).
	for _, bad := range []string{"", "--evil", "-f", "/abs", "a..b", "HEAD@{0}", "foo.lock", "bad ref", strings.Repeat("a", 129)} {
		if _, err := VerifyGitCommit(ctx, repo, bad); err == nil {
			t.Errorf("VerifyGitCommit(%q) expected error, got nil", bad)
		}
	}

	// Unknown syntactically-valid ref rejected by git rev-parse.
	if _, err := VerifyGitCommit(ctx, repo, "nonexistent-branch-xyz"); err == nil {
		t.Errorf("VerifyGitCommit(nonexistent-branch-xyz) expected error")
	}

	// CurrentGitHead reports clean vs dirty state.
	headSHA, dirty := CurrentGitHead(ctx, repo)
	if headSHA != sha || dirty {
		t.Fatalf("CurrentGitHead clean = (%q, %v), want (%q, false)", headSHA, dirty, sha)
	}
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("dirty\n"), 0o600); err != nil {
		t.Fatalf("modify README: %v", err)
	}
	_, dirtyAfter := CurrentGitHead(ctx, repo)
	if !dirtyAfter {
		t.Fatalf("expected CurrentGitHead dirty=true after modifying tracked file")
	}
}
