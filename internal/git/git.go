package git

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type Client struct{}

const defaultGitTimeout = 30 * time.Second
const cacheDirectoryEnvironment = "REPORA_CACHE_DIR"

var gitTimeout = defaultGitTimeout

var urlCredentialPattern = regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)([^/@\s]+)@`)
var scpCredentialPattern = regexp.MustCompile(`(?i)([^\s/@:]+):([^\s/@]+)@([a-z0-9.-]+)`)
var credentialValuePattern = regexp.MustCompile(`(?i)\b(password|passwd|token|access_token|oauth2)=([^\s&]+)`)

func MirrorPath(identity string) (string, error) {
	segment, err := SafePathSegment(identity)
	if err != nil {
		return "", err
	}
	root, err := cacheRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, segment+".git"), nil
}

func cacheRoot() (string, error) {
	if configured := os.Getenv(cacheDirectoryEnvironment); configured != "" {
		if !filepath.IsAbs(configured) {
			return "", fmt.Errorf("%s must be an absolute path", cacheDirectoryEnvironment)
		}
		return filepath.Clean(configured), nil
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}
	return filepath.Join(home, ".cache", "repora"), nil
}

func SafePathSegment(identity string) (string, error) {
	identity = strings.TrimSpace(identity)
	if identity == "" {
		return "", fmt.Errorf("identity is required")
	}
	return "uid-" + base64.RawURLEncoding.EncodeToString([]byte(identity)), nil
}

func (Client) EnsureMirror(path, canonicalURL string) error {
	if err := rejectSymlinkComponents(path); err != nil {
		return fmt.Errorf("validate mirror path: %w", err)
	}

	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("validate mirror path: symlink component %q is not allowed", path)
		}
		if !info.IsDir() {
			if err := os.Remove(path); err != nil {
				return fmt.Errorf("remove invalid mirror path: %w", err)
			}
		} else {
			valid, err := isValidMirror(path)
			if err != nil {
				return fmt.Errorf("validate mirror repo: %w", err)
			}
			if valid {
				return nil
			}
			if err := removeMirrorPath(path); err != nil {
				return fmt.Errorf("remove corrupted mirror cache: %w", err)
			}
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat mirror repo: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create mirror cache: %w", err)
	}
	// Resolve Git's URL rewriting without contacting the remote.
	effective, err := output("", "ls-remote", "--get-url", "--", canonicalURL)
	if err != nil {
		return fmt.Errorf("cannot verify clone destination: %w", err)
	}
	if canonicalURL == "" || strings.ContainsAny(canonicalURL, "\r\n\x00") ||
		effective != canonicalURL+"\n" {
		return fmt.Errorf("effective clone destination differs from configured endpoint; inspect local Git URL settings")
	}
	if err := run("", "clone", "--mirror", canonicalURL, path); err != nil {
		if cleanupErr := removeMirrorPath(path); cleanupErr != nil {
			return fmt.Errorf("clone mirror: %w; cleanup incomplete mirror: %v", err, cleanupErr)
		}
		return fmt.Errorf("clone mirror: %w", err)
	}
	return nil
}

func rejectSymlinkComponents(path string) error {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve absolute path: %w", err)
	}
	volume := filepath.VolumeName(absolute)
	current := volume + string(os.PathSeparator)
	remainder := strings.TrimPrefix(absolute, current)
	for _, component := range strings.Split(remainder, string(os.PathSeparator)) {
		if component == "" {
			continue
		}
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return fmt.Errorf("inspect %q: %w", current, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink component %q is not allowed", current)
		}
	}
	return nil
}

func removeMirrorPath(path string) error {
	if err := rejectSymlinkComponents(path); err != nil {
		return err
	}
	return os.RemoveAll(path)
}

func isValidMirror(path string) (bool, error) {
	out, err := output(path, "rev-parse", "--is-bare-repository")
	if err != nil {
		return false, nil
	}
	return strings.TrimSpace(out) == "true", nil
}

func (Client) ConfigureRemote(repoPath, name, url string) error {
	if err := run(repoPath, "remote", "get-url", name); err == nil {
		if err := run(repoPath, "remote", "set-url", name, url); err != nil {
			return err
		}
	} else if err := run(repoPath, "remote", "add", name, url); err != nil {
		return err
	}
	return validateRemoteDestination(repoPath, name, url)
}

// validateRemoteDestination verifies both effective URL lists, including Git
// URL rewrites and separate push URLs. Never reflect unexpected URLs in errors.
func validateRemoteDestination(repoPath, name, expected string) error {
	if expected == "" || strings.ContainsAny(expected, "\r\n\x00") {
		return fmt.Errorf("invalid expected remote destination")
	}
	for _, direction := range []string{"fetch", "push"} {
		args := []string{"remote", "get-url", "--all"}
		if direction == "push" {
			args = append(args, "--push")
		}
		actual, err := output(repoPath, append(args, "--", name)...)
		if err != nil {
			return fmt.Errorf("cannot verify effective remote %s destination", direction)
		}
		// Compare the complete list, not just its first entry.
		if actual != expected+"\n" {
			return fmt.Errorf("effective remote %s destination differs from configured endpoint; inspect local Git URL settings", direction)
		}
	}
	return nil
}

// Recheck before mutation in case a cached push URL or rewrite changed after
// observation. The cache and its configured fetch URL remain operator-trusted.
func validateConfiguredRemoteDestination(repoPath, name string) error {
	raw, err := output(repoPath, "config", "--null", "--get-all", "remote."+name+".url")
	if err != nil || strings.Count(raw, "\x00") != 1 || !strings.HasSuffix(raw, "\x00") {
		return fmt.Errorf("cannot verify a single configured remote destination")
	}
	return validateRemoteDestination(repoPath, name, strings.TrimSuffix(raw, "\x00"))
}

func (Client) Fetch(repoPath, name string) error {
	return run(repoPath, "fetch", "--prune", name)
}

func (Client) SyncMirrorFromRemote(repoPath, remote string) error {
	return run(repoPath, "fetch", "--prune", remote, "+refs/*:refs/*")
}

func (Client) SetRemoteHead(repoPath, name string) error {
	return run(repoPath, "remote", "set-head", name, "-a")
}

func (Client) RevListLeftRightCount(repoPath, left, right string) (string, error) {
	return output(repoPath, "rev-list", "--left-right", "--count", left+"..."+right)
}

func (Client) RevParseShort(repoPath, rev string) (string, error) {
	return output(repoPath, "rev-parse", "--short", rev)
}

func (Client) PushMirror(repoPath, remote string) error {
	if err := validateConfiguredRemoteDestination(repoPath, remote); err != nil {
		return err
	}
	return run(repoPath, "push", "--mirror", remote)
}

func (Client) ResolveRevision(repoPath, rev string) (string, error) {
	out, err := output(repoPath, "rev-parse", rev)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func (Client) ResolveRemoteHeadBranch(repoPath, remote string) (string, error) {
	out, err := output(repoPath, "symbolic-ref", "--short", "refs/remotes/"+remote+"/HEAD")
	if err != nil {
		return "", err
	}
	ref := strings.TrimSpace(out)
	prefix := remote + "/"
	if strings.HasPrefix(ref, prefix) {
		return strings.TrimPrefix(ref, prefix), nil
	}
	return ref, nil
}

// PushBranch binds a non-destructive action to both reviewed commits. A lease
// alone permits rewrites, so prove ancestry independently of the plan's force bit.
func (c Client) PushBranch(repoPath, remote, sourceOID, dstBranch, expectedOldOID string) error {
	_, err := c.PushBranchAttempt(repoPath, remote, sourceOID, dstBranch, expectedOldOID)
	return err
}

// PushBranchAttempt also reports whether Git was invoked to push.
func (Client) PushBranchAttempt(repoPath, remote, sourceOID, dstBranch, expectedOldOID string) (bool, error) {
	if err := validateConfiguredRemoteDestination(repoPath, remote); err != nil {
		return false, err
	}
	if sourceOID == expectedOldOID {
		return false, fmt.Errorf("expected a strict fast-forward")
	}
	// Ignore synthetic ancestry from local replacement objects and grafts.
	_, err := outputBytesWithInput(repoPath, nil, []gitEnvOverride{{Key: "GIT_GRAFT_FILE", Value: os.DevNull}},
		"--no-replace-objects", "-c", "core.commitGraph=false", "merge-base", "--is-ancestor", expectedOldOID, sourceOID)
	if err != nil {
		return false, fmt.Errorf("cannot prove fast-forward: %w", err)
	}
	dst := "refs/heads/" + dstBranch
	// Git tries ref names before object IDs in a push refspec. The ^0
	// suffix forces a commit expression even if a tag is named after the OID.
	refspec := sourceOID + "^0:" + dst
	out, err := output(repoPath, "--no-replace-objects", "push", "--porcelain", "--no-follow-tags", "--recurse-submodules=no", "--force-with-lease="+dst+":"+expectedOldOID, "--", remote, refspec)
	if err != nil {
		return true, err
	}
	// Git exits successfully for an already-current destination even with a stale lease.
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, " \t"+refspec+"\t") {
			return true, nil
		}
	}
	return true, fmt.Errorf("fast-forward not confirmed for %s; re-observe before retrying", dst)
}

func (Client) ForcePushBranchWithLease(repoPath, remote, srcRef, dstBranch, expectedOldOID string) error {
	if err := validateConfiguredRemoteDestination(repoPath, remote); err != nil {
		return err
	}
	lease := "--force-with-lease=refs/heads/" + dstBranch + ":" + expectedOldOID
	refspec := srcRef + "^0:refs/heads/" + dstBranch
	return run(repoPath, "--no-replace-objects", "push", "--no-follow-tags", "--recurse-submodules=no", lease, "--", remote, refspec)
}

func run(repoPath string, args ...string) error {
	return runContext(context.Background(), repoPath, args...)
}

func runContext(parent context.Context, repoPath string, args ...string) error {
	ctx, cancel := context.WithTimeout(parent, gitTimeout)
	defer cancel()

	cmd := gitCommandContext(ctx, repoPath, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		command := redactSensitive(strings.Join(args, " "))
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("git %s: %w", command, ctxErr)
		}
		detail := strings.TrimSpace(redactSensitive(string(out)))
		if detail != "" {
			return fmt.Errorf("git %s: %w: %s", command, err, detail)
		}
		return fmt.Errorf("git %s: %w", command, err)
	}
	return nil
}

func output(repoPath string, args ...string) (string, error) {
	return outputContext(context.Background(), repoPath, args...)
}

func outputContext(parent context.Context, repoPath string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, gitTimeout)
	defer cancel()

	cmd := gitCommandContext(ctx, repoPath, args...)
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	out, err := cmd.Output()
	if err != nil {
		command := redactSensitive(strings.Join(args, " "))
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("git %s: %w", command, ctxErr)
		}
		return "", fmt.Errorf("git %s: %w: %s", command, err, strings.TrimSpace(redactSensitive(diagnostics.String())))
	}
	return string(out), nil
}

func redactSensitive(value string) string {
	value = urlCredentialPattern.ReplaceAllString(value, `${1}[REDACTED]@`)
	value = scpCredentialPattern.ReplaceAllString(value, `[REDACTED]@$3`)
	return credentialValuePattern.ReplaceAllString(value, `$1=[REDACTED]`)
}

func gitCommandContext(ctx context.Context, repoPath string, args ...string) *exec.Cmd {
	if repoPath != "" {
		args = append([]string{"-C", repoPath}, args...)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	// A caller may be running inside a Git hook. Keep transport credentials
	// and user policy, but bind repository state to the explicit working directory.
	cmd.Env = make([]string, 0)
	for _, item := range os.Environ() {
		key, _, _ := strings.Cut(item, "=")
		switch strings.ToUpper(key) {
		case "GIT_DIR", "GIT_COMMON_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE",
			"GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES",
			"GIT_SHALLOW_FILE", "GIT_GRAFT_FILE", "GIT_REPLACE_REF_BASE", "GIT_NAMESPACE",
			"GIT_QUARANTINE_PATH", "GIT_PREFIX":
			continue
		}
		cmd.Env = append(cmd.Env, item)
	}
	configureGitCommand(cmd)
	return cmd
}
