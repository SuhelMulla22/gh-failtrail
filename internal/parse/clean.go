package parse

import (
	"bytes"
	"path"
	"regexp"
	"strings"
)

// Input bounds. Go's regexp engine is linear, so these also bound CPU use.
const (
	MaxInput = 16 << 20
	MaxLine  = 4096
	// Input NULs are replaced below, so this cannot collide with a real line.
	discardedLine = "\x00"
)

// Warning codes.
const (
	WarnTruncated   = "input_truncated"
	WarnLongLines   = "long_lines_truncated"
	WarnFailureCap  = "failure_cap_reached"
	WarnEnvConflict = "conflicting_environment_values"
)

var (
	ansiRe      = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)|\x1b.|\\^\\[\\[[0-9;]*m")
	stampRe     = regexp.MustCompile(`^(?:[^\t]*\t[^\t]*\t)?\x{FEFF}?\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?Z ?`)
	workspaceRe = regexp.MustCompile(`(?:file://)?/?(?:/home/runner/work|/Users/runner/work|/__w|[A-Za-z]:/a)/[^/\s]+/[^/\s]+/`)
	winPathRe   = regexp.MustCompile(`(?:[A-Za-z]:\\)?(?:[\w.\-]+\\)+[\w.\-]+\.\w{1,5}`)
	tempRe      = regexp.MustCompile(`(?:/tmp|/var/folders|[A-Za-z]:/Users/[^/\s]+/AppData/Local/Temp)/[^\s'":)]+`)
	uuidRe      = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	addrRe      = regexp.MustCompile(`\b0x[0-9a-fA-F]{6,}\b`)
	isoRe       = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?Z?`)
	elapsedRe   = regexp.MustCompile(`(?i)\btook \d+(?:\.\d+)?\s?m?s\b|\(\d+(?:\.\d+)?\s?ms\)`)
	lineColRe   = regexp.MustCompile(`(\.[cm]?[jt]sx?):\d+(?::\d+)?`)
	portRe      = regexp.MustCompile(`(localhost|127\.0\.0\.1):\d+`)
)

// cleanLines strips terminal codes, CRLF and GitHub timestamp prefixes.
func cleanLines(data []byte) (lines []string, warnings []string) {
	if len(data) > MaxInput {
		data = data[len(data)-MaxInput:]
		warnings = append(warnings, WarnTruncated)
	}
	// Avoid millions of empty strings on newline-heavy inputs.
	const maxLines = 150000
	if extra := bytes.Count(data, []byte{'\n'}) - maxLines; extra > 0 {
		for ; extra > 0; extra-- {
			data = data[bytes.IndexByte(data, '\n')+1:]
		}
		warnings = append(warnings, "line_cap_reached")
	}
	long := false
	for len(data) > 0 {
		var raw []byte
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			raw, data = data[:i], data[i+1:]
		} else {
			raw, data = data, nil
		}
		if len(raw) > MaxLine {
			lines = append(lines, discardedLine)
			long = true
			continue
		}
		s := strings.ToValidUTF8(string(raw), "")
		if strings.ContainsAny(s, "\x1b^") {
			s = ansiRe.ReplaceAllString(s, "")
		}
		s = strings.ReplaceAll(s, "\x00", "\uFFFD")
		s = strings.TrimRight(s, "\r")
		s = stampRe.ReplaceAllString(s, "")
		s = strings.TrimPrefix(s, "\ufeff")
		lines = append(lines, s)
	}
	if long {
		warnings = append(warnings, WarnLongLines)
	}
	return lines, warnings
}

// NormalizePath turns a runner path into a project-relative slash path.
func NormalizePath(p string) string {
	name, _ := normalizePath(p)
	return name
}

// The fallback basename is suitable for display but cannot prove identity.
func normalizePath(p string) (string, bool) {
	p = strings.ReplaceAll(p, `\`, "/")
	p = strings.TrimPrefix(p, "file://")
	p = workspaceRe.ReplaceAllString(p, "")
	if strings.HasPrefix(p, "/") || (len(p) > 2 && p[1] == ':') {
		// Unknown absolute location: keep only the file name.
		return path.Base(p), true
	}
	return strings.TrimPrefix(p, "./"), false
}

// normalize removes volatile noise while keeping thresholds and codes.
func normalize(s string) string {
	s = winPathRe.ReplaceAllStringFunc(s, func(m string) string { return strings.ReplaceAll(m, `\`, "/") })
	s = tempRe.ReplaceAllString(s, "<tmp>")
	s = workspaceRe.ReplaceAllString(s, "")
	s = uuidRe.ReplaceAllString(s, "<id>")
	s = addrRe.ReplaceAllString(s, "<addr>")
	s = isoRe.ReplaceAllString(s, "<time>")
	s = elapsedRe.ReplaceAllString(s, "<elapsed>")
	s = lineColRe.ReplaceAllString(s, "$1")
	s = portRe.ReplaceAllString(s, "$1:<port>")
	return strings.Join(strings.Fields(s), " ")
}
