package governedmirror

import (
	"strings"
	"testing"
)

func TestReadOnlySettlement(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*providerReceipt, *refReadback)
	}{
		{"tip alone", func(r *providerReceipt, _ *refReadback) { *r = providerReceipt{} }},
		{"wrong operation", func(r *providerReceipt, _ *refReadback) { r.binding.operation += "/other" }},
		{"wrong execution", func(r *providerReceipt, _ *refReadback) { r.binding.intent += "/other" }},
		{"wrong attempt", func(r *providerReceipt, _ *refReadback) { r.binding.attempt++ }},
		{"wrong actor", func(r *providerReceipt, _ *refReadback) { r.binding.manifest.effect.request.actor = "other" }},
		{"wrong policy", func(r *providerReceipt, _ *refReadback) { r.binding.manifest.policyRevision = "other" }},
		{"unknown outcome", func(r *providerReceipt, _ *refReadback) { r.outcome = "unknown" }},
		{"missing readback", func(_ *providerReceipt, b *refReadback) { *b = refReadback{} }},
		{"stale readback", func(_ *providerReceipt, b *refReadback) { b.binding.attempt-- }},
		{"wrong ref", func(_ *providerReceipt, b *refReadback) { b.inventory.target.Branch = "other" }},
		{"wrong host", func(_ *providerReceipt, b *refReadback) { b.inventory.targetHost = "other.example" }},
		{"wrong tip", func(_ *providerReceipt, b *refReadback) { b.oid = b.binding.manifest.effect.old }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := readyFixture(t)
			receipt := e.send()
			readback := e.readTarget()
			check(t, e, "unresolved", 1, 1)
			before := *e
			tc.edit(&receipt, &readback)
			e.settle(receipt, readback, true)
			if *e != before {
				t.Fatal("ambiguous evidence changed retained state")
			}
		})
	}
}

func TestRecoverResultWithoutResend(t *testing.T) {
	e := readyFixture(t)
	receipt := e.send()
	// Model a crash after send. The independent provider record survives.
	recovered := *e
	recovered.settle(receipt, recovered.readTarget(), false)
	if recovered != *e {
		t.Fatal("failed RESULT persistence changed state")
	}
	recovered.settle(receipt, recovered.readTarget(), true)
	check(t, &recovered, "settled", 1, 1)
	if recovered.evidence != (settlementEvidence{receipt, e.readTarget()}) || recovered.result != recovered.intent || recovered.live != e.live {
		t.Fatal("incorrect settlement")
	}
	before := recovered
	recovered.attempt("confirmed", true)
	recovered.settle(providerReceipt{}, refReadback{}, true)
	if recovered != before {
		t.Fatal("replayed or rewrote settled operation")
	}
}

func TestOtherWriterReachedDesiredTip(t *testing.T) {
	e := readyFixture(t)
	// Another writer wins after our final observation, before our lease.
	e.live.tips.Observed = e.effect.desired
	receipt := e.send()
	check(t, e, "unresolved", 1, 1)
	e.settle(providerReceipt{}, e.readTarget(), true)
	check(t, e, "unresolved", 1, 1)
	e.settle(receipt, e.readTarget(), true)
	check(t, e, "lease-rejected", 1, 1)
	if e.evidence.receipt != receipt || e.evidence.readback.oid != e.effect.desired {
		t.Fatal("lost the rejection or the independently observed tip")
	}
}

func TestReadbackRequiresOriginalInventory(t *testing.T) {
	for _, change := range []func(*inventory){
		func(i *inventory) { i.uid = "replacement" },
		func(i *inventory) { i.id = "replacement" },
		func(i *inventory) { i.revision = "v2" },
	} {
		e := readyFixture(t)
		receipt := e.send()
		change(&e.live.inventory)
		e.settle(receipt, e.readTarget(), true)
		check(t, e, "unresolved", 1, 1)
	}
}

func TestLeaseRejectionRetainsOriginalReadback(t *testing.T) {
	e := readyFixture(t)
	e.live.tips.Observed = strings.Repeat("c", 40)
	receipt := e.send()
	e.settle(receipt, e.readTarget(), true)
	check(t, e, "lease-rejected", 1, 1)

	e.live.tips.Observed = e.effect.desired
	before := *e
	e.settle(receipt, e.readTarget(), true)
	if *e != before {
		t.Fatal("valid replay changed terminal lease-rejection evidence")
	}
}
