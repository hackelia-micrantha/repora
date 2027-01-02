package governedmirror

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"repoctl/internal/planartifact"
)

func fixture(t *testing.T) (*evaluator, []byte) {
	t.Helper()
	raw := samplePlan(t)
	inv := inventory{"v1", "repo.sample", "repo.sample", "source.example", "target.example", "main-only",
		planartifact.Ref{Provider: "gitlab", Path: "team/repo", Remote: "canonical", Branch: "main"},
		planartifact.Ref{Provider: "github", Path: "team/repo", Remote: "mirror", Branch: "main"}}
	return &evaluator{
		trusted: submission{"r1", "external-1", "review-1", "listener", "operator", "issuer", "mirror", "nonce-1"},
		review:  fmt.Sprintf("%x", sha256.Sum256(raw)), policy: "policy-1",
		live: observation{inv, planartifact.RefDiff{Observed: strings.Repeat("a", 40), Desired: strings.Repeat("b", 40)}, true, true},
	}, raw
}

func check(t *testing.T, e *evaluator, state string, claims, attempts int) {
	t.Helper()
	if e.state != state || e.claims != claims || e.attempts != attempts {
		t.Fatalf("got %s %d/%d, want %s %d/%d", e.state, e.claims, e.attempts, state, claims, attempts)
	}
	if claims == 0 && e.manifest != (projection{}) && state != "authorized" && state != "stale" {
		t.Fatal("unexpected manifest")
	}
}

func duplicate(t *testing.T, e *evaluator, r submission, want string) {
	t.Helper()
	before := *e
	if got := e.submit(r); got != want || *e != before {
		t.Fatalf("duplicate changed state or returned %q, want %q", got, want)
	}
}

func preparedFixture(t *testing.T) *evaluator {
	t.Helper()
	e, raw := fixture(t)
	e.submit(e.trusted)
	e.prepare(raw)
	check(t, e, "prepared", 0, 0)
	return e
}

func claimedFixture(t *testing.T) *evaluator {
	t.Helper()
	e := preparedFixture(t)
	e.evaluate(verdict{e.project(), "allow"})
	e.claim()
	check(t, e, "claimed", 1, 0)
	return e
}

func readyFixture(t *testing.T) *evaluator {
	t.Helper()
	e := claimedFixture(t)
	e.recordIntent(true)
	e.finalCheck()
	check(t, e, "ready", 1, 0)
	return e
}

func TestGovernedScenarios(t *testing.T) {
	t.Run("01_exact", func(t *testing.T) {
		e, raw := fixture(t)
		e.submit(e.trusted)
		e.prepare(raw)
		clear(raw)
		e.evaluate(verdict{e.project(), "allow"})
		e.claim()
		e.recordIntent(true)
		e.finalCheck()
		e.attempt("confirmed", true)
		check(t, e, "settled", 1, 1)
		if e.intent != e.operation+"/execution" || e.result != e.intent || e.live.tips.Observed != e.effect.desired || e.effect.planDigest != e.review {
			t.Fatal("broken execution binding")
		}
	})
	t.Run("02_preparation", func(t *testing.T) {
		for _, name := range []string{"bytes", "force", "second", "missing", "both-missing", "null-oid", "ancestry", "equal", "case-alias", "mixed-width", "both-64", "path"} {
			t.Run(name, func(t *testing.T) {
				e, raw := fixture(t)
				a, err := planartifact.Parse(raw)
				if err != nil {
					t.Fatal(err)
				}
				r := &a.Repositories[0]
				switch name {
				case "force":
					r.Actions[0].Force = true
				case "second":
					r.Actions = append(r.Actions, r.Actions[0])
				case "missing":
					e.live.tips.Observed = ""
				case "both-missing", "null-oid":
					old := ""
					if name == "null-oid" {
						old = strings.Repeat("0", 40)
					}
					r.Actions[0].Diff.Observed = old
					e.live.tips = r.Actions[0].Diff
				case "ancestry":
					e.live.ancestor = false
				case "equal":
					r.Actions[0].Diff.Observed = r.Actions[0].Diff.Desired
					e.live.tips = r.Actions[0].Diff
				case "case-alias":
					r.Actions[0].Diff.Desired = strings.ToUpper(r.Actions[0].Diff.Observed)
					e.live.tips = r.Actions[0].Diff
				case "mixed-width":
					r.Actions[0].Diff.Desired = strings.Repeat("b", 64)
					e.live.tips = r.Actions[0].Diff
				case "both-64":
					r.Actions[0].Diff.Observed = strings.Repeat("a", 64)
					r.Actions[0].Diff.Desired = strings.Repeat("b", 64)
					e.live.tips = r.Actions[0].Diff
				case "path":
					r.Actions[0].Target.Path = "team/other"
				}
				raw, err = json.Marshal(a)
				if err != nil {
					t.Fatal(err)
				}
				e.review = fmt.Sprintf("%x", sha256.Sum256(raw))
				if name == "bytes" {
					raw = append(raw, '\n')
				}
				e.submit(e.trusted)
				e.prepare(raw)
				check(t, e, "rejected", 0, 0)
			})
		}
	})
	t.Run("03_provenance", func(t *testing.T) {
		e := preparedFixture(t)
		r := e.trusted
		r.actor = "other"
		duplicate(t, e, r, "denied")
		r = e.trusted
		r.audience = "other"
		duplicate(t, e, r, "denied")
		r = e.trusted
		r.external = "changed"
		duplicate(t, e, r, "denied")
		r = e.trusted
		r.id = "r2"
		r.external = "external-2"
		next, _ := fixture(t)
		next.prior = e.reserved
		next.trusted = r
		duplicate(t, next, r, "denied")
		next.trusted.nonce = "nonce-2"
		if next.submit(next.trusted) != "received" {
			t.Fatal("fresh nonce rejected")
		}
		check(t, e, "prepared", 0, 0)
	})
	t.Run("04_inventory", func(t *testing.T) {
		e := preparedFixture(t)
		old := e.project()
		e.live.inventory.revision = "v2"
		e.evaluate(verdict{old, "allow"})
		check(t, e, "stale", 0, 0)
		// With fresh observations, only the verdict binding can reject v1.
		e, raw := fixture(t)
		e.live.inventory.revision = "v2"
		e.submit(e.trusted)
		e.prepare(raw)
		check(t, e, "prepared", 0, 0)
		if !e.fresh() {
			t.Fatal("expected fresh v2 observation")
		}
		now := e.project()
		if old.effect == now.effect || old == now || old.effect.request.external != now.effect.request.external {
			t.Fatal("inventory binding")
		}
		e.evaluate(verdict{old, "allow"})
		check(t, e, "stale", 0, 0)
		if e.manifest != (projection{}) {
			t.Fatal("stale manifest issued")
		}
	})
	t.Run("05_policy", func(t *testing.T) {
		for _, outcome := range []string{"advisory", "deny", "pending", "unavailable"} {
			e := preparedFixture(t)
			e.evaluate(verdict{e.project(), outcome})
			e.claim()
			want := "denied"
			if outcome == "pending" {
				want = "pending"
			}
			check(t, e, want, 0, 0)
		}
	})
	t.Run("06_before_claim", func(t *testing.T) {
		e := preparedFixture(t)
		duplicate(t, e, e.trusted, "prepared")
		e.evaluate(verdict{e.project(), "pending"})
		duplicate(t, e, e.trusted, "pending")
		e.evaluate(verdict{e.project(), "allow"})
		duplicate(t, e, e.trusted, "authorized")
		check(t, e, "authorized", 0, 0)
		e.policy = "changed"
		e.claim()
		check(t, e, "stale", 0, 0)
	})
	t.Run("07_after_claim", func(t *testing.T) {
		e := claimedFixture(t)
		duplicate(t, e, e.trusted, "claimed")
		e.claim()
		check(t, e, "claimed", 1, 0)
	})
	t.Run("08_before_attempt", func(t *testing.T) {
		for _, fault := range []string{"intent", "revoked", "source", "target", "policy"} {
			e := claimedFixture(t)
			e.recordIntent(fault != "intent")
			switch fault {
			case "revoked":
				e.live.current = false
			case "source":
				e.live.tips.Desired = "moved"
			case "target":
				e.live.tips.Observed = e.effect.desired
			case "policy":
				e.policy = "revoked"
			}
			e.finalCheck()
			e.attempt("confirmed", true)
			check(t, e, "blocked", 1, 0)
			if e.operation == "" || (e.intent == "") != (fault == "intent") {
				t.Fatal("lost claim or incorrect intent")
			}
		}
	})
	t.Run("09_lease", func(t *testing.T) {
		e := readyFixture(t)
		e.live.tips.Observed = strings.Repeat("c", 40)
		e.attempt("confirmed", true)
		e.attempt("confirmed", true)
		check(t, e, "lease-rejected", 1, 1)
		if e.live.tips.Observed != strings.Repeat("c", 40) {
			t.Fatal("overwrote concurrent target")
		}
	})
	t.Run("10_uncertain", func(t *testing.T) {
		for _, fault := range []string{"lost", "invalid", "confirmed"} {
			e := readyFixture(t)
			e.attempt(fault, fault != "confirmed")
			duplicate(t, e, e.trusted, "unresolved")
			e.attempt("confirmed", true)
			check(t, e, "unresolved", 1, 1)
			if e.live.tips.Observed != e.effect.desired || e.result != "" || e.intent == "" {
				t.Fatal("incorrect ambiguous settlement")
			}
		}
	})
	t.Run("11_replay", func(t *testing.T) {
		e := readyFixture(t)
		e.attempt("confirmed", true)
		duplicate(t, e, e.trusted, "settled")
		e.claim()
		e.attempt("confirmed", true)
		check(t, e, "settled", 1, 1)
	})
}
