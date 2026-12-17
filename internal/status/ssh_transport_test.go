package status

import (
	"testing"

	"repoctl/internal/config"
)

func TestCheckAllExplicitSSHAndHTTPS(t *testing.T) {
	git := &fakeGitClient{revListOutput: "0\t0\n", revParseShort: "abc123"}
	repo := config.Repo{
		ID:        "fixture",
		Canonical: config.Endpoint{Provider: "gitlab", Path: "org/sub/repo", Transport: "ssh"},
		Mirrors: []config.Endpoint{
			{Provider: "github", Path: "org/repo", Transport: "ssh"},
			{Provider: "bitbucket", Path: "workspace/repo"},
		},
		Mode: "mirror",
	}
	if _, err := CheckAll(repo, git); err != nil {
		t.Fatal(err)
	}
	if got := git.ensureMirrorCalls[0].url; got != "git@gitlab.com:org/sub/repo.git" {
		t.Fatalf("canonical URL = %q", got)
	}
	for i, want := range []string{"git@gitlab.com:org/sub/repo.git", "git@github.com:org/repo.git", "https://bitbucket.org/workspace/repo.git"} {
		if got := git.configureRemoteCalls[i].url; got != want {
			t.Errorf("remote %d URL = %q, want %q", i, got, want)
		}
	}
}
