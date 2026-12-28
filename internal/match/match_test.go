package match

import (
	"github.com/SuhelMulla22/gh-failtrail/internal/parse"
	"strings"
	"testing"
)

func TestConservative(t *testing.T) {
	const header = "FAIL src/a.test.ts > payments > example 101\n"
	const timing = "AssertionError: expected 327.54264700002386 to be less than 250"
	for _, tt := range []struct{ a, b string }{
		{"Error: timeout", "Error: timeout"},
		{"Error: failed", "Error: failed"},
		{"Error: HTTP 401", "Error: HTTP 503"},
		{"AssertionError: expected 10 to be close to 20 +/- 1", "AssertionError: expected 11 to be close to 20 +/- 3"},
		{"Error: expect(locator).toBeVisible() failed", "Error: expect(locator).toBeVisible() failed"},
		{"AssertionError: expected 1 to be 'https://a.test'", "AssertionError: expected 1 to be 'https://b.test'"},
		{"Error: expect(locator).toBeVisible() failed\nLocator: a\nTimeout: 20ms\nError: blocked", "Error: expect(locator).toBeVisible() failed\nLocator: a\nTimeout: 20ms\nError: missing"},
	} {
		a, b := parse.Parse([]byte(header+tt.a)), parse.Parse([]byte(header+tt.b))
		if got, _ := Compare(a.Failures[0], b.Failures[0]); got == Strong {
			t.Errorf("too strong: %s", tt.a)
		}
	}
	a := parse.Parse([]byte(header + timing + "\n" + header + "Error: HTTP 401\nFAIL a.ts > β\nError: HTTP 503\n"))
	b := parse.Parse([]byte(header + timing))
	out := Analyze(a.Failures, []History{{Source: Source{Relationship: RelLocal}, Failures: b.Failures}})
	if len(out) != 3 || out[0].Test.Title != "β" || out[0].Relation != None || out[1].Relation != Strong || out[1].Error.Observed != "327.54264700002386" || strings.Join(out[1].Reasons, ",") != "same_test,same_error" || out[2].Relation != Possible {
		t.Errorf("wrong identity, order, values or reasons: %+v", out)
	}
	for _, prefix := range []string{"RUNNER_OS: Linux\nRUNNER_OS: Windows\n", "shard: 1/2\n"} {
		c := parse.Parse([]byte(prefix + header + timing))
		if r, _ := Compare(c.Failures[0], b.Failures[0]); r == Strong {
			t.Error("uncertain matrix")
		}
	}
	for _, rel := range []string{RelUnknown, RelAttempt} {
		f := Analyze(b.Failures, []History{{Source: Source{Relationship: rel}, Failures: b.Failures}})[0]
		if f.Counts.StrongJobs != 0 || f.Counts.OtherPRs != 0 {
			t.Errorf("misleading history: %+v", f.Counts)
		}
	}
}

func BenchmarkAnalyze(b *testing.B) {
	input := parse.Parse([]byte("FAIL x.test.ts > x\nError: HTTP 401\n")).Failures
	hist := make([]History, 5)
	for i := range hist {
		hist[i].Failures = input
	}
	for n := 0; n < b.N; n++ {
		Analyze(input, hist)
	}
}
