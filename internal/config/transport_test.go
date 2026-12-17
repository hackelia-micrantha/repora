package config

import "testing"

func TestExplicitTransportValidation(t *testing.T) {
	for _, tc := range []struct {
		e  Endpoint
		ok bool
	}{
		{Endpoint{Provider: "gitlab", Path: "org/sub/repo", Transport: "ssh"}, true},
		{Endpoint{Provider: "github", Path: "org/repo", Transport: "https"}, true},
		{Endpoint{Provider: "github", URL: "git@github.com:org/repo.git"}, true},
		{Endpoint{Provider: "github", URL: "git@github.com:org/repo.git", Transport: "ssh"}, false},
		{Endpoint{Provider: "github", Path: "org/repo", Transport: "git"}, false},
		{Endpoint{Provider: "bitbucket", Path: "org/repo", Transport: "ssh"}, false},
		{Endpoint{Provider: "gitlab", Path: "org/../repo", Transport: "ssh"}, false},
		{Endpoint{Provider: "gitlab", Path: "org/repo;echo", Transport: "ssh"}, false},
		{Endpoint{Provider: "gitlab", Path: "org/repo\nname", Transport: "ssh"}, false},
	} {
		if err := validateEndpoint(tc.e, "mirror", "fixture"); (err == nil) != tc.ok {
			t.Errorf("validateEndpoint(%#v) = %v, want success %v", tc.e, err, tc.ok)
		}
	}
}

func TestSSHConfigPreservesIdentity(t *testing.T) {
	data := []byte("repos:\n  - id: fixture\n    canonical:\n      provider: gitlab\n      path: org/repo\n      transport: ssh\n    mirrors:\n      - provider: github\n        path: org/repo\n    mode: mirror\n")
	spec, err := parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := validate(spec); err != nil {
		t.Fatal(err)
	}
	e := spec.Repos[0].Canonical
	if e.Transport != "ssh" {
		t.Fatalf("transport = %q", e.Transport)
	}
	id, err := e.TargetID()
	if err != nil || id != "gitlab:org/repo" {
		t.Fatalf("target id = %q, err = %v", id, err)
	}
}
