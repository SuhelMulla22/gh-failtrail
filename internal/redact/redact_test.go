package redact

import "testing"

func TestUnsafe(t *testing.T) {
	for _, s := range []string{"AUTH=private", "authorization: Bearer abc", "t\x00oken=private", "##[error]x", "::warning::x", "x\u2028y", "\x1b]8;;https://bad", "ghp_EXAMPLE0000", "?sig=private", "cookie: abc", "user@example.org", "ABC12345678901234567890abc"} {
		if Text(s, "hidden") != "hidden" {
			t.Errorf("exposed %q", s)
		}
	}
	if Text("测试 > ok", "") != "测试 > ok" || Text("", "fallback") != "" {
		t.Fatal("lost safe text")
	}
}
