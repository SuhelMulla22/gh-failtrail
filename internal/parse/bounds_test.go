package parse

import (
	"bytes"
	"strings"
	"testing"
)

func TestLimits(t *testing.T) {
	for _, v := range []string{
		strings.Repeat("\n", MaxInput+1),
		strings.Repeat("x", MaxLine+1) + "\n",
		strings.Repeat("FAIL src/a.test.ts > suite > it\n", 2000) + "Error: failed\n",
	} {
		r := Parse([]byte(v + "FAIL src/a b.test.ts > 测试 > x\nError: HTTP 503\n"))
		if len(r.Warnings) == 0 || len(r.Failures) > maxFailures {
			t.Fatal(r.Warnings)
		}
	}
	r := Parse([]byte("FAIL lib/sub dir/a.test.ts > 测试 > x\nError: HTTP 503\nFAIL b.ts > truncated"))
	if len(r.Failures) != 2 || r.Failures[0].File != "lib/sub dir/a.test.ts" || r.Failures[1].Sig.Specific() {
		t.Fatal(r)
	}
}
func BenchmarkParse(b *testing.B) {
	data := append(bytes.Repeat([]byte("2026-01-01T00:00:00Z  step output\n"), 3000), []byte("FAIL a.test.ts > p\nError: HTTP 401\n")...)
	b.SetBytes(int64(len(data)))
	for n := 0; n < b.N; n++ {
		Parse(data)
	}
}
