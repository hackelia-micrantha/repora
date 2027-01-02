package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"repoctl/internal/promotion"
	"repoctl/internal/status"
)

// Use real Git servers on disk. The SSH shim accepts only these fixture paths.
func TestFastForwardFromMirror(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses POSIX ssh shim")
	}
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_ALLOW_PROTOCOL", "ssh:file")
	t.Setenv("GIT_SSH_VARIANT", "simple")
	t.Setenv("FIXTURE_ROOT", dir)
	shim := filepath.Join(dir, "ssh")
	write := func(path, body string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(shim, `#!/bin/sh
case "$1:$2" in
 "git@github.com:git-upload-pack 'example/source.git'") exec git-upload-pack "$FIXTURE_ROOT/source";;
 "git@gitlab.com:git-upload-pack 'example/target.git'") exec git-upload-pack "$FIXTURE_ROOT/target";;
 "git@gitlab.com:git-receive-pack 'example/target.git'") exec git-receive-pack "$FIXTURE_ROOT/target";;
 *) exit 1;;
esac
`, 0700)
	t.Setenv("GIT_SSH_COMMAND", shim)
	git := func(at string, args ...string) string {
		t.Helper()
		c := exec.Command("git", append([]string{"-C", at}, args...)...)
		o, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, o)
		}
		return strings.TrimSpace(string(o))
	}
	src, dst := filepath.Join(dir, "source"), filepath.Join(dir, "target")
	git(dir, "init", "--bare", "--initial-branch=upstream", src)
	git(dir, "init", "--bare", "--initial-branch=main", dst)
	git(dir, "init", "-b", "local")
	commit := func(msg string) string {
		git(dir, "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-m", msg)
		return git(dir, "rev-parse", "HEAD")
	}
	a := commit("base")
	git(dir, "push", dst, a+":refs/heads/main")
	b := commit("first incoming")
	git(dir, "push", src, b+":refs/heads/upstream")
	config := filepath.Join(dir, "config.yaml")
	write(config, `repos:
- id: sample
  canonical: {provider: gitlab, path: example/target, transport: ssh}
  mirrors:
    - {provider: github, path: example/other, transport: ssh}
    - {provider: github, path: example/source, transport: ssh}
`, 0600)
	artifact := filepath.Join(dir, "review.json")
	plan := func(want status.State) promotion.Plan {
		t.Helper()
		var out bytes.Buffer
		err := fromMirror("plan-from-mirror", []string{"-f", config, "--repo", "sample", "--from", "github:example/source"}, &out)
		if (err != nil) != (want == status.StateDiverged) {
			t.Fatalf("plan: %v", err)
		}
		var p promotion.Plan
		if err := json.Unmarshal(out.Bytes(), &p); err != nil {
			t.Fatal(err)
		}
		if p.State != want {
			t.Fatalf("mirror state %s, want %s", p.State, want)
		}
		write(artifact, out.String(), 0600)
		return p
	}
	apply := func(extra ...string) error {
		return fromMirror("apply-from-mirror", append([]string{"-f", config, "--plan-file", artifact}, extra...), new(bytes.Buffer))
	}
	p := plan(status.StateAhead)
	if len(p.Incoming) != 1 || p.Incoming[0] != b || p.Source.Branch != "upstream" || p.Target.Branch != "main" {
		t.Fatalf("wrong plan: %+v", p)
	}
	if err := apply("--dry-run"); err != nil {
		t.Fatal(err)
	}
	if err := apply("--force"); err == nil {
		t.Fatal("accepted force")
	}
	c := commit("second incoming")
	git(dir, "push", src, c+":refs/heads/upstream")
	if err := apply(); err == nil {
		t.Fatal("accepted stale source")
	}
	plan(status.StateAhead)
	git(dir, "push", dst, b+":refs/heads/main")
	if err := apply(); err == nil {
		t.Fatal("accepted stale target")
	}
	p = plan(status.StateAhead)
	p.Target.Identity = "gitlab:example/elsewhere"
	raw, _ := json.Marshal(p)
	write(artifact, string(raw), 0600)
	if err := apply(); err == nil {
		t.Fatal("accepted retargeted plan")
	}
	plan(status.StateAhead)
	if git(dst, "rev-parse", "HEAD") != b {
		t.Fatal("unexpected target mutation")
	}
	if err := apply(); err != nil {
		t.Fatal(err)
	}
	if git(dst, "rev-parse", "HEAD") != c || git(src, "rev-parse", "HEAD") != c {
		t.Fatal("unexpected tips after apply")
	}
	for _, phase := range []string{"intent", "result"} {
		files, err := filepath.Glob(filepath.Join(dir, ".repora", "journal", "promotion-*--"+phase+".json"))
		if err != nil || len(files) != 1 {
			t.Fatalf("missing %s journal: %v", phase, files)
		}
	}
	if err := apply(); err == nil {
		t.Fatal("accepted stale replay")
	}
	plan(status.StateEqual)
	if err := apply(); err == nil {
		t.Fatal("accepted equal mirror")
	}
	next := commit("canonical only")
	git(dir, "push", dst, next+":refs/heads/main")
	plan(status.StateBehind)
	if err := apply(); err == nil {
		t.Fatal("accepted behind mirror")
	}
	git(dir, "checkout", "--detach", c)
	fork := commit("independent mirror change")
	git(dir, "push", src, fork+":refs/heads/upstream")
	plan(status.StateDiverged)
	if err := apply(); err == nil {
		t.Fatal("accepted diverged mirror")
	}
	if git(dst, "rev-parse", "HEAD") != next {
		t.Fatal("rewrote canonical")
	}
}
