// Package redact decides whether a log-derived string is safe to show.
// It is a second line of defence: reports never contain raw log lines.
package redact

import (
	"regexp"
	"strings"
	"unicode"
)

var patterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(?:^|\s)--?(?:password|passwd|token|api[_-]?key|secret|auth(?:orization)?)\s+\S+`),
	regexp.MustCompile(`(?i)["'](?:password|passwd|token|access[_-]?token|authorization|cookie|api[_-]?key|secret)["']\s*:\s*\S+`),
	regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{6,}`),
	regexp.MustCompile(`github_pat_[A-Za-z0-9_]{6,}`),
	regexp.MustCompile(`\bsk[-_][A-Za-z0-9_\-]{8,}`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{12,}`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{6,}\.[A-Za-z0-9_\-]{4,}`),
	regexp.MustCompile(`(?i)(?:\bauth|cookie|token|secret|passwd|password|api[_\-]?key|authorization|credential|signature|\bsig)s?\s*[:=]\s*\S+`),
	regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._\-]{8,}`),
	regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.\-]*://\S+`),
	regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`),
	regexp.MustCompile(`(?i)secret[_\-][A-Za-z0-9_\-]{3,}`),
}

var longToken = regexp.MustCompile(`[A-Za-z0-9+=_\-]{24,}`)

// Safe reports whether s contains nothing that looks like a credential.
func Safe(s string) bool {
	if strings.Contains(s, "##[") || strings.Contains(s, "::") || strings.IndexFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp)
	}) >= 0 {
		return false
	}
	for _, p := range patterns {
		if p.MatchString(s) {
			return false
		}
	}
	for _, tok := range longToken.FindAllString(s, -1) {
		digits, letters := 0, 0
		for _, r := range tok {
			if unicode.IsDigit(r) {
				digits++
			} else if unicode.IsLetter(r) {
				letters++
			}
		}
		if digits >= 4 && letters >= 4 {
			return false
		}
	}
	return true
}

// Text returns a printable, length-capped copy of s, or fallback if s is unsafe.
func Text(s, fallback string) string {
	if s == "" {
		return ""
	}
	if !Safe(s) {
		return fallback
	}
	runes := []rune(s)
	if len(runes) > 200 {
		return string(runes[:200]) + "..."
	}
	return s
}
