// Package match holds the pure recurrence rules.
package match

import (
	"regexp"
	"sort"

	"github.com/SuhelMulla22/gh-failtrail/internal/parse"
	"github.com/SuhelMulla22/gh-failtrail/internal/redact"
)

// Relations.
const (
	Strong       = "strong"
	Possible     = "possible"
	None         = "none"
	Insufficient = "insufficient"
)

// Relationships between a historical job and the target.
const (
	RelLocal       = "local_file"
	RelBase        = "base_branch"
	RelOtherPR     = "other_pr"
	RelSamePR      = "same_pr"
	RelAttempt     = "same_run_attempt"
	RelCommit      = "same_commit"
	RelOtherBranch = "other_branch"
	RelUnknown     = "unknown"
)

// Source describes where historical evidence came from.
type Source struct {
	Label        string `json:"label,omitempty"`
	JobURL       string `json:"job_url,omitempty"`
	Relationship string `json:"relationship"`
	PR           int    `json:"pr,omitempty"`
	Attempt      int    `json:"attempt,omitempty"`
	CompletedAt  string `json:"completed_at,omitempty"`
}

func (s Source) retry() bool { return s.Relationship == RelAttempt || s.Relationship == RelCommit }

// History is one readable historical job.
type History struct {
	Source   Source
	Failures []parse.Failure
}

// Test identifies the failing test.
type Test struct {
	Runner string `json:"runner"`
	File   string `json:"file"`
	Title  string `json:"title"`
}

// ErrorInfo contains only allow-listed, non-textual error facts.
type ErrorInfo struct {
	Category   string `json:"category"`
	Type       string `json:"type,omitempty"`
	Operator   string `json:"operator,omitempty"`
	Expected   string `json:"expected,omitempty"`
	Observed   string `json:"observed,omitempty"`
	HTTPStatus int    `json:"http_status,omitempty"`
}

// Evidence is one matching or weakly related job.
type Evidence struct {
	Source
	Relation string   `json:"relation"`
	Reasons  []string `json:"reasons"`
	Observed string   `json:"observed,omitempty"`
	Line     int      `json:"frame_line,omitempty"`
}

// Counts summarises strong evidence; PossibleJobs counts weak evidence.
type Counts struct {
	StrongJobs      int `json:"strong_jobs"`
	PossibleJobs    int `json:"possible_jobs"`
	OtherPRs        int `json:"other_prs"`
	BaseBranchJobs  int `json:"base_branch_jobs"`
	SamePRJobs      int `json:"same_pr_jobs"`
	SameRunAttempts int `json:"same_run_attempts"`
	OtherJobs       int `json:"unclassified_jobs"`
}

// Finding is the result for one distinct current failure.
type Finding struct {
	Relation    string     `json:"relation"`
	Reasons     []string   `json:"reasons"`
	Test        Test       `json:"test"`
	Error       ErrorInfo  `json:"error"`
	Environment parse.Env  `json:"environment"`
	Frame       string     `json:"frame,omitempty"`
	FrameLine   int        `json:"frame_line,omitempty"`
	Occurrences int        `json:"occurrences_in_job"`
	Matches     []Evidence `json:"matches"`
	Retries     []Evidence `json:"earlier_attempts,omitempty"`
	Weak        []Evidence `json:"weak_evidence"`
	Counts      Counts     `json:"counts"`
	NextCheck   string     `json:"next_check"`
}

var plainValueRe = regexp.MustCompile(`^(?:-?\d{1,12}(?:\.\d{1,18})?|true|false|null|undefined|visible|hidden|enabled|disabled)$`)

func plain(v string) string {
	if plainValueRe.MatchString(v) {
		return v
	}
	return ""
}

func rank(r string) int {
	switch r {
	case Strong:
		return 2
	case Possible:
		return 1
	}
	return 0
}

// Compare rates a historical failure h against the current failure c.
func Compare(c, h parse.Failure) (string, []string) {
	if c.Key() != h.Key() {
		if c.Frame != "" && c.Frame == h.Frame {
			return None, []string{"different_test", "shared_frame_only"}
		}
		return None, []string{"no_same_test"}
	}
	if c.PathUncertain || h.PathUncertain {
		return Possible, []string{"unverified_path"}
	}
	if c.Runner != h.Runner {
		return Possible, []string{"same_test", "different_runner"}
	}
	conflict := c.Env.Conflict || h.Env.Conflict || c.Env.Project != h.Env.Project || c.Env.Browser != h.Env.Browser
	partial := false
	for _, p := range [][2]string{{c.Env.OS, h.Env.OS}, {c.Env.Shard, h.Env.Shard}} {
		switch {
		case p[0] != "" && p[1] != "" && p[0] != p[1]:
			conflict = true
		case (p[0] == "") != (p[1] == ""):
			partial = true
		}
	}
	reasons := []string{"same_test"}
	equivalent := false
	switch {
	case c.Sig.Incomplete || h.Sig.Incomplete:
		reasons = append(reasons, "incomplete_error")
	case c.Sig.Category == parse.CatUnknown || h.Sig.Category == parse.CatUnknown:
		reasons = append(reasons, "no_specific_error")
	case !c.Sig.Equivalent(h.Sig):
		reasons = append(reasons, "different_error")
		a, b := c.Sig, h.Sig
		if a.HTTPStatus != 0 && b.HTTPStatus != 0 && a.HTTPStatus != b.HTTPStatus {
			reasons = append(reasons, "different_http_status")
		}
		if a.Expected != "" && b.Expected != "" && a.Expected != b.Expected {
			reasons = append(reasons, "different_expected")
		}
		if a.Selector != "" && b.Selector != "" && a.Selector != b.Selector {
			reasons = append(reasons, "different_selector")
		}
	case !c.Sig.Specific():
		if c.Sig.Category == parse.CatTimeout {
			reasons = append(reasons, "generic_timeout")
		} else {
			reasons = append(reasons, "no_specific_error")
		}
	default:
		equivalent = true
		reasons = append(reasons, "same_error")
	}
	if conflict {
		reasons = append(reasons, "different_environment")
	}
	if equivalent && !conflict {
		if partial {
			reasons = append(reasons, "environment_partially_unknown")
			return Possible, reasons
		}
		return Strong, reasons
	}
	return Possible, reasons
}

var nextChecks = map[string]string{
	Strong:       "Open the matching evidence and compare the first failing step and recent changes.",
	Possible:     "Read both failures side by side; the evidence does not show they are the same.",
	None:         "The checked history does not explain this failure; reproduce the test locally.",
	Insufficient: "Obtain a complete log of a failed run and compare again.",
}

// Analyze returns one finding per distinct current failure.
func Analyze(current []parse.Failure, history []History) []Finding {
	findings := make([]Finding, 0, len(current))
	signal := false
	for _, h := range history {
		if len(h.Failures) > 0 && !h.Source.retry() {
			signal = true
		}
	}
	for _, c := range current {
		f := Finding{
			Test: Test{
				Runner: c.Runner,
				File:   redact.Text(c.File, "[redacted file]"),
				Title:  redact.Text(c.Title, "[redacted test name]"),
			},
			Error: ErrorInfo{
				Category:   c.Sig.Category,
				Type:       redact.Text(c.Sig.Type, "Error"),
				Operator:   redact.Text(c.Sig.Operator, ""),
				Expected:   plain(c.Sig.Expected),
				Observed:   plain(c.Sig.Actual),
				HTTPStatus: c.Sig.HTTPStatus,
			},
			Environment: parse.Env{
				OS: c.Env.OS, Conflict: c.Env.Conflict,
				Browser: c.Env.Browser,
				Project: redact.Text(c.Env.Project, "[redacted]"),
				Shard:   c.Env.Shard,
			},
			Frame:       redact.Text(c.Frame, "[redacted file]"),
			FrameLine:   c.FrameLine,
			Occurrences: c.Occurrences,
			Matches:     []Evidence{},
			Weak:        []Evidence{},
		}
		shared := false
		for _, h := range history {
			best := Evidence{Source: h.Source, Relation: None}
			for _, old := range h.Failures {
				rel, reasons := Compare(c, old)
				if len(reasons) > 1 && reasons[1] == "shared_frame_only" {
					shared = true
				}
				if rank(rel) > rank(best.Relation) {
					best.Relation, best.Reasons = rel, reasons
					best.Observed, best.Line = plain(old.Sig.Actual), old.FrameLine
				}
			}
			if best.Relation == Strong && h.Source.Relationship == RelUnknown {
				best.Relation = Possible
				best.Reasons = append(best.Reasons, "unknown_provenance")
			}
			if h.Source.retry() {
				if best.Relation != None {
					f.Retries = append(f.Retries, best)
				}
				continue
			}
			switch best.Relation {
			case Strong:
				f.Matches = append(f.Matches, best)
			case Possible:
				f.Weak = append(f.Weak, best)
			}
		}
		switch {
		case len(f.Matches) > 0:
			f.Relation, f.Reasons = Strong, f.Matches[0].Reasons
		case len(f.Weak) > 0:
			f.Relation, f.Reasons = Possible, f.Weak[0].Reasons
		case signal && shared:
			f.Relation, f.Reasons = None, []string{"different_test", "shared_frame_only"}
		case signal:
			f.Relation, f.Reasons = None, []string{"no_same_test"}
		case len(f.Retries) > 0:
			f.Relation, f.Reasons = Insufficient, []string{"retry_only"}
		case len(history) == 0:
			f.Relation, f.Reasons = Insufficient, []string{"no_history_checked"}
		default:
			f.Relation, f.Reasons = Insufficient, []string{"no_failure_signal_in_history"}
		}
		f.Counts = count(f.Matches, len(f.Weak))
		for _, e := range f.Retries {
			if e.Relation == Strong && e.Relationship == RelAttempt {
				f.Counts.SameRunAttempts++
			}
		}
		f.NextCheck = nextChecks[f.Relation]
		if f.Relation == Strong && c.Sig.Ordering() {
			f.NextCheck = "Compare the observed values and runner load against the limit."
		}
		findings = append(findings, f)
	}
	sort.SliceStable(findings, func(i, j int) bool {
		a, b := findings[i].Test, findings[j].Test
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Title < b.Title
	})
	return findings
}

func count(matches []Evidence, possible int) Counts {
	c := Counts{StrongJobs: len(matches), PossibleJobs: possible}
	prs := map[int]bool{}
	for _, m := range matches {
		switch m.Relationship {
		case RelOtherPR:
			if m.PR > 0 {
				prs[m.PR] = true
			}
		case RelBase:
			c.BaseBranchJobs++
		case RelSamePR:
			c.SamePRJobs++
		case RelLocal:
			// Local files have no PR association.
		default:
			c.OtherJobs++
		}
	}
	c.OtherPRs = len(prs)
	return c
}
