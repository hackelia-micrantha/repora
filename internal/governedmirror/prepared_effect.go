package governedmirror

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	PreparationCapability = "repository.mirror.reconcile"
	PreparationSchema     = "repora.prepared/v1"
)

var (
	preparedHash = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	preparedOID  = regexp.MustCompile(`^[0-9a-f]{40}$`)
	preparedID   = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	requestID    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	preparedRef  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:[A-Za-z0-9][A-Za-z0-9._:/-]{0,255}$`)
)

// PreparationRequest must be supplied by the trusted Gateway adapter after
// validating the exact profile envelope, reservation and actor context,
// including its domain-separated digest over the supplied request fields.
// This package cannot authenticate those facts or authorize any effect.
type PreparationRequest struct {
	Capability, RequestID, ExternalDigest, ReviewRef, RawPlanDigest, TargetRef string
	Caller, Actor, DelegationDigest, AuthorityRef                              string
	SchemaVersion                                                              int
	DestructiveIntent                                                          bool
}

// ReviewRecord is retrieved independently from service custody, not from a
// caller path or request payload. Exact bytes are supplied separately. The
// retained inventory must be the immutable snapshot reviewed with the plan.
type ReviewRecord struct {
	Ref, RawPlanDigest string
	Inventory          RegisteredInventory
}

// RegisteredEndpoint uses the exact short branch and remote alias recorded
// in the trusted inventory, not a URL or Git command.
type RegisteredEndpoint struct {
	Provider, InstanceRef, Path, Remote, Branch string
}

type RegisteredInventory struct {
	Revision, RepositoryUID, RepositoryID, TargetRef, CredentialScope string
	Source, Target                                                    RegisteredEndpoint
}

// HistoryEvidence is the result of a trusted read-only observer that verified
// both endpoints, heads and ancestry for this exact inventory revision. The
// future adapter must establish its provenance; this value alone is not proof
// of authentication, freshness, or permission to commit.
type HistoryEvidence struct {
	Inventory      RegisteredInventory
	OldOID, NewOID string
	StrictAncestor bool
}

// PreparedEffect is immutable, non-authorizing evidence. Its zero value is
// not a valid preparation; consumers must require successful error-free preparation.
type PreparedEffect struct {
	canonical string
	digest    string
}

func (p PreparedEffect) CanonicalJSON() string { return p.canonical }
func (p PreparedEffect) Digest() string        { return p.digest }

// PrepareReviewedEffect has no transport, policy evaluator, mutable remote,
// clock, or Git executor. The immutable string comes from trusted custody;
// all facts are value types, and nothing mutable escapes this function.
func PrepareReviewedEffect(raw string, review ReviewRecord, request PreparationRequest, inventory RegisteredInventory, history HistoryEvidence) (PreparedEffect, error) {
	if len(raw) == 0 || len(raw) > MaxArtifactBytes || request.Capability != PreparationCapability ||
		request.SchemaVersion != 1 || request.DestructiveIntent {
		return PreparedEffect{}, errors.New("unsupported preparation input")
	}
	b := []byte(raw)
	artifact, err := parseReviewedArtifact(b, false)
	if err != nil {
		// The generic parser may include untrusted strings in its errors.
		return PreparedEffect{}, errors.New("invalid reviewed artifact")
	}
	rawDigest := digestPreparation(b)
	if !validPreparedRef(review.Ref) || !preparedHash.MatchString(review.RawPlanDigest) ||
		review.Ref != request.ReviewRef || review.RawPlanDigest != request.RawPlanDigest || rawDigest != review.RawPlanDigest {
		return PreparedEffect{}, errors.New("review binding mismatch")
	}
	if !requestID.MatchString(request.RequestID) || !preparedHash.MatchString(request.ExternalDigest) ||
		!preparedHash.MatchString(request.DelegationDigest) || !validPreparedRef(request.Caller) ||
		!validPreparedRef(request.Actor) || !validPreparedRef(request.AuthorityRef) ||
		len(request.TargetRef) > 256 || !validPreparedRef(request.TargetRef) {
		return PreparedEffect{}, errors.New("invalid trusted request context")
	}
	repo := artifact.Repositories[0]
	action := repo.Actions[0]
	if action.Force || !canonicalIdentifier(repo.UID) || !canonicalIdentifier(repo.ID) ||
		!asciiReason(action.Reason) || !canonicalOID(action.Diff.Observed) ||
		!canonicalOID(action.Diff.Desired) || action.Diff.Observed == action.Diff.Desired {
		return PreparedEffect{}, errors.New("ineligible reviewed action")
	}
	if !printable(inventory.Revision) || !printable(inventory.CredentialScope) ||
		inventory.RepositoryUID != repo.UID || inventory.RepositoryID != repo.ID ||
		inventory.TargetRef != request.TargetRef || review.Inventory != inventory || !validEndpoint(inventory.Source, "gitlab") ||
		!validEndpoint(inventory.Target, "github") {
		return PreparedEffect{}, errors.New("invalid registered inventory")
	}
	s, d := inventory.Source, inventory.Target
	if action.Source.Provider != s.Provider || action.Source.Path != s.Path || action.Source.Remote != s.Remote ||
		action.Source.Branch != s.Branch || action.Target.Provider != d.Provider || action.Target.Path != d.Path ||
		action.Target.Remote != d.Remote || action.Target.Branch != d.Branch {
		return PreparedEffect{}, errors.New("reviewed endpoint mismatch")
	}
	if history.Inventory != inventory || history.OldOID != action.Diff.Observed ||
		history.NewOID != action.Diff.Desired || !history.StrictAncestor {
		return PreparedEffect{}, errors.New("history evidence mismatch or non-fast-forward")
	}
	endpoint := func(ep RegisteredEndpoint) map[string]string {
		return map[string]string{"provider": ep.Provider, "instance_ref": ep.InstanceRef, "path": ep.Path, "ref": "refs/heads/" + ep.Branch}
	}
	// The profile uses printable ASCII values and ASCII keys only. Ordered
	// map encoding with HTML escaping disabled is equivalent to the shared
	// canonical JSON representation for this restricted value domain.
	manifest := map[string]any{
		"schema": PreparationSchema, "request_id": request.RequestID,
		"external_request_digest": request.ExternalDigest, "review_ref": review.Ref,
		"raw_plan_digest": rawDigest, "caller": request.Caller, "actor": request.Actor,
		"delegation_digest": request.DelegationDigest, "authority_ref": request.AuthorityRef,
		"inventory_revision": inventory.Revision, "repository_uid": repo.UID,
		"target_ref": request.TargetRef, "source": endpoint(s), "target": endpoint(d),
		"old_oid": action.Diff.Observed, "new_oid": action.Diff.Desired,
		"action": "strict-fast-forward", "options": "pinned-lease-only/v1",
		"credential_scope": inventory.CredentialScope,
	}
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(manifest); err != nil {
		return PreparedEffect{}, errors.New("cannot encode prepared effect")
	}
	canonical := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	return PreparedEffect{canonical: string(canonical), digest: digestPreparation(canonical)}, nil
}

func digestPreparation(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

func canonicalOID(s string) bool { return preparedOID.MatchString(s) && s != strings.Repeat("0", 40) }

func canonicalIdentifier(s string) bool { return len(s) <= 512 && preparedID.MatchString(s) }

func validPreparedRef(s string) bool { return printable(s) && preparedRef.MatchString(s) }

func printable(s string) bool {
	if len(s) == 0 || len(s) > 512 {
		return false
	}
	for _, c := range s {
		if c < 33 || c > 126 {
			return false
		}
	}
	return true
}

func asciiReason(s string) bool {
	if len(s) > 512 {
		return false
	}
	for _, c := range s {
		if c < 32 || c > 126 {
			return false
		}
	}
	return true
}

func validEndpoint(ep RegisteredEndpoint, provider string) bool {
	if ep.Provider != provider || !validPreparedRef(ep.InstanceRef) ||
		!canonicalIdentifier(ep.Remote) || !printable(ep.Path) || !printable(ep.Branch) ||
		strings.HasPrefix(ep.Branch, "refs/") {
		return false
	}
	parts := strings.Split(ep.Path, "/")
	if len(parts) < 2 || (provider == "github" && (len(parts) != 2 || len(ep.Path) > 256)) {
		return false
	}
	for _, part := range parts {
		if !canonicalIdentifier(part) || part == "." || part == ".." {
			return false
		}
	}
	if strings.Contains(ep.Branch, "..") || strings.HasSuffix(ep.Branch, ".") {
		return false
	}
	for _, part := range strings.Split(ep.Branch, "/") {
		if !canonicalIdentifier(part) || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return len("refs/heads/"+ep.Branch) <= 512
}
