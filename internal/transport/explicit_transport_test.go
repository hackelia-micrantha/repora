package transport

import (
	"testing"

	"repoctl/internal/config"
)

func TestExplicitTransportOverride(t *testing.T) {
	for _, tc := range []struct {
		provider, path, selected string
		fallback                 Kind
		want                     string
	}{
		{"gitlab", "org/sub/repo", "ssh", HTTPS, "git@gitlab.com:org/sub/repo.git"},
		{"github", "org/repo", "ssh", HTTPS, "git@github.com:org/repo.git"},
		{"github", "org/repo", "https", SSH, "https://github.com/org/repo.git"},
		{"github", "org/repo", "", HTTPS, "https://github.com/org/repo.git"},
		{"bitbucket", "org/repo", "ssh", HTTPS, ""},
		{"github", "org/repo;echo", "ssh", HTTPS, ""},
		{"gitlab", "org/../repo", "ssh", HTTPS, ""},
		{"gitlab", "org/repo?query", "", SSH, ""},
	} {
		got, err := DefaultResolver(tc.fallback).Resolve(config.Endpoint{Provider: tc.provider, Path: tc.path, Transport: tc.selected})
		if tc.want == "" {
			if err == nil {
				t.Errorf("invalid endpoint accepted: %#v", tc)
			}
		} else if err != nil || got.URL != tc.want {
			t.Errorf("Resolve(%#v) = %#v, %v", tc, got, err)
		}
	}
}
