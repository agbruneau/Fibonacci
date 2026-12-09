package discovery

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/agbruneau/Fibonacci/cockpit/internal/proc"
)

// GitRefEntry represents a branch, tag, or recent commit returned by GET /api/v1/git/refs (FR-POLY-04).
type GitRefEntry struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"` // "branch" | "tag" | "commit"
	SHA     string `json:"sha"`
	Subject string `json:"subject,omitempty"`
}

var reGitRefAllowed = regexp.MustCompile(`^[A-Za-z0-9._/@~^-]{1,128}$`)

func validateGitRefSyntax(ref string) error {
	if !reGitRefAllowed.MatchString(ref) {
		return fmt.Errorf("discovery: invalid git ref syntax %q", ref)
	}
	if strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "-") || strings.HasSuffix(ref, "/") {
		return fmt.Errorf("discovery: forbidden prefix/suffix in git ref %q", ref)
	}
	if strings.Contains(ref, "..") || strings.Contains(ref, "@{") || strings.HasSuffix(ref, ".lock") {
		return fmt.Errorf("discovery: forbidden sequence in git ref %q", ref)
	}
	return nil
}

func runGitReadOnly(ctx context.Context, repoRoot string, args ...string) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	gitCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	var stdout bytes.Buffer
	res, err := proc.RunStreamed(
		gitCtx,
		proc.CommandSpec{
			Bin:  "git",
			Args: args,
			Dir:  repoRoot,
		},
		func(r io.Reader) error {
			_, copyErr := io.Copy(&stdout, io.LimitReader(r, 256*1024))
			return copyErr
		},
		nil,
	)
	if err != nil {
		return "", fmt.Errorf("git %s failed (exit=%d): %w (%s)", strings.Join(args, " "), res.ExitCode, err, strings.TrimSpace(res.StderrTail))
	}
	return stdout.String(), nil
}

// ListGitRefs lists local branches, tags, and the 20 most recent commits in read-only mode
// with zero user arguments (PRD §7.1 GET /api/v1/git/refs).
func ListGitRefs(ctx context.Context, repoRoot string) ([]GitRefEntry, error) {
	var out []GitRefEntry

	// 1. Branches and tags via git for-each-ref.
	refOut, err := runGitReadOnly(
		ctx,
		repoRoot,
		"for-each-ref",
		"--sort=-committerdate",
		"--format=%(refname:short)\t%(refname)\t%(objectname)\t%(subject)",
		"refs/heads",
		"refs/tags",
	)
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(refOut, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 4)
		if len(parts) < 3 {
			continue
		}
		kind := "branch"
		if strings.HasPrefix(parts[1], "refs/tags/") {
			kind = "tag"
		}
		subject := ""
		if len(parts) == 4 {
			subject = parts[3]
		}
		out = append(out, GitRefEntry{
			Name:    parts[0],
			Kind:    kind,
			SHA:     parts[2],
			Subject: subject,
		})
	}

	// 2. Last 20 commits via git log -n 20.
	logOut, err := runGitReadOnly(
		ctx,
		repoRoot,
		"log",
		"-n", "20",
		"--format=%h\t%H\t%s",
	)
	if err == nil {
		for _, line := range strings.Split(logOut, "\n") {
			line = strings.TrimRight(line, "\r")
			if line == "" {
				continue
			}
			parts := strings.SplitN(line, "\t", 3)
			if len(parts) < 2 {
				continue
			}
			subject := ""
			if len(parts) == 3 {
				subject = parts[2]
			}
			out = append(out, GitRefEntry{
				Name:    parts[0],
				Kind:    "commit",
				SHA:     parts[1],
				Subject: subject,
			})
		}
	}

	return out, nil
}

// VerifyGitCommit validates ref against SEC-VAL-01 syntax rules and resolves it to a commit SHA
// using `git rev-parse --verify --end-of-options <ref>^{commit}`.
func VerifyGitCommit(ctx context.Context, repoRoot, ref string) (string, error) {
	if err := validateGitRefSyntax(ref); err != nil {
		return "", err
	}
	out, err := runGitReadOnly(
		ctx,
		repoRoot,
		"rev-parse",
		"--verify",
		"--end-of-options",
		ref+"^{commit}",
	)
	if err != nil {
		return "", err
	}
	sha := strings.TrimSpace(out)
	if len(sha) != 40 {
		return "", fmt.Errorf("discovery: unexpected commit SHA %q for ref %q", sha, ref)
	}
	return sha, nil
}

// CurrentGitHead returns the current HEAD commit SHA and whether the working tree is dirty.
func CurrentGitHead(ctx context.Context, repoRoot string) (commit string, dirty bool) {
	if sha, err := runGitReadOnly(ctx, repoRoot, "rev-parse", "HEAD"); err == nil {
		commit = strings.TrimSpace(sha)
	}
	if status, err := runGitReadOnly(ctx, repoRoot, "status", "--porcelain"); err == nil {
		dirty = strings.TrimSpace(status) != ""
	}
	return commit, dirty
}
