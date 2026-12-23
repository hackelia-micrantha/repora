package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolatedRemoteRepo(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_COUNT", "0")
	t.Setenv("GIT_CONFIG_PARAMETERS", "")
	path := filepath.Join(t.TempDir(), "cache.git")
	if err := run("", "init", "--bare", path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestConfigureRemoteVerifiesEffectiveDestinations(t *testing.T) {
	const old = "https://github.com/example/repo.git"
	const expected = "git@github.com:example/repo.git"
	for _, tc := range []struct {
		name string
		key  string
		val  string
		want string
	}{
		{name: "clean transport change"},
		{name: "matching push URL", key: "remote.mirror.pushurl", val: expected},
		{name: "stale push URL", key: "remote.mirror.pushurl", val: old, want: "effective remote push destination"},
		{name: "push URL with trailing CR", key: "remote.mirror.pushurl", val: expected + "\r", want: "effective remote push destination"},
		{name: "extra fetch URL", key: "remote.mirror.url", val: "https://elsewhere.invalid/repo.git", want: "remote set-url"},
		{name: "fetch rewrite", key: "url.https://elsewhere.invalid/.insteadOf", val: "git@github.com:", want: "effective remote fetch destination"},
		{name: "push rewrite", key: "url.https://elsewhere.invalid/.pushInsteadOf", val: "git@github.com:", want: "effective remote push destination"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := isolatedRemoteRepo(t)
			client := Client{}
			if err := client.ConfigureRemote(path, "mirror", old); err != nil {
				t.Fatal(err)
			}
			if tc.key != "" {
				if err := run(path, "config", "--add", tc.key, tc.val); err != nil {
					t.Fatal(err)
				}
			}
			err := client.ConfigureRemote(path, "mirror", expected)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("ConfigureRemote error = %v, want %q", err, tc.want)
			} else if strings.Contains(err.Error(), "elsewhere.invalid") || strings.Contains(err.Error(), old) {
				t.Fatalf("unexpected URL reflected in diagnostic: %v", err)
			}
		})
	}
}

func TestPushRejectsDestinationDriftBeforeGitPush(t *testing.T) {
	const expected = "git@github.com:example/repo.git"
	const unexpected = "https://user:synthetic-secret@elsewhere.invalid/repo.git"
	for _, mode := range []string{"branch", "lease", "mirror"} {
		t.Run(mode, func(t *testing.T) {
			path := isolatedRemoteRepo(t)
			client := Client{}
			if err := client.ConfigureRemote(path, "mirror", expected); err != nil {
				t.Fatal(err)
			}
			// Matching first entry is insufficient; Git can push to both URLs.
			for _, url := range []string{expected, unexpected} {
				if err := run(path, "config", "--add", "remote.mirror.pushurl", url); err != nil {
					t.Fatal(err)
				}
			}
			var err error
			switch mode {
			case "branch":
				err = client.PushBranch(path, "mirror", strings.Repeat("1", 40), "main", strings.Repeat("2", 40))
			case "lease":
				err = client.ForcePushBranchWithLease(path, "mirror", "refs/heads/main", "main", strings.Repeat("0", 40))
			case "mirror":
				err = client.PushMirror(path, "mirror")
			}
			if err == nil || !strings.Contains(err.Error(), "effective remote push destination") {
				t.Fatalf("push error = %v, want destination rejection", err)
			}
			if strings.Contains(err.Error(), "synthetic-secret") || strings.Contains(err.Error(), "elsewhere.invalid") {
				t.Fatalf("unexpected URL reflected in diagnostic: %v", err)
			}
		})
	}
}

func TestEnsureMirrorRejectsCloneURLRewrite(t *testing.T) {
	isolatedRemoteRepo(t)
	root := t.TempDir()
	cache := filepath.Join(root, "cache.git")
	// The rewrite is applied by Git before transport selection; no network
	// operation should occur when it changes the declared URL.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.https://elsewhere.invalid/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "git@github.com:")
	err := (Client{}).EnsureMirror(cache, "git@github.com:example/repo.git")
	if err == nil || !strings.Contains(err.Error(), "effective clone destination") {
		t.Fatalf("EnsureMirror error = %v, want destination rejection", err)
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("clone created cache: %v", err)
	}
}
