package match

import (
	"strings"
	"testing"

	"github.com/SuhelMulla22/gh-failtrail/internal/parse"
)

func TestPreserveEvidence(t *testing.T) {
	const vitest = "FAIL src/time.test.ts > serializes\n"
	const pw = "  1) [chromium] › e2e/page.spec.ts:2:3 › "
	const timeout = "\nError: expect(locator).toBeVisible() failed\nLocator: getByText('Save')\nExpected: visible\nTimeout: 3000ms\n"
	for _, tc := range []struct{ name, a, b, relation string }{
		{"timestamp literal", vitest + "AssertionError: expected 'a' to be '2025-01-10T00:00:00Z'", vitest + "AssertionError: expected 'a' to be '2025-01-11T00:00:00Z'", Possible},
		{"expected port", vitest + "AssertionError: expected 'a' to be 'localhost:8080'", vitest + "AssertionError: expected 'a' to be 'localhost:9090'", Possible},
		{"actual whitespace", vitest + "AssertionError: expected 'a  b' to be 'a'", vitest + "AssertionError: expected 'a b' to be 'a'", Possible},
		{"Playwright suite vs literal", pw + "checkout › pay" + timeout, pw + "checkout > pay" + timeout, None},
		{"line shifts", pw + "checkout › pay" + timeout, strings.Replace(pw, ":2:3", ":7:5", 1) + "checkout › pay" + timeout, Strong},
		{"uncertain root", "FAIL /work/red/a.ts > login\nError: HTTP 401", "FAIL /work/blue/a.ts > login\nError: HTTP 401", Possible},
		{"incomplete matcher", pw + "login\nError: expect(locator).not.toBeVisible() failed", pw + "login\nError: expect(locator).not.toBeVisible() failed", Possible},
		{"missing expected", vitest + "AssertionError: expected 4 to be", vitest + "AssertionError: expected 4 to be", Possible},
		{"discarded diff", vitest + "Error: HTTP 401\n" + strings.Repeat("A", 4097), vitest + "Error: HTTP 401", Possible},
		{"unrelated long line", strings.Repeat("A", 4097) + "\n" + vitest + "Error: HTTP 401", vitest + "Error: HTTP 401", Strong},
		{"missing equality operand", pw + "login\nError: expect(received).toBe(expected)\nReceived: 7", pw + "login\nError: expect(received).toBe(expected)\nReceived: 7", Possible},
		{"missing negated bound", pw + "login\nError: expect(received).not.toBeLessThan(expected)\nReceived: 7", pw + "login\nError: expect(received).not.toBeLessThan(expected)\nReceived: 7", Possible},
		{"missing bound", pw + "login\nError: expect(received).toBeLessThan(expected)\nReceived: 50", pw + "login\nError: expect(received).toBeLessThan(expected)\nReceived: 52", Possible},
		{"Playwright bound", pw + "login\nError: expect(received).toBeLessThan(expected)\nExpected: < 40\nReceived: 50", pw + "login\nError: expect(received).toBeLessThan(expected)\nExpected: < 40\nReceived: 52", Strong},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := parse.Parse([]byte(tc.a)).Failures
			b := parse.Parse([]byte(tc.b)).Failures
			if len(a) != 1 || len(b) != 1 {
				t.Fatal("missing test identity")
			}
			got, reasons := Compare(a[0], b[0])
			if got != tc.relation {
				t.Errorf("got %s %v, want %s", got, reasons, tc.relation)
			}
		})
	}
}

func TestLongDiff(t *testing.T) {
	const intro = "FAIL src/a.test.ts > settings\nAssertionError: expected objects to deeply equal objects\n- Expected\n+ Received\n"
	prefix := intro + strings.Repeat("- unchanged\n", 45)
	a := parse.Parse([]byte(prefix + "+ final 1\n")).Failures
	b := parse.Parse([]byte(prefix + "+ final 2\n")).Failures
	if got, _ := Compare(a[0], b[0]); got == Strong {
		t.Error("diff tail lost")
	}
}

func TestOverlongBodyCannotProveRecurrence(t *testing.T) {
	log := "FAIL a.ts > payload\nAssertionError: expected objects to deeply equal objects\n- Expected\n+ Received\n" + strings.Repeat("- same\n", 201)
	result := parse.Parse([]byte(log + "+ first"))
	other := parse.Parse([]byte(log + "+ second"))
	rel, _ := Compare(result.Failures[0], other.Failures[0])
	if rel == Strong || !strings.Contains(strings.Join(result.Warnings, ","), "body_truncated") {
		t.Fatal("unreported truncation or strong match")
	}
}
