package git

import (
	"fmt"
	"regexp"
	"strings"
)

type Head struct {
	Branch string `json:"branch"`
	OID    string `json:"oid"`
}

var fullOID = regexp.MustCompile("^(?:[0-9a-f]{40}|[0-9a-f]{64})$")

// InitObservation creates an isolated bare repository. Observations from
// concurrent plans cannot retarget each other's remote names or fetched refs.
func (Client) InitObservation(dir string) error {
	return run(dir, "init", "--bare", "--template=")
}

func (Client) AdvertisedHead(dir, remote string) (Head, error) {
	out, err := output(dir, "ls-remote", "--symref", "--exit-code", "--", remote, "HEAD")
	if err != nil {
		return Head{}, err
	}
	var h Head
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		value, ok := strings.CutSuffix(line, "\tHEAD")
		if !ok {
			return Head{}, fmt.Errorf("unexpected HEAD advertisement from %s", remote)
		}
		if branch, ok := strings.CutPrefix(value, "ref: refs/heads/"); ok {
			h.Branch = branch
		} else {
			h.OID = value
		}
	}
	if h.Branch == "" || !fullOID.MatchString(h.OID) {
		return Head{}, fmt.Errorf("%s requires a default branch with a commit", remote)
	}
	if err := run(dir, "check-ref-format", "refs/heads/"+h.Branch); err != nil {
		return Head{}, err
	}
	return h, nil
}

func (c Client) FetchHead(dir, remote string, h Head) error {
	ref := "refs/repora/" + remote
	if err := run(dir, "fetch", "--no-tags", "--no-recurse-submodules", "--", remote, "refs/heads/"+h.Branch+":"+ref); err != nil {
		return err
	}
	oid, err := c.ResolveRevision(dir, ref+"^{commit}")
	if err != nil {
		return err
	}
	if oid != h.OID {
		return fmt.Errorf("%s moved during observation; plan again", remote)
	}
	return nil
}

func (Client) IncomingCommits(dir, base, tip string) ([]string, error) {
	out, err := output(dir, "--no-replace-objects", "rev-list", "--reverse", "--topo-order", base+".."+tip, "--")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}
