package parse

import "testing"

func TestParse(t *testing.T) {
	cases := []struct {
		name, log, file, title, category string
		count                            int
	}{
		{"ansi and stamp", "2026-01-01T00:00:00Z \x1b[41m FAIL \x1b[0m src/a.test.ts > s > t\r\nTypeError: boom\r\n", "src/a.test.ts", "s > t", CatType, 1},
		{"project label", "FAIL |unit| src/a.test.ts > t\nError: HTTP 503\n", "src/a.test.ts", "t", CatHTTP, 1},
		{"shared body", "FAIL a.test.ts > x\nFAIL a.test.ts > y\nError: boom\n", "a.test.ts", "x", CatException, 2},
		{"multiline", "FAIL a.test.ts > x\nAssertionError: expected { a: 1 } to deeply equal { a: 2 }\n\n- Expected\n+ Received\n\n- a: 2\n+ a: 1\n", "a.test.ts", "x", CatAssertion, 1},
		{"action timeout", "  1) e2e/a.spec.ts:1:1 › clicks\n\n    TimeoutError: locator.click: Timeout 5000ms exceeded.\n    Call log:\n      - waiting for locator('#go')\n", "e2e/a.spec.ts", "clicks", CatTimeout, 1},
		{"passing and comments", "✓ a.test.ts > x\n# FAIL a.test.ts > x\necho FAIL a.test.ts > x\n", "", "", "", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Parse([]byte(c.log)).Failures
			if len(got) != c.count {
				t.Fatalf("%d failures: %+v", len(got), got)
			}
			if c.count == 0 {
				return
			}
			f := got[0]
			if f.File != c.file || f.Title != c.title || f.Sig.Category != c.category {
				t.Fatalf("%q %q %q", f.File, f.Title, f.Sig.Category)
			}
		})
	}
}

func TestNormalizePath(t *testing.T) {
	for in, want := range map[string]string{
		`D:\a\repo\repo\src\x.ts`:              "src/x.ts",
		"/home/runner/work/repo/repo/src/x.ts": "src/x.ts",
		"file:///D:/a/repo/repo/src/x.ts":      "src/x.ts",
		"/home/someone/private/x.ts":           "x.ts",
		"./src/x.ts":                           "src/x.ts",
	} {
		if got := NormalizePath(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte("FAIL a.test.ts > x\nAssertionError: expected 1 to be 2\n"))
	f.Add([]byte("  1) [webkit] › a.spec.ts:1:1 › t\n  Retry #1\n"))
	f.Add([]byte("\x1b[\x1b]\r\n##[group]Run x\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if n := len(Parse(data).Failures); n > maxFailures {
			t.Fatalf("%d failures", n)
		}
	})
}
