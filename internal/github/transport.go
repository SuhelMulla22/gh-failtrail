package github

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

// Kind classifies an API failure without exposing response bodies.
type Kind string

// Failure kinds.
const (
	KindAuth      Kind = "auth"
	KindForbidden Kind = "forbidden"
	KindNotFound  Kind = "not_found"
	KindGone      Kind = "gone"
	KindRateLimit Kind = "rate_limited"
	KindServer    Kind = "server_error"
	KindTimeout   Kind = "timeout"
	KindCanceled  Kind = "canceled"
	KindNoGH      Kind = "gh_missing"
	KindTooLarge  Kind = "response_too_large"
	KindOther     Kind = "api_error"
)

var messages = map[Kind]string{
	KindAuth:      "GitHub authentication failed; run: gh auth login --hostname github.com",
	KindForbidden: "GitHub denied access; check that your gh account can read this repository's Actions",
	KindNotFound:  "not found on GitHub, or your gh account cannot see it",
	KindGone:      "the log has expired on GitHub",
	KindRateLimit: "GitHub rate limit reached; try again later",
	KindServer:    "GitHub returned a server error",
	KindTimeout:   "the GitHub request timed out",
	KindCanceled:  "canceled",
	KindNoGH:      "GitHub CLI (gh) was not found on PATH; see https://cli.github.com",
	KindTooLarge:  "the response exceeded the size limit",
	KindOther:     "the GitHub request failed",
}

// APIError carries only a classification.
type APIError struct{ Kind Kind }

func (e *APIError) Error() string { return messages[e.Kind] }

func kindOf(err error) Kind {
	var a *APIError
	if errors.As(err, &a) {
		return a.Kind
	}
	return KindOther
}

// Transport performs one GET. With isLog set, only the last limit bytes are
// kept and truncated reports whether anything was dropped.
type Transport interface {
	Get(ctx context.Context, path string, limit int, isLog bool) (data []byte, truncated bool, err error)
}

// GH is a Transport backed by the installed gh login.
type GH struct {
	Binary       string
	allowEscapes atomic.Bool
	// runAPI allows subprocess simulation in tests.
	runAPI func(context.Context, string, int, bool, bool) ([]byte, bool, string, error)
}

const hardLimit = 256 << 20

type capBuffer struct {
	limit     int
	tail      bool
	buf       []byte
	total     int
	truncated bool
}

var errRunaway = errors.New("output limit")

func (c *capBuffer) Write(p []byte) (int, error) {
	n := len(p)
	c.total += n
	if c.total > hardLimit {
		c.truncated = true
		return 0, errRunaway
	}
	if c.tail {
		c.buf = append(c.buf, p...)
		if len(c.buf) > 2*c.limit {
			c.buf = append(c.buf[:0], c.buf[len(c.buf)-c.limit:]...)
			c.truncated = true
		}
		return n, nil
	}
	if room := c.limit - len(c.buf); len(p) > room {
		p = p[:room]
		c.truncated = true
	}
	c.buf = append(c.buf, p...)
	return n, nil
}

func (c *capBuffer) bytes() []byte {
	if len(c.buf) > c.limit {
		c.truncated = true
		return c.buf[len(c.buf)-c.limit:]
	}
	return c.buf
}

// Get runs gh api with an explicit GET. No shell is involved.
func (g *GH) Get(ctx context.Context, path string, limit int, isLog bool) ([]byte, bool, error) {
	run := g.runAPI
	if run == nil {
		run = g.run
	}
	allow := isLog && g.allowEscapes.Load()
	data, truncated, stderr, err := run(ctx, path, limit, isLog, allow)
	if err != nil && isLog && !allow && ctx.Err() == nil && strings.TrimSpace(stderr) == "the response contains terminal escape sequences; pass --allow-escape-sequences to output it anyway" {
		// Newer gh refuses raw ANSI output unless asked. The log is kept in
		// memory and sanitized before anything is shown.
		data, truncated, stderr, err = run(ctx, path, limit, isLog, true)
		if err == nil {
			g.allowEscapes.Store(true)
		}
	}
	if err != nil {
		return nil, false, classify(ctx, err, stderr)
	}
	return data, truncated, nil
}

func (g *GH) run(ctx context.Context, path string, limit int, isLog, allow bool) ([]byte, bool, string, error) {
	bin := g.Binary
	if bin == "" {
		bin = "gh"
	}
	args := []string{"api", "--hostname", "github.com", "--method", "GET",
		"-H", "Accept: application/vnd.github+json",
		"-H", "X-GitHub-Api-Version: 2022-11-28"}
	if allow {
		args = append(args, "--allow-escape-sequences")
	}
	args = append(args, path)
	cmd := exec.CommandContext(ctx, bin, args...)
	var env []string
	for _, kv := range os.Environ() {
		// Debug output can contain signed download links.
		key, _, _ := strings.Cut(kv, "=")
		if !strings.EqualFold(key, "GH_DEBUG") && !strings.EqualFold(key, "DEBUG") && !strings.EqualFold(key, "GH_FORCE_TTY") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1")
	out := &capBuffer{limit: limit, tail: isLog}
	errOut := &capBuffer{limit: 8 << 10, tail: true}
	cmd.Stdout, cmd.Stderr = out, errOut
	cmd.WaitDelay = 2 * time.Second
	err := cmd.Run()
	data := out.bytes()
	if out.total > hardLimit || (err == nil && out.truncated && !isLog) {
		err = &APIError{KindTooLarge}
	}
	return data, out.truncated, string(errOut.bytes()), err
}

var statusRe = regexp.MustCompile(`HTTP (\d{3})`)

func classify(ctx context.Context, err error, stderr string) error {
	var api *APIError
	if errors.As(err, &api) {
		return api
	}
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return &APIError{KindTimeout}
	case errors.Is(ctx.Err(), context.Canceled):
		return &APIError{KindCanceled}
	case errors.Is(err, exec.ErrNotFound):
		return &APIError{KindNoGH}
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 4 {
		return &APIError{KindAuth}
	}
	lower := strings.ToLower(stderr)
	status := ""
	if m := statusRe.FindStringSubmatch(stderr); m != nil {
		status = m[1]
	}
	k := KindOther
	switch {
	case status == "429" || strings.Contains(lower, "rate limit"):
		k = KindRateLimit
	case status == "401" || strings.Contains(lower, "gh auth login"):
		k = KindAuth
	case status == "403":
		k = KindForbidden
	case status == "404":
		k = KindNotFound
	case status == "410":
		k = KindGone
	case strings.HasPrefix(status, "5"):
		k = KindServer
	}
	return &APIError{k}
}
