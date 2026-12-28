// Package github performs a read-only, bounded investigation through gh.
package github

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// JobRef is a validated GitHub.com job location.
type JobRef struct {
	Owner, Repo  string
	RunID, JobID int64
}

// URL returns the canonical job URL, built only from validated parts.
func (r JobRef) URL() string { return jobURL(r.Owner, r.Repo, r.RunID, r.JobID) }

func jobURL(owner, repo string, run, job int64) string {
	return fmt.Sprintf("https://github.com/%s/%s/actions/runs/%d/job/%d", owner, repo, run, job)
}

var (
	ownerRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9\-]{0,38}$`)
	repoRe     = regexp.MustCompile(`^[A-Za-z0-9._\-]{1,100}$`)
	idRe       = regexp.MustCompile(`^[1-9]\d{0,17}$`)
	fragmentRe = regexp.MustCompile(`^step:\d{1,10}(?::\d{1,10})?$`)
	prRe       = regexp.MustCompile(`^pr=\d{1,10}$`)
)

// ErrBadURL is returned for anything but a canonical job URL. It never
// includes the input, which may carry credentials or signatures.
var ErrBadURL = errors.New("expected https://github.com/OWNER/REPO/actions/runs/RUN_ID/job/JOB_ID")

// ParseJobURL validates a job URL.
func ParseJobURL(raw string) (JobRef, error) {
	var ref JobRef
	if strings.ContainsAny(raw, "\\ \t\r\n") {
		return ref, ErrBadURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.Opaque != "" {
		return ref, ErrBadURL
	}
	if u.ForceQuery || (u.Fragment != "" && (!fragmentRe.MatchString(u.Fragment) || u.RawFragment != "")) {
		return ref, ErrBadURL
	}
	if u.RawQuery != "" && !prRe.MatchString(u.RawQuery) {
		return ref, ErrBadURL
	}
	p := u.EscapedPath()
	if strings.Contains(p, "%") {
		return ref, ErrBadURL
	}
	s := strings.Split(p, "/")
	if len(s) != 8 || s[0] != "" || s[3] != "actions" || s[4] != "runs" || s[6] != "job" {
		return ref, ErrBadURL
	}
	if !ownerRe.MatchString(s[1]) || !repoRe.MatchString(s[2]) || s[2] == "." || s[2] == ".." ||
		!idRe.MatchString(s[5]) || !idRe.MatchString(s[7]) {
		return ref, ErrBadURL
	}
	ref.Owner, ref.Repo = s[1], s[2]
	ref.RunID, _ = strconv.ParseInt(s[5], 10, 64)
	ref.JobID, _ = strconv.ParseInt(s[7], 10, 64)
	return ref, nil
}
