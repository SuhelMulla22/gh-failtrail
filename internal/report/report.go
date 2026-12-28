// Package report renders safe text, Markdown and versioned JSON.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/SuhelMulla22/gh-failtrail/internal/match"
)

// Statuses.
const (
	StatusComplete     = "complete"
	StatusPartial      = "partial"
	StatusInsufficient = "insufficient"
)

// Skip counts items left out for one reason.
type Skip struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

// Coverage says how much history was actually read.
type Coverage struct {
	Metadata       int    `json:"metadata_requests,omitempty"`
	Logs           int    `json:"log_requests,omitempty"`
	Checked        int    `json:"checked"`
	Unavailable    int    `json:"unavailable"`
	RunsConsidered int    `json:"runs_considered,omitempty"`
	WithoutSignal  int    `json:"logs_without_recognized_failure,omitempty"`
	Skipped        []Skip `json:"skipped,omitempty"`
}

// Target describes the investigated job.
type Target struct {
	JobURL     string `json:"job_url"`
	Attempt    int    `json:"attempt"`
	PR         int    `json:"pr,omitempty"`
	BaseBranch string `json:"base_branch,omitempty"`
}

// Rerun is a later attempt of the same job on the same commit.
type Rerun struct {
	JobURL     string `json:"job_url"`
	Attempt    int    `json:"attempt"`
	Conclusion string `json:"conclusion"`
}

// Issue is an unverified search hit.
type Issue struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	State  string `json:"state"`
}

// Report is the complete result of one analysis.
type Report struct {
	SchemaVersion   int             `json:"schema_version"`
	Status          string          `json:"status"`
	Findings        []match.Finding `json:"findings"`
	Coverage        Coverage        `json:"coverage"`
	Target          *Target         `json:"target,omitempty"`
	LaterReruns     []Rerun         `json:"later_reruns,omitempty"`
	PotentialIssues []Issue         `json:"potential_issues,omitempty"`
	Limitations     []string        `json:"limitations"`
}

// Skips converts a map to a deterministic slice.
func Skips(m map[string]int) []Skip {
	out := []Skip{}
	for k, v := range m {
		if v > 0 {
			out = append(out, Skip{k, v})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Reason < out[j].Reason })
	return out
}

// Status derives the overall status.
func Status(findings []match.Finding, partial bool) string {
	if len(findings) == 0 {
		return StatusInsufficient
	}
	if partial {
		return StatusPartial
	}
	for _, f := range findings {
		if f.Relation != match.Insufficient {
			return StatusComplete
		}
	}
	return StatusInsufficient
}

// Write renders r in the requested format: text, json or markdown.
func Write(w io.Writer, format string, r Report) error {
	if r.Findings == nil {
		r.Findings = []match.Finding{}
	}
	if r.Limitations == nil {
		r.Limitations = []string{}
	}
	var out string
	switch format {
	case "json":
		b, err := json.MarshalIndent(r, "", "  ")
		if err != nil {
			return err
		}
		out = string(b) + "\n"
	case "markdown":
		out = markdown(r)
	default:
		out = text(r)
	}
	_, err := io.WriteString(w, out)
	return err
}

var results = map[string]string{
	match.Strong:       "Matching earlier failure found (strong)",
	match.Possible:     "Possible relation only (weak evidence)",
	match.None:         "No match in the checked history",
	match.Insufficient: "Insufficient evidence to say",
}

var phrases = map[string]string{
	"different_http_status":         "HTTP status changed",
	"different_expected":            "expected value changed",
	"different_selector":            "selector changed",
	"incomplete_error":              "part of the error was omitted",
	"unverified_path":               "a runner path could only be reduced to its filename",
	"unknown_provenance":            "PR or branch association is uncertain",
	"retry_only":                    "only same-commit retry evidence is available",
	"same_test":                     "same test",
	"same_error":                    "same specific error",
	"different_error":               "the error differs",
	"different_environment":         "the environment differs",
	"different_runner":              "the test runner differs",
	"different_test":                "a different test",
	"shared_frame_only":             "only a shared source file",
	"no_same_test":                  "the same test was not seen",
	"no_specific_error":             "no specific error to compare",
	"generic_timeout":               "only a generic timeout",
	"environment_partially_unknown": "environment partly unknown",
	"no_history_checked":            "no history was read",
	"no_failure_signal_in_history":  "no recognizable failure in the history",
}

func why(reasons []string) string {
	parts := make([]string, 0, len(reasons))
	for _, r := range reasons {
		if p, ok := phrases[r]; ok {
			parts = append(parts, p)
		} else {
			parts = append(parts, r)
		}
	}
	return strings.Join(parts, ", ")
}

func errorLine(e match.ErrorInfo) string {
	s := e.Type
	if s == "" {
		s = e.Category
	}
	if e.Operator != "" {
		s += ": " + strings.ReplaceAll(e.Operator, "_", " ")
	}
	if e.Expected != "" {
		s += " " + e.Expected
	}
	if e.HTTPStatus != 0 {
		s += fmt.Sprintf(" HTTP %d", e.HTTPStatus)
	}
	if e.Observed != "" {
		s += " (observed now: " + e.Observed + ")"
	}
	return s
}

func envLine(f match.Finding) string {
	var parts []string
	e := f.Environment
	for _, p := range [][2]string{{"os", e.OS}, {"browser", e.Browser}, {"project", e.Project}, {"shard", e.Shard}} {
		if p[1] != "" {
			parts = append(parts, p[0]+"="+p[1])
		}
	}
	return strings.Join(parts, " ")
}

func evidenceLine(e match.Evidence) string {
	where := e.JobURL
	if where == "" {
		where = e.Label
	}
	s := fmt.Sprintf("%s (%s", where, strings.ReplaceAll(e.Relationship, "_", " "))
	if e.PR > 0 {
		s += fmt.Sprintf(", PR %d", e.PR)
	}
	s += ")"
	if e.Relationship == match.RelLocal {
		s = where
	}
	if e.Observed != "" {
		s += ", observed " + e.Observed
	}
	return s
}

const caveat = "Recurrence alone cannot establish cause or clear a PR for merge."

const noTarget = "No recognizable Vitest or Playwright failure in the current log. Use the full plain log of the failed job."

func pluralFailure(n int) string {
	if n == 1 {
		return "failure"
	}
	return "failures"
}

func text(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "FailTrail  %s  |  %d current %s\n", r.Status, len(r.Findings), pluralFailure(len(r.Findings)))
	if len(r.Findings) == 0 {
		fmt.Fprintf(&b, "\n%s\n", noTarget)
	}
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "\nTEST       %s\n", f.Test.Title)
		fmt.Fprintf(&b, "File       %s\n", f.Test.File)
		fmt.Fprintf(&b, "Result     %s\n", results[f.Relation])
		fmt.Fprintf(&b, "Why        %s\n", why(f.Reasons))
		fmt.Fprintf(&b, "Error      %s\n", errorLine(f.Error))
		if f.Occurrences > 1 {
			fmt.Fprintf(&b, "Repeats    %d occurrences in this job\n", f.Occurrences)
		}
		if env := envLine(f); env != "" {
			fmt.Fprintf(&b, "Env        %s\n", env)
		}
		if r.Target != nil {
			fmt.Fprintf(&b, "Evidence   %d strong, %d other PRs, %d possible\n",
				f.Counts.StrongJobs, f.Counts.OtherPRs, f.Counts.PossibleJobs)
		}
		for _, group := range [][]match.Evidence{f.Matches, f.Weak, f.Retries} {
			for _, e := range group {
				if e.Relationship == match.RelLocal {
					fmt.Fprintf(&b, "Evidence   %s\n", evidenceLine(e))
				} else {
					fmt.Fprintf(&b, "  %-8s %s\n", e.Relation, evidenceLine(e))
				}
			}
		}
		fmt.Fprintf(&b, "Next check %s\n", f.NextCheck)
	}
	if r.Target != nil {
		fmt.Fprintf(&b, "\nTarget     %s (attempt %d)\nRequests   %d metadata, %d logs\n", r.Target.JobURL, r.Target.Attempt, r.Coverage.Metadata, r.Coverage.Logs)
	}
	fmt.Fprintf(&b, "\nCoverage   %d checked, %d unavailable\n", r.Coverage.Checked, r.Coverage.Unavailable)
	for _, s := range r.Coverage.Skipped {
		fmt.Fprintf(&b, "Skipped    %d: %s\n", s.Count, s.Reason)
	}
	for _, x := range r.LaterReruns {
		fmt.Fprintf(&b, "Later run  attempt %d %s: %s (a job result does not prove a test passed)\n", x.Attempt, x.Conclusion, x.JobURL)
	}
	for _, i := range r.PotentialIssues {
		fmt.Fprintf(&b, "Issue?     %s (%s, unverified search hit)\n", i.URL, i.State)
	}
	for _, l := range r.Limitations {
		fmt.Fprintf(&b, "Limitation %s\n", l)
	}
	fmt.Fprintf(&b, "Note       %s\n", caveat)
	return b.String()
}

var mdEscaper = strings.NewReplacer(
	`\`, `\\`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`,
	"<", "&lt;", ">", "&gt;", "|", `\|`, "~", `\~`, "!", `\!`, "&", "&amp;",
	"@", "@\u200b", "#", "#\u200b", "://", ":\u200b//", "www.", "www\u200b.",
	"\n", " ", "\r", " ",
)

func md(s string) string { return mdEscaper.Replace(s) }

func mdEvidence(e match.Evidence) string {
	where := md(e.Label)
	if e.JobURL != "" {
		// Built from validated owner, repository and numeric IDs.
		where = "[job](" + e.JobURL + ")"
	}
	s := where + " (" + md(strings.ReplaceAll(e.Relationship, "_", " "))
	if e.PR > 0 {
		s += fmt.Sprintf(", PR %d", e.PR)
	}
	s += ")"
	if e.Relationship == match.RelLocal {
		s = where
	}
	if e.Observed != "" {
		s += ", observed " + md(e.Observed)
	}
	return s
}

func markdown(r Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "### FailTrail report (status: %s)\n", r.Status)
	if len(r.Findings) == 0 {
		fmt.Fprintf(&b, "\n%s\n", noTarget)
	}
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "\n#### %s\n\n", md(f.Test.Title))
		fmt.Fprintf(&b, "- File: %s\n", md(f.Test.File))
		fmt.Fprintf(&b, "- Result: %s\n", results[f.Relation])
		fmt.Fprintf(&b, "- Why: %s\n", md(why(f.Reasons)))
		fmt.Fprintf(&b, "- Error: %s\n", md(errorLine(f.Error)))
		if env := envLine(f); env != "" {
			fmt.Fprintf(&b, "- Environment: %s\n", md(env))
		}
		if r.Target != nil {
			fmt.Fprintf(&b, "- Strong matches in %d jobs across %d other PRs. Earlier matching attempts: %d.\n", f.Counts.StrongJobs, f.Counts.OtherPRs, f.Counts.SameRunAttempts)
		}
		for _, group := range [][]match.Evidence{f.Matches, f.Weak, f.Retries} {
			for _, e := range group {
				fmt.Fprintf(&b, "- Evidence (%s): %s\n", e.Relation, mdEvidence(e))
			}
		}
		fmt.Fprintf(&b, "- Next check: %s\n", f.NextCheck)
	}
	if r.Target != nil {
		fmt.Fprintf(&b, "\n[Target job](%s), attempt %d. Requests: %d metadata, %d logs.\n", r.Target.JobURL, r.Target.Attempt, r.Coverage.Metadata, r.Coverage.Logs)
	}
	fmt.Fprintf(&b, "\nCoverage: %d checked, %d unavailable.\n", r.Coverage.Checked, r.Coverage.Unavailable)
	for _, s := range r.Coverage.Skipped {
		fmt.Fprintf(&b, "- Skipped %d: %s\n", s.Count, md(s.Reason))
	}
	for _, x := range r.LaterReruns {
		fmt.Fprintf(&b, "- Later attempt %d (%s): [job](%s). A job result does not prove a test passed.\n", x.Attempt, md(x.Conclusion), x.JobURL)
	}
	for _, i := range r.PotentialIssues {
		fmt.Fprintf(&b, "- Unverified search hit: [issue %d](%s)\n", i.Number, i.URL)
	}
	for _, l := range r.Limitations {
		fmt.Fprintf(&b, "- Limitation: %s\n", md(l))
	}
	fmt.Fprintf(&b, "\n%s\n", caveat)
	return b.String()
}
