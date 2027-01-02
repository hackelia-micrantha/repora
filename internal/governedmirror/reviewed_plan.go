// Package governedmirror performs bounded, read-only validation of a reviewed
// mirror plan before any future Gateway or Anthesis integration. It grants no
// authorization and cannot execute Git.
package governedmirror

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"repoctl/internal/planartifact"
	"repoctl/internal/reviewjson"
)

const (
	// MaxArtifactBytes bounds parsing of caller-supplied reviewed plan bytes.
	MaxArtifactBytes = 4 << 20
	maxJSONDepth     = reviewjson.MaxDepth
)

// ReviewedPlan exposes only non-authorizing metadata from the validated
// bytes. Deliberately do not expose a mutable parsed action alongside the
// digest: changing a parsed action without changing the digest would break
// the reviewed-bytes-to-effect binding required by any future effector.
type ReviewedPlan struct {
	Digest        string
	RequiresForce bool
}

// ParseReviewedPlan is a transport-neutral, non-authorizing preparation
// boundary. The initial governed pilot is deliberately restricted to exactly
// one repository and one action. Multi-target/multi-repository authority must
// be introduced only under a separately reviewed effect-time freshness design.
//
// destructiveIntent is an additional caller intent signal, never a substitute
// for the reviewed plan's force flag or the existing executor's --force and
// force-with-lease checks.
func ParseReviewedPlan(data []byte, destructiveIntent bool) (ReviewedPlan, error) {
	artifact, err := parseReviewedArtifact(data, destructiveIntent)
	if err != nil {
		return ReviewedPlan{}, err
	}

	digest := sha256.Sum256(data)
	return ReviewedPlan{Digest: hex.EncodeToString(digest[:]), RequiresForce: artifact.Repositories[0].Actions[0].Force}, nil
}

// parseReviewedArtifact is private so parsed action fields cannot escape the
// exact-byte validation boundary independently of their digest.
func parseReviewedArtifact(data []byte, destructiveIntent bool) (planartifact.Artifact, error) {
	if len(data) == 0 || len(data) > MaxArtifactBytes {
		return planartifact.Artifact{}, fmt.Errorf("reviewed plan size must be between 1 and %d bytes", MaxArtifactBytes)
	}
	if err := reviewjson.Validate(data, canonicalKey, checkActionKeys); err != nil {
		return planartifact.Artifact{}, err
	}
	artifact, err := planartifact.Parse(data)
	if err != nil {
		return planartifact.Artifact{}, fmt.Errorf("reviewed plan: %w", err)
	}
	if artifact.Version != planartifact.Version {
		return planartifact.Artifact{}, fmt.Errorf("governed preparation requires v2 plan artifact")
	}
	if len(artifact.Repositories) != 1 || len(artifact.Repositories[0].Actions) != 1 {
		return planartifact.Artifact{}, fmt.Errorf("governed preparation requires exactly one repository and one mirror action")
	}
	if artifact.Repositories[0].Actions[0].Force && !destructiveIntent {
		return planartifact.Artifact{}, fmt.Errorf("reviewed forced action requires separate explicit destructive intent")
	}

	return artifact, nil
}

func canonicalKey(key string) bool {
	for _, r := range key {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}
func checkActionKeys(seen map[string]struct{}) error {
	// Only actions have a type. Both fields have valid zero values,
	// so the typed decoder cannot distinguish omission from presence.
	if _, action := seen["type"]; action {
		_, force := seen["force"]
		_, reason := seen["reason"]
		if !force || !reason {
			return fmt.Errorf("reviewed action requires force and reason")
		}
	}
	return nil
}
