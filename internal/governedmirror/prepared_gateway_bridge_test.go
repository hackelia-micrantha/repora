package governedmirror

import "testing"

// Cross-owner synthetic bridge: reuse the exact reviewed preparation fixture.
// The Gateway corpus independently validates the external and prepared hashes;
// Anthesis verifies the projected policy bytes. No transport or authorization.
func TestPreparedEffectGatewayBridge(t *testing.T) {
	raw, review, req, inv, h := preparationFixture(t)
	if review.RawPlanDigest != "sha256:4ec305c17ac56452143610df8dde77b8bc407e3fc9e335aecd40e9ab0e877cf2" {
		t.Fatal("bridge raw plan digest mismatch")
	}
	req.ExternalDigest = "sha256:38de2bff2a5d436242d50431d0064f13e88d63d23a38012e119516e3141df703"
	p, err := PrepareReviewedEffect(raw, review, req, inv, h)
	if err != nil {
		t.Fatal(err)
	}
	if p.Digest() != "sha256:10d1d4ef3d34d9ae794e72ff3e08625d6e14ac6b7ee2b791240e64b564b294ee" || p.CanonicalJSON() != `{"action":"strict-fast-forward","actor":"urn:user:1","authority_ref":"urn:policy:1","caller":"urn:service:1","credential_scope":"scope:v1","delegation_digest":"sha256:2222222222222222222222222222222222222222222222222222222222222222","external_request_digest":"sha256:38de2bff2a5d436242d50431d0064f13e88d63d23a38012e119516e3141df703","inventory_revision":"i1","new_oid":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","old_oid":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","options":"pinned-lease-only/v1","raw_plan_digest":"sha256:4ec305c17ac56452143610df8dde77b8bc407e3fc9e335aecd40e9ab0e877cf2","repository_uid":"repo.sample","request_id":"r1","review_ref":"urn:review:1","schema":"repora.prepared/v1","source":{"instance_ref":"urn:gitlab:1","path":"team/repo","provider":"gitlab","ref":"refs/heads/main"},"target":{"instance_ref":"urn:github:1","path":"team/repo","provider":"github","ref":"refs/heads/main"},"target_ref":"urn:target:repo"}` {
		t.Fatal("bridge preparation mismatch")
	}
}
