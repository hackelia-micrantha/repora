package git

import (
	"strings"
	"testing"
)

func TestPushBranchRequiresExactFastForward(t *testing.T) {
	t.Setenv("GIT_ALLOW_PROTOCOL", "file")
	t.Setenv("GIT_AUTHOR_NAME", "fixture")
	t.Setenv("GIT_AUTHOR_EMAIL", "fixture@example.invalid")
	t.Setenv("GIT_COMMITTER_NAME", "fixture")
	t.Setenv("GIT_COMMITTER_EMAIL", "fixture@example.invalid")
	cache, target := isolatedRemoteRepo(t), isolatedRemoteRepo(t)
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := output(dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	git(cache, "remote", "add", "mirror", target)
	tree := git(cache, "write-tree")
	a := git(cache, "commit-tree", tree, "-m", "A")
	b := git(cache, "commit-tree", tree, "-p", a, "-m", "B")
	c := git(cache, "commit-tree", tree, "-p", b, "-m", "C")
	other := git(cache, "commit-tree", tree, "-p", a, "-m", "other")
	git(cache, "push", "mirror", b+":refs/heads/main")
	client := Client{}
	for _, tc := range []struct{ name, old, next string }{
		{"compatible drift", a, c}, {"already reached", a, b}, {"rewind", b, a}, {"diverged", b, other}, {"equal", b, b},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := client.PushBranch(cache, "mirror", tc.next, "main", tc.old); err == nil {
				t.Fatal("unexpected success")
			}
			if got := git(target, "rev-parse", "refs/heads/main"); got != b {
				t.Fatalf("target changed to %s", got)
			}
		})
	}
	// A local replacement must not turn a divergent update into a permitted one.
	git(cache, "replace", other, c)
	if err := client.PushBranch(cache, "mirror", other, "main", b); err == nil {
		t.Fatal("accepted synthetic ancestry")
	}
	git(cache, "update-ref", "refs/remotes/canonical/main", other)
	// A tag named after the reviewed OID must not redirect the push.
	git(cache, "update-ref", "refs/tags/"+c, other)
	if err := client.PushBranch(cache, "mirror", c, "main", b); err != nil {
		t.Fatal(err)
	}
	if got := git(target, "rev-parse", "refs/heads/main"); got != c {
		t.Fatalf("target = %s, want %s", got, c)
	}
}
