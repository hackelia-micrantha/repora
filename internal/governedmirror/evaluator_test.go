package governedmirror

import (
	"bytes"
	"strings"

	"repoctl/internal/planartifact"
)

// Single-worker, single-operation model. Every transition is a pause point.
// All inputs are synthetic. Comparable values stand in for future versioned
// digests; this model defines neither a wire format nor a source of authority.
type submission struct {
	id, external, planRef                     string
	transport, actor, issuer, audience, nonce string
}

type inventory struct {
	revision, uid, id, sourceHost, targetHost, scope string
	source, target                                   planartifact.Ref
}

type observation struct {
	inventory         inventory
	tips              planartifact.RefDiff
	ancestor, current bool
}

type prepared struct {
	request      submission
	planDigest   string
	inventory    inventory
	old, desired string
}

type projection struct {
	effect         prepared
	policyRevision string
}

type verdict struct {
	subject projection
	outcome string
}

// One trusted record pins the exact reviewed artifact and authenticated
// delegation. Nonce consumption and request reservation are one assignment.
type evaluator struct {
	trusted                   submission
	review                    string
	live                      observation
	policy                    string
	reserved                  submission
	prior                     submission // retained nonce from another request
	state                     string
	effect                    prepared
	manifest                  projection
	claims, attempts          int
	operation, intent, result string
	sent                      attemptBinding
	evidence                  settlementEvidence
}

func (e *evaluator) submit(r submission) string {
	if r != e.trusted || r.id == "" || r.nonce == "" || !e.live.current {
		return "denied"
	}
	if e.reserved.id != "" {
		if r != e.reserved {
			return "denied"
		}
		return e.state
	}
	if r.issuer == e.prior.issuer && r.nonce == e.prior.nonce {
		return "denied"
	}
	e.reserved = r
	e.state = "received"
	return e.state
}

func (e *evaluator) prepare(raw []byte) {
	if e.state != "received" {
		return
	}
	e.state = "rejected"
	if len(raw) > MaxArtifactBytes {
		return
	}
	data := bytes.Clone(raw)
	meta, err := ParseReviewedPlan(data, true)
	if err != nil || meta.RequiresForce || meta.Digest != e.review {
		return
	}
	// Decode the same private snapshot after strict validation. No parsed
	// slices or caller bytes survive preparation.
	artifact, err := planartifact.Parse(data)
	if err != nil {
		return
	}
	repo := artifact.Repositories[0]
	a := repo.Actions[0]
	inv := e.live.inventory
	// A null Git OID denotes an absent ref even if observations agree.
	for _, oid := range []string{a.Diff.Observed, a.Diff.Desired} {
		if strings.Trim(oid, "0") == "" || strings.TrimSpace(oid) != oid || strings.ToLower(oid) != oid {
			return
		}
	}
	if len(a.Diff.Observed) != len(a.Diff.Desired) || repo.UID != inv.uid || repo.ID != inv.id || a.Source != inv.source || a.Target != inv.target ||
		a.Type != "PUSH_BRANCH" || a.Diff.Observed == a.Diff.Desired || a.Diff != e.live.tips ||
		!e.live.ancestor || !e.live.current {
		return
	}
	e.effect = prepared{e.reserved, meta.Digest, inv, a.Diff.Observed, a.Diff.Desired}
	e.state = "prepared"
}

func (e *evaluator) project() projection {
	p := e.effect
	p.inventory = e.live.inventory
	return projection{p, e.policy}
}

func (e *evaluator) fresh() bool {
	return e.effect.old == e.live.tips.Observed && e.freshExceptTarget()
}

func (e *evaluator) freshExceptTarget() bool {
	p := e.effect
	return e.live.current && e.live.ancestor && p.request == e.trusted && p.planDigest == e.review &&
		p.inventory == e.live.inventory && p.desired == e.live.tips.Desired
}

func (e *evaluator) evaluate(v verdict) {
	if e.state != "prepared" && e.state != "pending" {
		return
	}
	if !e.fresh() || v.subject != e.project() {
		e.state = "stale"
		return
	}
	switch v.outcome {
	case "allow":
		e.manifest = v.subject
		e.state = "authorized"
	case "pending":
		e.state = "pending"
	default:
		e.state = "denied"
	}
}

func (e *evaluator) claim() {
	if e.state != "authorized" {
		return
	}
	if !e.fresh() || e.manifest != e.project() {
		e.state = "stale"
		return
	}
	e.claims++
	e.operation = "op/" + e.reserved.id
	e.state = "claimed"
}

func (e *evaluator) recordIntent(persisted bool) {
	if e.state != "claimed" {
		return
	}
	if !persisted {
		e.state = "blocked"
		return
	}
	e.intent = e.operation + "/execution"
	e.state = "intent"
}

func (e *evaluator) finalCheck() {
	if e.state != "intent" {
		return
	}
	if !e.fresh() || e.manifest != e.project() {
		e.state = "blocked"
		return
	}
	e.state = "ready"
}

// Synthetic provider and readback records stand in for independently
// authenticated observations. The caller cannot supply either in production.
type attemptBinding struct {
	operation, intent string
	attempt           int
	manifest          projection
}

type providerReceipt struct {
	binding attemptBinding
	outcome string
}

type refReadback struct {
	binding attemptBinding
	host    string
	target  planartifact.Ref
	oid     string
}

type settlementEvidence struct {
	receipt  providerReceipt
	readback refReadback
}

func (e *evaluator) readTarget() refReadback {
	return refReadback{e.sent, e.live.inventory.targetHost, e.live.inventory.target, e.live.tips.Observed}
}

// The destination can race the last check. Crossing this point consumes
// the attempt even if no acknowledgement reaches the worker.
func (e *evaluator) send() providerReceipt {
	if e.state != "ready" {
		return providerReceipt{}
	}
	if !e.freshExceptTarget() || e.manifest != e.project() {
		e.state = "blocked"
		return providerReceipt{}
	}
	e.attempts++
	e.sent = attemptBinding{e.operation, e.intent, e.attempts, e.manifest}
	e.state = "unresolved"
	if e.live.tips.Observed != e.effect.old {
		return providerReceipt{e.sent, "lease-rejected"}
	}
	e.live.tips.Observed = e.effect.desired
	return providerReceipt{e.sent, "applied"}
}

// Recovery can record evidence but cannot send or renew authorization.
func (e *evaluator) settle(r providerReceipt, b refReadback, persist bool) {
	if e.state != "unresolved" || !persist || r.binding != e.sent || b.binding != e.sent {
		return
	}
	inv := e.sent.manifest.effect.inventory
	if b.host != inv.targetHost || b.target != inv.target || !canonicalOID(b.oid) {
		return
	}
	switch r.outcome {
	case "applied":
		if b.oid != e.sent.manifest.effect.desired {
			return
		}
		e.state = "settled"
	case "lease-rejected":
		e.state = "lease-rejected"
	default:
		return
	}
	e.evidence = settlementEvidence{r, b}
	e.result = e.sent.intent
}

func (e *evaluator) attempt(response string, persist bool) {
	r := e.send()
	if response == "confirmed" {
		e.settle(r, e.readTarget(), persist)
	}
}
