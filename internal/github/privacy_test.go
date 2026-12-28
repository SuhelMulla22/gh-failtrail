package github

import (
	"testing"

	"github.com/SuhelMulla22/gh-failtrail/internal/parse"
)

func TestIssueSearchDoesNotSplitSensitiveIdentifiers(t *testing.T) {
	for _, f := range []parse.Failure{
		{Title: "token=redacted > private label", File: "src/auth.test.ts"},
		{Title: "safe title", File: "https://example.invalid/?sig=hidden/private.test.ts"},
		{Title: "login with --password hiddenvalue", File: "src/auth.test.ts"},
	} {
		if term := issueTerm(f); term != "" {
			t.Error("an unsafe identifier reached search")
		}
	}
}
