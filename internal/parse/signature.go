package parse

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Failure categories.
const (
	CatAssertion = "assertion"
	CatHTTP      = "http_status"
	CatTimeout   = "timeout"
	CatType      = "type_error"
	CatException = "exception"
	CatUnknown   = "unknown"
)

// Signature holds the stable structural signals of a failure.
type Signature struct {
	Incomplete bool
	Category   string
	Type       string
	Operator   string
	Expected   string
	Actual     string // observed value; ignored when Operator is an ordering
	HTTPStatus int
	Selector   string
	Detail     string
}

// Ordering reports whether the observed value is a measurement against a bound.
func (s Signature) Ordering() bool {
	switch s.Operator {
	case "less_than", "less_than_or_equal_to", "greater_than", "greater_than_or_equal_to",
		"above", "below", "at_most", "at_least", "close_to",
		"toBeLessThan", "toBeLessThanOrEqual", "toBeGreaterThan", "toBeGreaterThanOrEqual", "toBeCloseTo":
		return true
	}
	return false
}

// Specific reports whether the signature is precise enough for a strong match.
func (s Signature) Specific() bool {
	if s.Incomplete {
		return false
	}
	switch s.Category {
	case CatUnknown:
		return false
	case CatTimeout:
		return s.Selector != ""
	}
	if genericRe.MatchString(s.Detail) && s.Operator == "" {
		return false
	}
	if s.Category == CatAssertion && s.Operator != "" && s.Expected == "" {
		// A locator matcher can identify its subject without an expected
		// operand. An ordering assertion always needs its bound.
		switch strings.TrimPrefix(s.Operator, "not_") {
		case "toBeVisible", "toBeHidden", "toBeAttached", "toBeEnabled", "toBeDisabled",
			"toBeChecked", "toBeEditable", "toBeEmpty", "toBeFocused", "toBeInViewport":
			return s.Selector != ""
		}
		return false
	}
	return s.Operator != "" || s.Detail != "" || s.HTTPStatus != 0
}

// Use comparable fields directly so matching never builds a temporary copy
// of potentially large multi-line assertion diffs.
func (s Signature) key() Signature {
	if s.Ordering() {
		s.Actual = ""
	}
	return s
}

// Equivalent compares everything except observed measurements and line numbers.
func (s Signature) Equivalent(o Signature) bool { return s.key() == o.key() }

const number = `-?\d[\d_]*(?:\.\d+)?(?:e[+\-]?\d+)?`

var (
	genericRe     = regexp.MustCompile(`(?i)^(?:(?:test |request |operation )?(?:failed|failure|error|timeout|timed out|exception|unknown|boom|something went wrong)[.!]?|.*(?:exit code \d+|timed out|timeout).*?)$`)
	errRe         = regexp.MustCompile(`^\s*(?:Caused by:\s*)?((?:[A-Z]\w{0,40})?(?:Error|Exception))(?:\s*\[\w+\])?:\s*(.*)$`)
	testTimeoutRe = regexp.MustCompile(`Test (?:timeout of|timed out in) (\d+)\s?ms`)
	cmpRe         = regexp.MustCompile(`^(?:(.*?):\s+)?expected (` + number + `) to be (less than or equal to|less than|greater than or equal to|greater than|above|below|at most|at least|close to) (` + number + `)(.*)$`)
	eqRe          = regexp.MustCompile(`^(?:(.*?):\s+)?expected (.+?) to (not )?(deeply equal|strictly equal|be|equal|contain|include|match|have)\b\s*(.*?)(?:\s+//.*)?$`)
	matcherRe     = regexp.MustCompile(`expect(?:\.soft|\.poll)?\([^)]*\)\.(not\.)?(to\w+)`)
	actionRe      = regexp.MustCompile(`^([a-zA-Z]+\.[a-zA-Z]+): Timeout (\d+)ms exceeded`)
	httpRe        = regexp.MustCompile(`(?i)\b(?:HTTP(?:/[\d.]+)?|status(?:\s*code)?)\s*[:=]?\s*([1-5]\d\d)\b`)
	locatorRe     = regexp.MustCompile(`^\s*Locator:\s*(.+)$`)
	waitingRe     = regexp.MustCompile(`waiting for ((?:locator|getBy\w+|selector)\b.*)$`)
	expectedRe    = regexp.MustCompile(`^\s*Expected(?: string| pattern| substring| value)?:\s*(.+)$`)
	receivedRe    = regexp.MustCompile(`^\s*Received(?: string| value)?:\s*(.+)$`)
	limitRe       = regexp.MustCompile(`^\s*Timeout:\s*(\d+)\s?ms`)
	codeFrameRe   = regexp.MustCompile(`^\s*>?\s*\d*\s*\|`)
	frameRe       = regexp.MustCompile(`((?:file://)?/?(?:[A-Za-z]:)?[^\s():]+\.[cm]?[jt]sx?):(\d+)`)
)

func isStack(t string) bool { return strings.HasPrefix(t, "❯") || strings.HasPrefix(t, "at ") }

func frame(lines []string) (string, int) {
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if !isStack(t) || strings.Contains(t, "node_modules") || strings.Contains(t, "node:") {
			continue
		}
		if m := frameRe.FindStringSubmatch(t); m != nil {
			n, _ := strconv.Atoi(m[2])
			return NormalizePath(m[1]), n
		}
	}
	return "", 0
}

// signature reads the first error of a failure block.
func signature(lines []string) (Signature, string, int) {
	file, line := frame(lines)
	s := Signature{Category: CatUnknown, Incomplete: slices.Contains(lines, discardedLine)}
	start, msg := -1, ""
	for i, l := range lines {
		if m := errRe.FindStringSubmatch(l); m != nil {
			start, s.Type, msg = i, m[1], m[2]
			break
		}
		if testTimeoutRe.MatchString(l) {
			start, msg = i, strings.TrimSpace(l)
			break
		}
	}
	if start < 0 {
		return s, file, line
	}

	// Message continuation lines.
	for i := start + 1; i < len(lines) && i <= start+6; i++ {
		t := strings.TrimSpace(lines[i])
		if t == "" || isStack(t) || codeFrameRe.MatchString(lines[i]) || strings.HasPrefix(t, "- ") ||
			strings.HasPrefix(t, "+ ") || strings.HasPrefix(t, "Expected") || strings.HasPrefix(t, "Received") ||
			strings.HasPrefix(t, "Locator:") || strings.HasPrefix(t, "Call log:") {
			break
		}
		msg += " " + t
	}

	// Structured fields that may follow blank lines.
	var expected, received, limit string
	var diff []string
	inDiff := false
	for _, l := range lines[start:] {
		t := strings.TrimSpace(l)
		if isStack(t) || codeFrameRe.MatchString(l) {
			inDiff = false
			continue
		}
		if m := locatorRe.FindStringSubmatch(l); m != nil && s.Selector == "" {
			s.Selector = strings.TrimSpace(m[1])
		}
		if m := waitingRe.FindStringSubmatch(l); m != nil && s.Selector == "" {
			s.Selector = strings.TrimSpace(m[1])
		}
		if m := expectedRe.FindStringSubmatch(l); m != nil && expected == "" && !inDiff {
			expected = strings.TrimSpace(m[1])
		}
		if m := receivedRe.FindStringSubmatch(l); m != nil && received == "" && !inDiff {
			received = strings.TrimSpace(m[1])
		}
		if m := limitRe.FindStringSubmatch(l); m != nil && limit == "" {
			limit = m[1]
		}
		if strings.HasPrefix(t, "- Expected") {
			inDiff = true
			continue
		}
		if inDiff && (strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "+ ")) &&
			!strings.HasPrefix(t, "+ Received") {
			diff = append(diff, t)
		}
	}
	msg = strings.TrimSpace(msg)
	if m := httpRe.FindStringSubmatch(msg); m != nil {
		s.HTTPStatus, _ = strconv.Atoi(m[1])
	}

	if m := cmpRe.FindStringSubmatch(msg); m != nil {
		s.Category = CatAssertion
		s.Detail = normalize(m[1] + " " + m[5])
		s.Actual, s.Operator, s.Expected = m[2], strings.ReplaceAll(m[3], " ", "_"), m[4]
	} else if m := eqRe.FindStringSubmatch(msg); m != nil {
		s.Category = CatAssertion
		s.Actual = m[2]
		s.Operator = strings.ReplaceAll(m[3]+m[4], " ", "_")
		s.Expected = m[5]
		s.Detail = strings.TrimSpace(normalize(m[1]) + " " + strings.Join(diff, "\n"))
	} else if m := matcherRe.FindStringSubmatch(msg); m != nil {
		s.Category = CatAssertion
		s.Operator = m[2]
		if m[1] != "" {
			s.Operator = "not_" + m[2]
		}
		s.Expected, s.Actual = expected, received
		s.Detail = normalize(msg) + " " + strings.Join(diff, "\n")
		for _, l := range lines[start+1:] {
			if isStack(strings.TrimSpace(l)) {
				break
			}
			if errRe.MatchString(l) {
				s.Detail += " " + normalize(l)
				break
			}
		}
		if limit != "" {
			s.Detail = strings.TrimSpace("timeout=" + limit + "ms " + s.Detail)
		}
	} else if m := actionRe.FindStringSubmatch(msg); m != nil {
		s.Category, s.Operator, s.Expected = CatTimeout, m[1], m[2]
	} else if m := testTimeoutRe.FindStringSubmatch(msg); m != nil {
		s.Category, s.Operator, s.Expected = CatTimeout, "test_timeout", m[1]
	} else {
		switch {
		case s.HTTPStatus != 0:
			s.Category = CatHTTP
		case s.Type == "TypeError":
			s.Category = CatType
		case s.Type == "AssertionError":
			s.Category = CatAssertion
		case s.Type == "TimeoutError":
			s.Category = CatTimeout
		default:
			s.Category = CatException
		}
		s.Detail = normalize(msg)
	}
	return s, file, line
}
