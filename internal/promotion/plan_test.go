package promotion

import "testing"

func TestParsePlanRequiresUnambiguousKeys(t *testing.T) {
	for _, input := range []string{
		`{"repo":"a","repo":"b"}`, `{"repo":"a","Repo":"b"}`, `{"Repo":"a"}`,
		`{"source":{"identity":"one","ident\u0069ty":"two"}}`,
		`{"target":{"OID":"one"}}`, `{"target":{"repo":"bad field here"}}`,
		`{} {}`,
	} {
		if _, err := ParsePlan([]byte(input)); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
}
