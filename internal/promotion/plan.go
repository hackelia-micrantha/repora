// Package promotion plans explicit default-branch fast-forwards into canonical.
package promotion

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"repoctl/internal/config"
	"repoctl/internal/git"
	"repoctl/internal/status"
	"repoctl/internal/transport"
)

const Kind = "repora.fast-forward-from-mirror"
const sourceRemote = "mirror"
const targetRemote = "canonical"

type Endpoint struct {
	Identity string `json:"identity"`
	git.Head
}

type Plan struct {
	Digest        string       `json:"planDigest,omitempty"`
	Kind          string       `json:"kind"`
	Version       int          `json:"version"`
	Repo          string       `json:"repo"`
	UID           string       `json:"uid"`
	Configuration string       `json:"configurationDigest"`
	Source        Endpoint     `json:"source"`
	Target        Endpoint     `json:"target"`
	State         status.State `json:"mirrorState"`
	Incoming      []string     `json:"incomingCommits"`
}

type Session struct {
	Dir string
	Git git.Client
}

func (s Session) observe(remote string, ep config.Endpoint) (Endpoint, error) {
	if ep.Path == "" {
		return Endpoint{}, fmt.Errorf("promotion requires configured provider/path endpoints")
	}
	r, err := transport.DefaultResolver(transport.HTTPS).Resolve(ep)
	if err != nil {
		return Endpoint{}, err
	}
	if err = s.Git.ConfigureRemote(s.Dir, remote, r.URL); err != nil {
		return Endpoint{}, err
	}
	h, err := s.Git.AdvertisedHead(s.Dir, remote)
	if err != nil {
		return Endpoint{}, err
	}
	if err = s.Git.FetchHead(s.Dir, remote, h); err != nil {
		return Endpoint{}, err
	}
	return Endpoint{r.Provider + ":" + r.Path, h}, nil
}

func (s Session) Observe(spec config.Spec, id, from string) (Plan, error) {
	for _, r := range spec.Repos {
		if r.ID != id {
			continue
		}
		for _, m := range r.Mirrors {
			if m.Path == "" || m.Provider+":"+strings.Trim(m.Path, "/") != from {
				continue
			}
			return s.plan(r, m)
		}
		return Plan{}, fmt.Errorf("source %q is not a configured provider/path mirror of %q", from, id)
	}
	return Plan{}, fmt.Errorf("unknown repository %q", id)
}

func (s Session) plan(r config.Repo, m config.Endpoint) (Plan, error) {
	target, err := s.observe(targetRemote, r.Canonical)
	if err != nil {
		return Plan{}, err
	}
	source, err := s.observe(sourceRemote, m)
	if err != nil {
		return Plan{}, err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Kind: Kind, Version: 1, Repo: r.ID, UID: r.DurableID(), Configuration: fmt.Sprintf("%x", sha256.Sum256(raw)), Source: source, Target: target, Incoming: []string{}}
	if source.Identity == target.Identity {
		return Plan{}, fmt.Errorf("source and target must be distinct endpoints")
	}
	count, err := s.Git.RevListLeftRightCount(s.Dir, target.OID, source.OID)
	if err != nil {
		return Plan{}, err
	}
	left, right, err := status.ParseRevListCount(count)
	if err != nil {
		return Plan{}, err
	}
	p.State = status.InterpretDivergence(left, right).State
	if p.State == status.StateAhead {
		p.Incoming, err = s.Git.IncomingCommits(s.Dir, target.OID, source.OID)
		if err != nil {
			return Plan{}, err
		}
	}
	encoded, err := json.Marshal(p)
	if err != nil {
		return Plan{}, err
	}
	p.Digest = fmt.Sprintf("%x", sha256.Sum256(encoded))
	return p, nil
}

func (p Plan) CheckReviewed(reviewed Plan) error {
	if !reflect.DeepEqual(p, reviewed) {
		return fmt.Errorf("stale or altered plan; review a new plan")
	}
	if p.State != status.StateAhead {
		return fmt.Errorf("only an AHEAD mirror can fast-forward canonical (observed %s)", p.State)
	}
	return nil
}

func (s Session) CheckHeads(p Plan) error {
	for _, endpoint := range []struct {
		name string
		head git.Head
	}{{targetRemote, p.Target.Head}, {sourceRemote, p.Source.Head}} {
		h, err := s.Git.AdvertisedHead(s.Dir, endpoint.name)
		if err != nil {
			return err
		}
		if h != endpoint.head {
			return fmt.Errorf("stale %s default branch; review a new plan", endpoint.name)
		}
	}
	return nil
}

// The caller must persist intent and check the reviewed plan before execution.
func (s Session) Execute(p Plan) error {
	if p.State != status.StateAhead {
		return fmt.Errorf("mirror is not ahead")
	}
	if err := s.CheckHeads(p); err != nil {
		return err
	}
	return s.Git.PushBranch(s.Dir, targetRemote, p.Source.OID, p.Target.Branch, p.Target.OID)
}
