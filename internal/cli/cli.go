// Package cli parses arguments and maps outcomes to exit codes.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/SuhelMulla22/gh-failtrail/internal/github"
	"github.com/SuhelMulla22/gh-failtrail/internal/match"
	"github.com/SuhelMulla22/gh-failtrail/internal/parse"
	"github.com/SuhelMulla22/gh-failtrail/internal/report"
)

// Exit codes.
const (
	ExitOK    = 0
	ExitFatal = 1
	ExitUsage = 2
)

const usage = `gh failtrail: has this GitHub Actions test failure happened before?

Usage:
  gh failtrail demo [--format text|json|markdown]
  gh failtrail compare EARLIER.log CURRENT.log [--format text|json|markdown]
  gh failtrail JOB_URL [--format text|json|markdown] [--runs N] [--logs N] [--issues]
  gh failtrail --help | --version

JOB_URL: https://github.com/OWNER/REPO/actions/runs/RUN_ID/job/JOB_ID

Options:
  --format   output format (default text)
  --runs N   earlier same-workflow runs to consider, 1-100 (default 20)
  --logs N   historical job logs to download, 0-20 (default 5)
  --issues   also search this repository's issues (sends a test name to GitHub)

Exit status: 0 analysis finished, 1 read or API failure, 2 invalid usage.
Supports Vitest and Playwright. demo and compare run offline.
Examples:
  gh failtrail demo
  gh failtrail compare before.log after.log --format json
  gh failtrail https://github.com/owner/repo/actions/runs/123/job/456 --logs 3
Use gh auth login --hostname github.com before investigating jobs.
`

// Deps are the injected side effects.
type Deps struct {
	Transport github.Transport
	Version   string
}

type options struct {
	format  string
	runs    int
	logs    int
	issues  bool
	help    bool
	version bool
	args    []string
	remote  bool
}

var flagNameRe = regexp.MustCompile(`^-{1,2}[a-z][a-z\-]{0,20}$`)

// parseArgs accepts flags before or after positional arguments.
func parseArgs(args []string) (options, error) {
	o := options{format: "text", runs: github.DefaultRuns, logs: github.DefaultLogs}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			o.args = append(o.args, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "-") {
			o.args = append(o.args, a)
			continue
		}
		name, value, hasValue := strings.Cut(a, "=")
		switch name {
		case "--help", "-h":
			if hasValue {
				return o, errors.New("--help takes no value")
			}
			o.help = true
		case "--version":
			if hasValue {
				return o, errors.New("--version takes no value")
			}
			o.version = true
		case "--issues":
			if hasValue {
				return o, errors.New("--issues takes no value")
			}
			o.issues, o.remote = true, true
		case "--format", "--runs", "--logs":
			if !hasValue {
				if i+1 >= len(args) {
					return o, fmt.Errorf("%s needs a value", name)
				}
				i++
				value = args[i]
			}
			if name == "--format" {
				if value != "text" && value != "json" && value != "markdown" {
					return o, errors.New("--format must be text, json or markdown")
				}
				o.format = value
				continue
			}
			lo, hi := 1, github.MaxRuns
			if name == "--logs" {
				lo, hi = 0, github.MaxLogs
			}
			n, err := strconv.Atoi(value)
			if err != nil || n < lo || n > hi {
				return o, fmt.Errorf("%s must be a number from %d to %d", name, lo, hi)
			}
			if name == "--runs" {
				o.runs = n
			} else {
				o.logs = n
			}
			o.remote = true
		default:
			if flagNameRe.MatchString(name) {
				return o, fmt.Errorf("unknown flag %s", name)
			}
			return o, errors.New("unknown flag")
		}
	}
	return o, nil
}

// Run executes one invocation and returns the exit status.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer, d Deps) int {
	usageError := func(msg string) int {
		fmt.Fprintf(stderr, "failtrail: %s\nRun 'gh failtrail --help' for usage.\n", msg)
		return ExitUsage
	}
	o, err := parseArgs(args)
	if err != nil {
		return usageError(err.Error())
	}
	switch {
	case o.help:
		fmt.Fprint(stdout, usage)
		return ExitOK
	case o.version:
		fmt.Fprintf(stdout, "gh-failtrail %s\n", d.Version)
		return ExitOK
	case len(o.args) == 0:
		return usageError("missing job URL or command")
	}

	var r report.Report
	if o.args[0] == "demo" {
		if len(o.args) != 1 || o.remote {
			return usageError("demo takes only --format")
		}
		sample := func(v string) parse.Result {
			return parse.Parse([]byte("FAIL src/parser.test.ts > parser > large input\nAssertionError: expected " + v + " to be less than 250\n"))
		}
		r = localReport(sample("257.3"), sample("327.5"), nil, false)
	} else if o.args[0] == "compare" {
		if len(o.args) != 3 {
			return usageError("compare needs exactly two log files")
		}
		if o.remote {
			return usageError("--runs, --logs and --issues apply only to job URLs")
		}
		r, err = compare(o.args[1], o.args[2], stderr)
	} else {
		if len(o.args) != 1 {
			return usageError("expected one job URL")
		}
		ref, uerr := github.ParseJobURL(o.args[0])
		if uerr != nil {
			return usageError("invalid job URL: " + uerr.Error())
		}
		r, err = investigate(ctx, d.Transport, ref, o)
	}
	if err != nil {
		fmt.Fprintf(stderr, "failtrail: %s\n", err)
		return ExitFatal
	}
	if ctx.Err() != nil && len(o.args) > 0 && (o.args[0] == "compare" || o.args[0] == "demo") {
		fmt.Fprintln(stderr, "failtrail: analysis canceled")
		return ExitFatal
	}
	if err := report.Write(stdout, o.format, r); err != nil {
		fmt.Fprintln(stderr, "failtrail: cannot write output")
		return ExitFatal
	}
	return ExitOK
}

// readLog keeps the last parse.MaxInput bytes of a file. Errors never echo
// file contents or paths.
func readLog(path, which string) ([]byte, bool, error) {
	fail := func(err error) ([]byte, bool, error) {
		reason := "read error"
		switch {
		case errors.Is(err, fs.ErrNotExist):
			reason = "file not found"
		case errors.Is(err, fs.ErrPermission):
			reason = "permission denied"
		}
		return nil, false, fmt.Errorf("cannot read the %s log: %s", which, reason)
	}
	f, err := os.Open(path)
	if err != nil {
		return fail(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return fail(err)
	}
	if !info.Mode().IsRegular() {
		return fail(errors.New("directory"))
	}
	truncated := false
	if info.Size() > parse.MaxInput {
		if _, err := f.Seek(-parse.MaxInput, io.SeekEnd); err != nil {
			return fail(err)
		}
		truncated = true
	}
	data, err := io.ReadAll(io.LimitReader(f, parse.MaxInput))
	if err != nil {
		return fail(err)
	}
	return data, truncated, nil
}

func compare(earlierPath, currentPath string, stderr io.Writer) (report.Report, error) {
	var r report.Report
	var results [2]parse.Result
	partial := false
	var limitations []string
	for k, in := range []struct{ path, name string }{{earlierPath, "earlier"}, {currentPath, "current"}} {
		data, truncated, err := readLog(in.path, in.name)
		if err != nil {
			return r, err
		}
		results[k] = parse.Parse(data)
		if truncated {
			results[k].Warnings = append(results[k].Warnings, parse.WarnTruncated)
		}
		for _, w := range results[k].Warnings {
			msg := in.name + "_log_" + w
			limitations = append(limitations, msg)
			fmt.Fprintf(stderr, "failtrail: warning: %s\n", msg)
			partial = true
		}
	}
	return localReport(results[0], results[1], limitations, partial), nil
}
func localReport(earlier, current parse.Result, limitations []string, partial bool) report.Report {
	history := []match.History{{
		Source:   match.Source{Label: "earlier log", Relationship: match.RelLocal},
		Failures: earlier.Failures,
	}}
	r := report.Report{
		SchemaVersion: 1,
		Findings:      match.Analyze(current.Failures, history),
		Coverage:      report.Coverage{Checked: 1},
		Limitations:   limitations,
	}
	if len(earlier.Failures) == 0 {
		r.Coverage.WithoutSignal = 1
		r.Limitations = append(r.Limitations, "earlier_log_has_no_recognized_failure")
	}
	r.Status = report.Status(r.Findings, partial)
	return r
}

func investigate(ctx context.Context, tr github.Transport, ref github.JobRef, o options) (report.Report, error) {
	var r report.Report
	inv, err := github.Investigate(ctx, tr, ref, github.Options{Runs: o.runs, Logs: o.logs, Issues: o.issues})
	if err != nil {
		return r, err
	}
	withoutSignal := 0
	for _, h := range inv.History {
		if len(h.Failures) == 0 {
			withoutSignal++
		}
	}
	target := inv.Target
	r = report.Report{
		SchemaVersion: 1,
		Findings:      match.Analyze(inv.Current, inv.History),
		Coverage: report.Coverage{
			Metadata: inv.Metadata, Logs: inv.Logs, Checked: len(inv.History),
			Unavailable:    inv.Unavailable,
			RunsConsidered: inv.RunsConsidered,
			WithoutSignal:  withoutSignal,
			Skipped:        report.Skips(inv.Skipped),
		},
		Target:          &target,
		LaterReruns:     inv.LaterReruns,
		PotentialIssues: inv.Issues,
		Limitations:     inv.Limitations,
	}
	if withoutSignal > 0 {
		r.Limitations = append(r.Limitations, "some_checked_logs_had_no_recognized_failure")
	}
	r.Status = report.Status(r.Findings, inv.Partial)
	return r, nil
}
