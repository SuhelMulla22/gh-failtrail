package report

import (
	"encoding/json"
	"github.com/SuhelMulla22/gh-failtrail/internal/match"
	"strings"
	"testing"
)

func TestEvidence(t *testing.T) {
	const link = "https://github.com/o/r/actions/runs/1/job/2"
	f := match.Finding{Relation: match.Possible, Reasons: []string{"unknown_provenance"}, Test: match.Test{Title: "[link](bad) @user #1 <x>"}, Error: match.ErrorInfo{Category: "http_status", HTTPStatus: 401}, Weak: []match.Evidence{{Source: match.Source{JobURL: link, PR: 1}, Relation: match.Possible, Observed: "12"}}}
	f.Environment.OS = "linux"
	r := Report{SchemaVersion: 1, Status: StatusPartial, Findings: []match.Finding{f}, Target: &Target{JobURL: link}, Coverage: Coverage{Skipped: Skips(map[string]int{"b": 2, "a": 1})}, LaterReruns: []Rerun{{JobURL: link, Conclusion: "success"}}, PotentialIssues: []Issue{{Number: 1, URL: "https://github.com/o/r/issues/1"}}, Limitations: []string{"partial"}}
	for _, format := range []string{"markdown", "text", "json"} {
		var b strings.Builder
		if err := Write(&b, format, r); err != nil {
			t.Fatal(err)
		}
		s := b.String()
		if !strings.Contains(s, link) || !strings.Contains(s, "401") || format == "json" && !json.Valid([]byte(s)) {
			t.Fatal(s)
		}
		if format == "markdown" {
			for _, bad := range []string{"[link](bad)", "@user", "#1", "<x>"} {
				if strings.Contains(s, bad) {
					t.Fatal(s)
				}
			}
		}
	}
	if r.Coverage.Skipped[0].Reason != "a" || Status(nil, false) != StatusInsufficient || Status(r.Findings, true) != StatusPartial || Status(r.Findings, false) != StatusComplete {
		t.Fatal(r)
	}
}
