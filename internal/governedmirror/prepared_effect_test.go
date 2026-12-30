package governedmirror

import (
	"strings"
	"testing"
)

func preparationFixture(t *testing.T) (string, ReviewRecord, PreparationRequest, RegisteredInventory, HistoryEvidence) {
	t.Helper()
	raw := string(samplePlan(t))
	review := ReviewRecord{Ref: "urn:review:1", RawPlanDigest: digestPreparation([]byte(raw))}
	req := PreparationRequest{
		Capability: PreparationCapability, SchemaVersion: 1, RequestID: "r1",
		ExternalDigest: "sha256:" + strings.Repeat("1", 64), ReviewRef: review.Ref, RawPlanDigest: review.RawPlanDigest,
		TargetRef: "urn:target:repo", Caller: "urn:service:1", Actor: "urn:user:1",
		DelegationDigest: "sha256:" + strings.Repeat("2", 64), AuthorityRef: "urn:policy:1",
	}
	inv := RegisteredInventory{
		Revision: "i1", RepositoryUID: "repo.sample", RepositoryID: "repo.sample",
		TargetRef: req.TargetRef, CredentialScope: "scope:v1",
		Source: RegisteredEndpoint{"gitlab", "urn:gitlab:1", "team/repo", "canonical", "main"},
		Target: RegisteredEndpoint{"github", "urn:github:1", "team/repo", "mirror", "main"},
	}
	review.Inventory = inv
	h := HistoryEvidence{Inventory: inv, OldOID: strings.Repeat("a", 40), NewOID: strings.Repeat("b", 40), StrictAncestor: true}
	return raw, review, req, inv, h
}

func TestPreparedEffectExactCanonical(t *testing.T) {
	raw, review, req, inv, h := preparationFixture(t)
	p, err := PrepareReviewedEffect(raw, review, req, inv, h)
	if err != nil {
		t.Fatal(err)
	}
	// Compare complete canonical bytes in independently specified field order.
	want := `{"action":"strict-fast-forward","actor":"urn:user:1","authority_ref":"urn:policy:1","caller":"urn:service:1","credential_scope":"scope:v1","delegation_digest":"` + req.DelegationDigest +
		`","external_request_digest":"` + req.ExternalDigest + `","inventory_revision":"i1","new_oid":"` + h.NewOID + `","old_oid":"` + h.OldOID +
		`","options":"pinned-lease-only/v1","raw_plan_digest":"` + review.RawPlanDigest + `","repository_uid":"repo.sample","request_id":"r1","review_ref":"urn:review:1","schema":"repora.prepared/v1","source":{"instance_ref":"urn:gitlab:1","path":"team/repo","provider":"gitlab","ref":"refs/heads/main"},"target":{"instance_ref":"urn:github:1","path":"team/repo","provider":"github","ref":"refs/heads/main"},"target_ref":"urn:target:repo"}`
	if p.CanonicalJSON() != want || p.Digest() != digestPreparation([]byte(want)) {
		t.Fatal("prepared canonical bytes or digest mismatch")
	}
	// Valid revised inventory changes the prepared identity, not the reviewed plan.
	inv.Revision = "i2"
	h.Inventory = inv
	if _, err := PrepareReviewedEffect(raw, review, req, inv, h); err == nil {
		t.Fatal("changed inventory accepted under retained review")
	}
	review.Inventory = inv
	review.Ref, req.ReviewRef = "urn:review:2", "urn:review:2"
	req.ExternalDigest = "sha256:" + strings.Repeat("3", 64)
	req.RequestID = "r2"
	req.DelegationDigest = "sha256:" + strings.Repeat("6", 64)
	q, err := PrepareReviewedEffect(raw, review, req, inv, h)
	if err != nil || q.Digest() == p.Digest() {
		t.Fatal("inventory revision did not bind preparation")
	}
	inv.CredentialScope = "scope:<>&"
	inv.Revision = "i3"
	h.Inventory, review.Inventory = inv, inv
	review.Ref, req.ReviewRef = "urn:review:3", "urn:review:3"
	req.ExternalDigest = "sha256:" + strings.Repeat("4", 64)
	req.RequestID = "r3"
	req.DelegationDigest = "sha256:" + strings.Repeat("7", 64)
	q2, err := PrepareReviewedEffect(raw, review, req, inv, h)
	if err != nil || q2.Digest() == q.Digest() || !strings.Contains(q2.CanonicalJSON(), `"credential_scope":"scope:<>&"`) {
		t.Fatal("scope or canonical ASCII encoding not bound")
	}
	// A newly reviewed formatting-only plan has a distinct identity as well.
	raw += "\n"
	review.RawPlanDigest = digestPreparation([]byte(raw))
	req.RawPlanDigest = review.RawPlanDigest
	review.Ref, req.ReviewRef = "urn:review:4", "urn:review:4"
	req.ExternalDigest = "sha256:" + strings.Repeat("5", 64)
	req.RequestID = "r4"
	req.DelegationDigest = "sha256:" + strings.Repeat("8", 64)
	q3, err := PrepareReviewedEffect(raw, review, req, inv, h)
	if err != nil || q3.Digest() == q2.Digest() {
		t.Fatal("exact reviewed plan digest not bound")
	}
}

func TestPreparedEffectRejectsContextDrift(t *testing.T) {
	cases := map[string]func(*PreparationRequest, *ReviewRecord, *RegisteredInventory, *HistoryEvidence){
		"provisional alias": func(r *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, _ *HistoryEvidence) {
			r.Capability = "repora.mirror.fast-forward"
		},
		"wrong schema": func(r *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, _ *HistoryEvidence) {
			r.SchemaVersion = 2
		},
		"destructive intent": func(r *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, _ *HistoryEvidence) {
			r.DestructiveIntent = true
		},
		"review ref": func(r *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, _ *HistoryEvidence) {
			r.ReviewRef = "urn:review:2"
		},
		"raw digest": func(r *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, _ *HistoryEvidence) {
			r.RawPlanDigest = r.ExternalDigest
		},
		"custody digest": func(r *PreparationRequest, v *ReviewRecord, _ *RegisteredInventory, _ *HistoryEvidence) {
			v.RawPlanDigest = r.ExternalDigest
		},
		"invalid actor": func(r *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, _ *HistoryEvidence) {
			r.Actor = "admin"
		},
		"missing delegation": func(r *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, _ *HistoryEvidence) {
			r.DelegationDigest = ""
		},
		"wrong target ref": func(r *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, _ *HistoryEvidence) {
			r.TargetRef = "urn:target:other"
		},
		"inventory revision": func(_ *PreparationRequest, _ *ReviewRecord, i *RegisteredInventory, _ *HistoryEvidence) {
			i.Revision = "i2"
		},
		"wrong path": func(_ *PreparationRequest, _ *ReviewRecord, i *RegisteredInventory, h *HistoryEvidence) {
			i.Target.Path = "team/other"
			h.Inventory = *i
		},
		"wrong branch": func(_ *PreparationRequest, _ *ReviewRecord, i *RegisteredInventory, h *HistoryEvidence) {
			i.Source.Branch = "other"
			h.Inventory = *i
		},
		"wrong alias": func(_ *PreparationRequest, _ *ReviewRecord, i *RegisteredInventory, h *HistoryEvidence) {
			i.Target.Remote = "other"
			h.Inventory = *i
		},
		"coordinated instance drift": func(_ *PreparationRequest, _ *ReviewRecord, i *RegisteredInventory, h *HistoryEvidence) {
			i.Target.InstanceRef = "urn:github:2"
			h.Inventory = *i
		},
		"coordinated scope drift": func(_ *PreparationRequest, _ *ReviewRecord, i *RegisteredInventory, h *HistoryEvidence) {
			i.CredentialScope = "scope:v2"
			h.Inventory = *i
		},
		"oversized actor ref": func(r *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, _ *HistoryEvidence) {
			r.Actor = strings.Repeat("a", 512) + ":x"
		},
		"wrong instance": func(_ *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, h *HistoryEvidence) {
			h.Inventory.Target.InstanceRef = "urn:github:2"
		},
		"old oid drift": func(_ *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, h *HistoryEvidence) {
			h.OldOID = strings.Repeat("c", 40)
		},
		"new oid drift": func(_ *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, h *HistoryEvidence) {
			h.NewOID = strings.Repeat("c", 40)
		},
		"no ancestry": func(_ *PreparationRequest, _ *ReviewRecord, _ *RegisteredInventory, h *HistoryEvidence) {
			h.StrictAncestor = false
		},
		"missing scope": func(_ *PreparationRequest, _ *ReviewRecord, i *RegisteredInventory, _ *HistoryEvidence) {
			i.CredentialScope = ""
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			raw, review, req, inv, h := preparationFixture(t)
			change(&req, &review, &inv, &h)
			p, err := PrepareReviewedEffect(raw, review, req, inv, h)
			if err == nil || p != (PreparedEffect{}) {
				t.Fatal("invalid preparation returned evidence")
			}
		})
	}
}

func TestPreparedEffectRejectsReviewedAmbiguity(t *testing.T) {
	raw, review, req, inv, h := preparationFixture(t)
	for name, changed := range map[string]string{
		"force":            strings.Replace(raw, `"force": false`, `"force": true`, 1),
		"uppercase oid":    strings.Replace(raw, h.OldOID, strings.ToUpper(h.OldOID), 1),
		"zero oid":         strings.Replace(raw, h.OldOID, strings.Repeat("0", 40), 1),
		"equal oid":        strings.Replace(raw, h.OldOID, h.NewOID, 1),
		"64 hex":           strings.Replace(raw, h.OldOID, strings.Repeat("a", 64), 1),
		"trimmed oid":      strings.Replace(raw, h.OldOID, " "+h.OldOID, 1),
		"trimmed provider": strings.Replace(raw, `"gitlab"`, `" gitlab"`, 1),
		"wrong direction":  strings.Replace(raw, `"gitlab"`, `"github"`, 1),
		"surrogate":        strings.Replace(raw, `"behind"`, `"\ud800"`, 1),
		"qualified branch": strings.Replace(raw, `"main"`, `"refs/heads/main"`, 1),
		"duplicate force":  strings.Replace(raw, `"force": false`, `"force": false, "force": false`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if changed == raw {
				t.Fatal("invalid fixture mutation")
			}
			v, r, i, evidence := review, req, inv, h
			// Coordinate the synthetic evidence with the invalid input so
			// rejection cannot be explained solely by an old evidence mismatch.
			switch name {
			case "uppercase oid":
				evidence.OldOID = strings.ToUpper(h.OldOID)
			case "zero oid":
				evidence.OldOID = strings.Repeat("0", 40)
			case "equal oid":
				evidence.OldOID = h.NewOID
			case "64 hex":
				evidence.OldOID = strings.Repeat("a", 64)
			case "trimmed oid":
				evidence.OldOID = " " + h.OldOID
			case "trimmed provider":
				i.Source.Provider = " gitlab"
			case "wrong direction":
				i.Source.Provider = "github"
			case "qualified branch":
				i.Source.Branch = "refs/heads/main"
			}
			v.Inventory, evidence.Inventory = i, i
			v.RawPlanDigest = digestPreparation([]byte(changed))
			r.RawPlanDigest = v.RawPlanDigest
			p, err := PrepareReviewedEffect(changed, v, r, i, evidence)
			if err == nil || p != (PreparedEffect{}) {
				t.Fatal("malformed exact reviewed artifact accepted")
			}
		})
	}
	if _, err := PrepareReviewedEffect(raw+"\n", review, req, inv, h); err == nil {
		t.Fatal("mutated bytes accepted under old digest")
	}
}
