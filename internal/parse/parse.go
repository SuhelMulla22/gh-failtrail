// Package parse turns untrusted CI log text into structured test failures.
package parse

import (
	"regexp"
	"strings"
)

const (
	maxFailures  = 50
	maxBodyLines = 200
)

// Env is the environment explicitly visible in a log.
type Env struct {
	Conflict bool   `json:"conflict,omitempty"`
	OS       string `json:"os,omitempty"`
	Browser  string `json:"browser,omitempty"`
	Project  string `json:"project,omitempty"`
	Shard    string `json:"shard,omitempty"`
}

// Failure is one distinct test failure within a job.
type Failure struct {
	Runner        string
	File          string
	Title         string
	Sig           Signature
	Frame         string
	FrameLine     int
	Env           Env
	Occurrences   int
	PathUncertain bool
	reporterTitle string
}

// Key is the test identity.
func (f Failure) Key() string {
	title := f.Title
	if f.reporterTitle != "" {
		title = f.reporterTitle
	}
	return f.File + "\x00" + title
}

// Result is everything extracted from one log.
type Result struct {
	Failures []Failure
	Warnings []string
}

var (
	// Capture the optional project before the path so that spaces in either
	// field never become part of the other field.
	vitestRe   = regexp.MustCompile(`^\s{0,8}FAIL\s+(?:\|([^|]+)\|\s+|\[([^\]]+)\]\s+)?([^|>]+?\.[cm]?[jt]sx?)\s+(?:>\s+(.+?)|\[\s[^\]]*\])\s*$`)
	pwRe       = regexp.MustCompile(`^\s*\d+\)\s+(?:\[([^\]]{1,40})\]\s+›\s+)?([^›]+?\.[cm]?[jt]sx?):\d+:\d+\s+›\s+(.+?)\s*$`)
	retryRe    = regexp.MustCompile(`^\s*Retry #\d+`)
	retrySufRe = regexp.MustCompile(`\s+\(retry #\d+\)$`)
	summaryRe  = regexp.MustCompile(`^\s*\d+ (?:failed|passed|flaky|skipped)\b`)
	browserRe  = regexp.MustCompile(`(?i)chromium|firefox|webkit|chrome|edge|safari`)

	osLineRe    = regexp.MustCompile(`(?i)^\s*(?:RUNNER_OS|runner\.os|matrix\.os|MATRIX_OS|os)\s*[:=]\s*['"]?((?:ubuntu|linux|windows|win32|macos|darwin|osx)[\w.\-]*)['"]?\s*$`)
	imageRe     = regexp.MustCompile(`(?i)^\s*Image:\s*((?:ubuntu|windows|macos)[\w.\-]*)\s*$`)
	shardFlagRe = regexp.MustCompile(`--shard[= ](\d{1,3}/\d{1,3})`)
	shardLineRe = regexp.MustCompile(`(?i)^\s*(?:matrix\.)?shard(?:_index)?\s*[:=]\s*['"]?(\d{1,3}(?:/\d{1,3})?)['"]?\s*$`)
)

type header struct {
	runner, file, title, label, reporterTitle string
	pathUncertain                             bool
}

func vitestHeader(line string) (header, bool) {
	m := vitestRe.FindStringSubmatch(line)
	if m == nil {
		return header{}, false
	}
	file, uncertain := normalizePath(m[3])
	h := header{runner: "vitest", file: file, pathUncertain: uncertain, label: strings.TrimSpace(m[1] + m[2])}
	if m[4] != "" {
		parts := strings.Split(m[4], " > ")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		h.title = strings.Join(parts, " > ")
	} else {
		h.title = "(file failed to load)"
	}
	return h, true
}

func playwrightHeader(line string) (header, bool) {
	m := pwRe.FindStringSubmatch(line)
	if m == nil {
		return header{}, false
	}
	title := strings.TrimRight(m[3], "─ ")
	title = retrySufRe.ReplaceAllString(title, "")
	title = strings.TrimRight(title, "─ ")
	// Preserve separators for identity. A literal " > " can occur in a title.
	file, uncertain := normalizePath(m[2])
	return header{runner: "playwright", file: file, pathUncertain: uncertain, reporterTitle: title, title: strings.ReplaceAll(title, " › ", " > "), label: m[1]}, true
}

func boundary(line string) bool {
	if _, ok := vitestHeader(line); ok {
		return true
	}
	if _, ok := playwrightHeader(line); ok {
		return true
	}
	t := strings.TrimSpace(line)
	return strings.Contains(t, "⎯⎯⎯") ||
		strings.HasPrefix(t, "Test Files ") ||
		strings.HasPrefix(t, "Tests  ") ||
		strings.HasPrefix(t, "##[error]Process completed") ||
		strings.HasPrefix(t, "##[group]") ||
		summaryRe.MatchString(t)
}

func body(lines []string, start int) ([]string, int, bool) {
	end := start
	for end < len(lines) && end-start < maxBodyLines && !boundary(lines[end]) {
		end++
	}
	return lines[start:end], end, end < len(lines) && end-start == maxBodyLines && !boundary(lines[end])
}

func normalizeOS(v string) string {
	v = strings.ToLower(v)
	switch {
	case strings.Contains(v, "darwin"), strings.Contains(v, "mac"), strings.Contains(v, "osx"):
		return "macos"
	case strings.Contains(v, "win"):
		return "windows"
	case strings.Contains(v, "ubuntu"), strings.Contains(v, "linux"):
		return "linux"
	}
	return ""
}

func scanEnv(lines []string) (Env, bool) {
	oses, shards := map[string]bool{}, map[string]bool{}
	for i, l := range lines {
		if m := osLineRe.FindStringSubmatch(l); m != nil {
			oses[normalizeOS(m[1])] = true
		}
		if m := imageRe.FindStringSubmatch(l); m != nil {
			oses[normalizeOS(m[1])] = true
		}
		if strings.TrimSpace(l) == "##[group]Operating System" && i+1 < len(lines) {
			if v := normalizeOS(lines[i+1]); v != "" {
				oses[v] = true
			}
		}
		for _, m := range shardFlagRe.FindAllStringSubmatch(l, -1) {
			shards[m[1]] = true
		}
		if m := shardLineRe.FindStringSubmatch(l); m != nil {
			shards[m[1]] = true
		}
	}
	var env Env
	only := func(set map[string]bool) string {
		if len(set) == 1 {
			for v := range set {
				return v
			}
		}
		return ""
	}
	env.OS, env.Shard = only(oses), only(shards)
	return env, len(oses) > 1 || len(shards) > 1
}

// dropRunGroups blanks the echoed script of each workflow step.
func dropRunGroups(lines []string) []string {
	out := make([]string, len(lines))
	inRun := false
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "##[group]Run "):
			inRun = true
		case inRun && strings.HasPrefix(l, "##[endgroup]"):
			inRun = false
		case !inRun:
			out[i] = l
		}
	}
	return out
}

// Parse extracts Vitest and Playwright failures from a log.
func Parse(data []byte) Result {
	raw, warnings := cleanLines(data)
	env, conflict := scanEnv(raw)
	if conflict {
		env.Conflict = true
		warnings = append(warnings, WarnEnvConflict)
	}
	lines := dropRunGroups(raw)
	var all []Failure
	truncated := false
	const maxRecords = 512
	add := func(h header, sig Signature, frame string, frameLine int) {
		if len(all) >= maxRecords {
			return
		}
		f := Failure{Runner: h.runner, File: h.file, Title: h.title, reporterTitle: h.reporterTitle, PathUncertain: h.pathUncertain, Sig: sig,
			Frame: frame, FrameLine: frameLine, Env: env, Occurrences: 1}
		f.Env.Project = h.label
		f.Env.Browser = strings.ToLower(browserRe.FindString(h.label))
		all = append(all, f)
	}
	for i := 0; i < len(lines); {
		if len(all) >= maxRecords {
			warnings = append(warnings, WarnFailureCap)
			break
		}
		if h, ok := vitestHeader(lines[i]); ok {
			// Vitest may list several tests above one shared error.
			group := []header{h}
			j := i + 1
			for j < len(lines) {
				if next, ok := vitestHeader(lines[j]); ok {
					if len(group)+len(all) < maxRecords {
						group = append(group, next)
					} else if len(warnings) == 0 || warnings[len(warnings)-1] != WarnFailureCap {
						warnings = append(warnings, WarnFailureCap)
					}
				} else if strings.TrimSpace(lines[j]) != "" {
					break
				}
				j++
			}
			b, end, cut := body(lines, j)
			sig, file, line := signature(b)
			sig.Incomplete = sig.Incomplete || cut
			truncated = truncated || cut
			for _, g := range group {
				add(g, sig, file, line)
			}
			i = end
			continue
		}
		if h, ok := playwrightHeader(lines[i]); ok {
			b, end, cut := body(lines, i+1)
			truncated = truncated || cut
			start := 0
			for k := range b {
				if retryRe.MatchString(b[k]) {
					if k > start {
						sig, file, line := signature(b[start:k])
						add(h, sig, file, line)
					}
					start = k + 1
				}
			}
			if start < len(b) || start == 0 {
				sig, file, line := signature(b[start:])
				sig.Incomplete = sig.Incomplete || cut
				add(h, sig, file, line)
			}
			i = end
			continue
		}
		i++
	}
	if truncated {
		warnings = append(warnings, "body_truncated")
	}
	failures := dedupe(all)
	if len(failures) > maxFailures {
		failures = failures[:maxFailures]
		warnings = append(warnings, WarnFailureCap)
	}
	return Result{Failures: failures, Warnings: warnings}
}

// dedupe collapses repeats and retries, preserving first-seen order.
func dedupe(in []Failure) []Failure {
	type testID struct {
		runner, test, project string
		uncertain             bool
	}
	identity := func(f Failure) testID { return testID{f.Runner, f.Key(), f.Env.Project, f.PathUncertain} }
	type record struct {
		testID
		sig Signature
	}
	known := make(map[testID]bool)
	for _, f := range in {
		if f.Sig.Category != CatUnknown {
			known[identity(f)] = true
		}
	}
	index := make(map[record]int)
	pending := make(map[testID]int)
	var out []Failure
	for _, f := range in {
		id := identity(f)
		if f.Sig.Category == CatUnknown && known[id] {
			pending[id]++
			continue
		}
		k := record{id, f.Sig.key()}
		if i, ok := index[k]; ok {
			out[i].Occurrences++
			continue
		}
		index[k] = len(out)
		out = append(out, f)
	}
	for i := range out {
		id := identity(out[i])
		out[i].Occurrences += pending[id]
		delete(pending, id)
	}
	return out
}
