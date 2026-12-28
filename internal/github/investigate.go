package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/SuhelMulla22/gh-failtrail/internal/match"
	"github.com/SuhelMulla22/gh-failtrail/internal/parse"
	"github.com/SuhelMulla22/gh-failtrail/internal/redact"
	"github.com/SuhelMulla22/gh-failtrail/internal/report"
)

// Limits.
const (
	DefaultRuns = 20
	DefaultLogs = 5
	MaxRuns     = 100
	MaxLogs     = 20
	maxRequests = 60
	jsonLimit   = 8 << 20
	perRequest  = 60 * time.Second
)

// Options bounds an investigation.
type Options struct {
	Runs, Logs int
	Issues     bool
}

// Investigation is the raw outcome, before matching.
type Investigation struct {
	Target         report.Target
	Current        []parse.Failure
	History        []match.History
	Unavailable    int
	Metadata, Logs int
	RunsConsidered int
	Skipped        map[string]int
	Limitations    []string
	Partial        bool
	LaterReruns    []report.Rerun
	Issues         []report.Issue
}

func (inv *Investigation) limit(msg string, partial bool) {
	if partial {
		inv.Partial = true
	}
	for _, l := range inv.Limitations {
		if l == msg {
			return
		}
	}
	inv.Limitations = append(inv.Limitations, msg)
}

type apiJob struct {
	ID          int64    `json:"id"`
	RunID       int64    `json:"run_id"`
	RunAttempt  int      `json:"run_attempt"`
	RunURL      string   `json:"run_url"`
	Name        string   `json:"name"`
	Conclusion  string   `json:"conclusion"`
	HeadSHA     string   `json:"head_sha"`
	StartedAt   string   `json:"started_at"`
	CompletedAt string   `json:"completed_at"`
	Labels      []string `json:"labels"`
}

type apiRepo struct {
	ID       int64  `json:"id"`
	FullName string `json:"full_name"`
}

type apiEnd struct {
	Ref  string   `json:"ref"`
	SHA  string   `json:"sha"`
	Repo *apiRepo `json:"repo"`
}

type apiPR struct {
	Number int    `json:"number"`
	Head   apiEnd `json:"head"`
	Base   apiEnd `json:"base"`
}

type apiRun struct {
	ID             int64    `json:"id"`
	WorkflowID     int64    `json:"workflow_id"`
	RunAttempt     int      `json:"run_attempt"`
	Event          string   `json:"event"`
	Status         string   `json:"status"`
	Conclusion     string   `json:"conclusion"`
	HeadBranch     string   `json:"head_branch"`
	HeadSHA        string   `json:"head_sha"`
	CreatedAt      string   `json:"created_at"`
	PullRequests   []apiPR  `json:"pull_requests"`
	Repository     apiRepo  `json:"repository"`
	HeadRepository *apiRepo `json:"head_repository"`
}

type investigator struct {
	tr       Transport
	ref      JobRef
	requests int
	stopped  bool
	logs     int
	inv      *Investigation
	job      apiJob
	run      apiRun
	targetPR int
	isPR     bool
	seen     map[string]bool
}

var errBudget = errors.New("request budget exhausted")

func (i *investigator) repo() string { return "repos/" + i.ref.Owner + "/" + i.ref.Repo }

func (i *investigator) fullName() string { return i.ref.Owner + "/" + i.ref.Repo }

func (i *investigator) get(ctx context.Context, path string, out any) error {
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return classify(ctx, ctx.Err(), "")
		}
		if i.stopped {
			return errBudget
		}
		if i.requests >= maxRequests {
			i.stopped = true
			i.inv.limit("request_budget_exhausted", true)
			return errBudget
		}
		i.requests++
		c, cancel := context.WithTimeout(ctx, perRequest)
		data, truncated, err := i.tr.Get(c, path, jsonLimit, false)
		cancel()
		if err != nil {
			switch kindOf(err) {
			case KindServer:
				if attempt == 0 {
					continue
				}
			case KindRateLimit:
				i.stopped = true
				i.inv.limit("rate_limited", true)
			}
			return &APIError{kindOf(err)}
		}
		if truncated || json.Unmarshal(data, out) != nil {
			return &APIError{KindOther}
		}
		return nil
	}
}

func (i *investigator) log(ctx context.Context, id int64) ([]byte, bool, error) {
	c, cancel := context.WithTimeout(ctx, perRequest)
	defer cancel()
	if ctx.Err() != nil {
		return nil, false, classify(ctx, ctx.Err(), "")
	}
	i.inv.Logs++
	data, cut, err := i.tr.Get(c, fmt.Sprintf("%s/actions/jobs/%d/logs", i.repo(), id), parse.MaxInput, true)
	if err != nil {
		return nil, false, &APIError{kindOf(err)}
	}
	return data, cut, nil
}

// An incomplete page can hide another matrix job with the same name.
var errIncomplete = errors.New("incomplete or inconsistent job metadata")

func (i *investigator) belongs(j apiJob, run int64, attempt int) bool {
	return j.ID > 0 && j.RunID == run && j.RunAttempt == attempt && j.Name != "" &&
		strings.EqualFold(j.RunURL, fmt.Sprintf("https://api.github.com/%s/actions/runs/%d", i.repo(), run))
}

// jobs returns only complete job lists.
func (i *investigator) jobs(ctx context.Context, runID int64, attempt int) ([]apiJob, error) {
	var all []apiJob
	for page := 1; page <= 5; page++ {
		var body struct {
			Total int      `json:"total_count"`
			Jobs  []apiJob `json:"jobs"`
		}
		path := fmt.Sprintf("%s/actions/runs/%d/attempts/%d/jobs?per_page=100&page=%d", i.repo(), runID, attempt, page)
		if err := i.get(ctx, path, &body); err != nil {
			return nil, err
		}
		for _, j := range body.Jobs {
			if !i.belongs(j, runID, attempt) {
				return nil, errIncomplete
			}
		}
		all = append(all, body.Jobs...)
		if len(all) == body.Total && body.Jobs != nil {
			return all, nil
		}
		if len(body.Jobs) != 100 || len(all) > body.Total {
			return nil, errIncomplete
		}
	}
	i.inv.limit("job_list_page_cap", true)
	return nil, errIncomplete
}

func failed(conclusion string) bool { return conclusion == "failure" || conclusion == "timed_out" }

func labelKey(labels []string) string {
	c := make([]string, len(labels))
	for k, l := range labels {
		c[k] = strings.ToLower(l)
	}
	sort.Strings(c)
	return fmt.Sprintf("%q", c)
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

// pick selects the one comparable failed job, or explains why there is none.
func (i *investigator) pick(jobs []apiJob) (apiJob, string) {
	var named []apiJob
	for _, j := range jobs {
		if j.Name == i.job.Name {
			named = append(named, j)
		}
	}
	switch {
	case len(named) == 0:
		return apiJob{}, "no_comparable_job"
	case len(named) > 1:
		return apiJob{}, "ambiguous_job_name"
	}
	j := named[0]
	switch {
	case len(j.Labels) == 0 || labelKey(j.Labels) != labelKey(i.job.Labels):
		return j, "different_runner_labels"
	case !failed(j.Conclusion):
		return j, "job_not_failed"
	case parseTime(j.StartedAt).IsZero() || !parseTime(j.StartedAt).Before(parseTime(i.job.StartedAt)):
		return j, "not_earlier"
	}
	return j, ""
}

func (i *investigator) skip(reason string, n int) {
	i.inv.Skipped[reason] += n
	if reason == "ambiguous_job_name" || reason == "log_cap" || reason == "run_unreadable" {
		i.inv.Partial = true
	}
}

// read downloads and parses one historical log.
func (i *investigator) read(ctx context.Context, runID int64, j apiJob, src match.Source) {
	key := fmt.Sprint(j.ID)
	if i.seen[key] {
		return
	}
	i.seen[key] = true
	i.logs++
	data, truncated, err := i.log(ctx, j.ID)
	if err != nil {
		i.inv.Unavailable++
		i.inv.limit("some_logs_unavailable_"+string(kindOf(err)), true)
		if kindOf(err) == KindRateLimit {
			i.stopped = true
		}
		return
	}
	res := parse.Parse(data)
	if truncated {
		i.inv.limit("historical_log_truncated", true)
	}
	for _, w := range res.Warnings {
		i.inv.limit("historical_log_"+w, true)
	}
	src.JobURL = jobURL(i.ref.Owner, i.ref.Repo, runID, j.ID)
	if t := parseTime(j.CompletedAt); !t.IsZero() {
		src.CompletedAt = t.UTC().Format(time.RFC3339)
	}
	i.inv.History = append(i.inv.History, match.History{Source: src, Failures: res.Failures})
}

// commitPR returns the single PR whose head is the given commit, or nil.
func (i *investigator) commitPR(ctx context.Context, sha string) *apiPR {
	if !shaRe.MatchString(sha) || i.stopped {
		return nil
	}
	var prs []apiPR
	if err := i.get(ctx, i.repo()+"/commits/"+sha+"/pulls", &prs); err != nil {
		i.inv.limit("pr_metadata_unavailable", true)
		return nil
	}
	var found []apiPR
	for _, p := range prs {
		if p.Number > 0 && p.Head.SHA == sha && p.Base.Repo != nil && strings.EqualFold(p.Base.Repo.FullName, i.fullName()) {
			found = append(found, p)
		}
	}
	if len(prs) >= 30 || len(found) != 1 {
		return nil
	}
	return &found[0]
}

var shaRe = regexp.MustCompile(`^[0-9a-f]{40}$`)

func isPREvent(e string) bool { return strings.HasPrefix(e, "pull_request") }

func (i *investigator) sameRepoHead(r apiRun) bool {
	return r.HeadRepository != nil && strings.EqualFold(r.HeadRepository.FullName, i.fullName())
}

func (i *investigator) repoPRs(r apiRun) []apiPR {
	var out []apiPR
	for _, p := range r.PullRequests {
		if p.Number <= 0 || r.Repository.ID <= 0 || p.Base.Repo == nil || p.Base.Repo.ID != r.Repository.ID {
			continue
		}
		if p.Head.SHA == "" || p.Head.SHA == r.HeadSHA || i.earlierPRCommit(r, p) {
			out = append(out, p)
		}
	}
	return out
}

// GitHub may return the current PR head even for an older workflow run.
// Only accept a moved head when the run explicitly names the known target
// PR and both the source repository and branch corroborate that association.
func (i *investigator) earlierPRCommit(r apiRun, p apiPR) bool {
	return i.isPR && p.Number == i.targetPR && len(r.PullRequests) == 1 &&
		shaRe.MatchString(r.HeadSHA) && shaRe.MatchString(p.Head.SHA) &&
		r.HeadRepository != nil && r.HeadRepository.ID > 0 && p.Head.Repo != nil &&
		p.Head.Repo.ID == r.HeadRepository.ID && r.HeadBranch != "" && p.Head.Ref == r.HeadBranch
}

func safeBranch(s string) string {
	if redact.Text(s, "") != s {
		return ""
	}
	return s
}

// identifyTarget finds the PR and base branch without ever assuming main.
func (i *investigator) identifyTarget(ctx context.Context) {
	i.isPR = isPREvent(i.run.Event)
	if !i.isPR {
		switch i.run.Event {
		case "push", "schedule", "workflow_dispatch":
			if i.sameRepoHead(i.run) {
				i.inv.Target.BaseBranch = safeBranch(i.run.HeadBranch)
			}
		}
	} else {
		var pr *apiPR
		if prs := i.repoPRs(i.run); len(prs) == 1 {
			pr = &prs[0]
		} else {
			pr = i.commitPR(ctx, i.run.HeadSHA)
		}
		if pr != nil {
			i.targetPR = pr.Number
			i.inv.Target.PR = pr.Number
			i.inv.Target.BaseBranch = safeBranch(pr.Base.Ref)
		}
	}
	if i.inv.Target.BaseBranch == "" {
		i.inv.limit("target_base_branch_unknown", true)
	}
}

type candidate struct {
	run     apiRun
	rel     string
	pr      int
	group   int
	dupRank int
}

func (i *investigator) relate(r apiRun) (string, int, int) {
	base := i.inv.Target.BaseBranch
	switch r.Event {
	case "push", "schedule", "workflow_dispatch":
		if base != "" && i.sameRepoHead(r) {
			if r.HeadBranch == base {
				return match.RelBase, 0, 0
			}
			return match.RelOtherBranch, 0, 4
		}
		return match.RelUnknown, 0, 2
	}
	if !isPREvent(r.Event) {
		return match.RelUnknown, 0, 2
	}
	if prs := i.repoPRs(r); len(prs) == 1 {
		n := prs[0].Number
		switch {
		case n == i.targetPR:
			return match.RelSamePR, n, 3
		case i.isPR && i.targetPR == 0:
			return match.RelUnknown, n, 2
		}
		return match.RelOtherPR, n, 1
	}
	return match.RelUnknown, 0, 2
}

// candidates lists earlier runs of the same workflow, newest first.
func (i *investigator) candidates(ctx context.Context, want int) []candidate {
	var out []candidate
	seen := map[int64]bool{}
	created := parseTime(i.run.CreatedAt)
	for page := 1; page <= 3 && i.inv.RunsConsidered < want && !i.stopped; page++ {
		var body struct {
			Runs []apiRun `json:"workflow_runs"`
		}
		path := fmt.Sprintf("%s/actions/workflows/%d/runs?per_page=100&page=%d&created=%s",
			i.repo(), i.run.WorkflowID, page, url.QueryEscape("<="+i.run.CreatedAt))
		if err := i.get(ctx, path, &body); err != nil {
			i.inv.limit("history_listing_failed", true)
			break
		}
		for _, r := range body.Runs {
			if i.inv.RunsConsidered >= want {
				i.inv.limit("run_window_limit_reached", false)
				break
			}
			if r.ID < 1 || r.RunAttempt < 1 || parseTime(r.CreatedAt).IsZero() || !strings.EqualFold(r.Repository.FullName, i.fullName()) || r.Repository.ID != i.run.Repository.ID {
				i.inv.limit("invalid_run_metadata", true)
				continue
			}
			if seen[r.ID] || r.ID == i.run.ID || r.WorkflowID != i.run.WorkflowID || !parseTime(r.CreatedAt).Before(created) {
				continue
			}
			seen[r.ID] = true
			i.inv.RunsConsidered++
			switch {
			case r.RunAttempt > 1 || (r.Status == "completed" && failed(r.Conclusion)):
			case r.Status != "completed":
				i.skip("run_not_completed", 1)
				continue
			case r.Conclusion == "success":
				i.skip("passed_run_without_test_evidence", 1)
				continue
			default:
				i.skip("run_not_failed", 1)
				continue
			}
			rel, pr, group := i.relate(r)
			out = append(out, candidate{run: r, rel: rel, pr: pr, group: group})
		}
		if body.Runs == nil {
			i.inv.limit("history_listing_failed", true)
		}
		if len(body.Runs) == 100 && page == 3 {
			i.inv.limit("run_page_cap", true)
		}
		if len(body.Runs) < 100 {
			break
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		x, y := parseTime(out[a].run.CreatedAt), parseTime(out[b].run.CreatedAt)
		if !x.Equal(y) {
			return x.After(y)
		}
		return out[a].run.ID > out[b].run.ID
	})
	// Prefer distinct PRs: repeats of one PR sort after first occurrences.
	count := map[int]int{}
	for k := range out {
		if out[k].pr > 0 {
			out[k].dupRank = count[out[k].pr]
			count[out[k].pr]++
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].dupRank != out[b].dupRank {
			return out[a].dupRank < out[b].dupRank
		}
		return out[a].group < out[b].group
	})
	return out
}

func (i *investigator) checkRun(ctx context.Context, c candidate) {
	attempt := c.run.RunAttempt
	if c.run.Conclusion == "success" {
		attempt--
	}
	reason := "no_comparable_job"
	for tries := 0; attempt >= 1 && tries < 2; tries, attempt = tries+1, attempt-1 {
		jobs, err := i.jobs(ctx, c.run.ID, attempt)
		if err != nil {
			i.inv.limit("job_listing_failed", true)
			reason = "run_unreadable"
			break
		}
		j, why := i.pick(jobs)
		if why == "" {
			rel, pr := c.rel, c.pr
			if rel == match.RelUnknown && isPREvent(c.run.Event) && pr == 0 {
				if p := i.commitPR(ctx, c.run.HeadSHA); p != nil {
					switch {
					case p.Number == i.targetPR:
						rel, pr = match.RelSamePR, p.Number
					case !i.isPR || i.targetPR > 0:
						rel, pr = match.RelOtherPR, p.Number
					}
				}
			}
			if i.stopped {
				return
			}
			if c.run.HeadSHA != "" && j.HeadSHA != c.run.HeadSHA {
				i.inv.limit("inconsistent_commit", true)
				return
			}
			if shaRe.MatchString(j.HeadSHA) && j.HeadSHA == i.job.HeadSHA {
				rel = match.RelCommit
			}
			i.read(ctx, c.run.ID, j, match.Source{Relationship: rel, PR: pr, Attempt: attempt})
			return
		}
		reason = why
		if why != "job_not_failed" && why != "no_comparable_job" && why != "not_earlier" {
			break
		}
	}
	i.skip(reason, 1)
}

func (i *investigator) history(ctx context.Context, opts Options) {
	// Earlier attempts of this run are kept separate from other runs.
	type prior struct {
		job     apiJob
		attempt int
	}
	var attempts []prior
	for n := i.job.RunAttempt - 1; n >= 1 && n >= i.job.RunAttempt-3 && !i.stopped; n-- {
		jobs, err := i.jobs(ctx, i.run.ID, n)
		if err != nil {
			i.inv.limit("earlier_attempt_listing_failed", true)
		}
		if j, why := i.pick(jobs); why == "" && j.HeadSHA != "" && j.HeadSHA == i.job.HeadSHA {
			attempts = append(attempts, prior{j, n})
		} else if why != "" {
			i.skip(why, 1)
		} else {
			i.inv.limit("attempt_commit_unknown", true)
		}
	}
	runLogs := opts.Logs
	if len(attempts) > 0 && opts.Logs > 1 {
		runLogs--
	}
	cands := i.candidates(ctx, opts.Runs)
	for k, c := range cands {
		if i.stopped || ctx.Err() != nil {
			i.skip("not_examined", len(cands)-k)
			i.inv.Partial = true
			break
		}
		if i.logs >= runLogs {
			i.skip("log_cap", len(cands)-k)
			break
		}
		i.checkRun(ctx, c)
	}
	for k, a := range attempts {
		if i.stopped || ctx.Err() != nil {
			break
		}
		if i.logs >= opts.Logs {
			i.skip("log_cap", len(attempts)-k)
			break
		}
		i.read(ctx, i.run.ID, a.job, match.Source{Relationship: match.RelAttempt, PR: i.targetPR, Attempt: a.attempt})
	}
}

func safeConclusion(s string) string {
	switch s {
	case "failure", "success", "timed_out", "skipped", "cancelled", "neutral", "action_required", "stale":
		return s
	}
	return "unknown"
}

func (i *investigator) reruns(ctx context.Context) {
	if i.stopped {
		return
	}
	var latest apiRun
	if err := i.get(ctx, fmt.Sprintf("%s/actions/runs/%d", i.repo(), i.run.ID), &latest); err != nil {
		i.inv.limit("later_attempts_not_checked", true)
		return
	}
	if latest.ID != i.run.ID || !strings.EqualFold(latest.Repository.FullName, i.fullName()) || latest.RunAttempt < i.job.RunAttempt {
		i.inv.limit("inconsistent_latest_run", true)
		return
	}
	if latest.RunAttempt > i.job.RunAttempt+3 {
		i.inv.limit("later_attempt_cap", true)
	}
	for n := i.job.RunAttempt + 1; n <= latest.RunAttempt && n <= i.job.RunAttempt+3 && !i.stopped; n++ {
		jobs, err := i.jobs(ctx, i.run.ID, n)
		if err != nil {
			i.inv.limit("later_attempts_not_checked", true)
			return
		}
		j, why := i.pick(jobs)
		if (why == "not_earlier" || why == "job_not_failed") && j.HeadSHA != "" && j.HeadSHA == i.job.HeadSHA &&
			parseTime(j.StartedAt).After(parseTime(i.job.StartedAt)) {
			i.inv.LaterReruns = append(i.inv.LaterReruns, report.Rerun{
				JobURL:     jobURL(i.ref.Owner, i.ref.Repo, i.run.ID, j.ID),
				Attempt:    n,
				Conclusion: safeConclusion(j.Conclusion),
			})
		}
	}
}

var (
	termRe   = regexp.MustCompile(`^[A-Za-z0-9 ._\-]{8,80}$`)
	letterRe = regexp.MustCompile(`[A-Za-z]`)
)

// issueTerm returns a short identifier that is safe to send to search.
func issueTerm(f parse.Failure) string {
	// Check the complete identifiers before splitting them into searchable
	// fragments. A safe-looking fragment can belong to a sensitive value.
	if f.PathUncertain || !redact.Safe(f.Title) || !redact.Safe(f.File) {
		return ""
	}
	parts := strings.Split(f.Title, " > ")
	file := f.File[strings.LastIndex(f.File, "/")+1:]
	for _, t := range []string{parts[len(parts)-1], file} {
		if termRe.MatchString(t) && letterRe.MatchString(t) && redact.Safe(t) {
			return t
		}
	}
	return ""
}

func (i *investigator) issues(ctx context.Context) {
	found := map[int]bool{}
	queried := map[string]bool{}
	for _, f := range i.inv.Current {
		term := issueTerm(f)
		if term == "" {
			i.inv.limit("issue_search_skipped_unsafe_identifier", false)
			continue
		}
		if len(queried) >= 3 && !queried[term] {
			i.inv.limit("issue_query_cap", true)
			break
		}
		if queried[term] || i.stopped {
			continue
		}
		queried[term] = true
		var body struct {
			Items []struct {
				Number int    `json:"number"`
				State  string `json:"state"`
			} `json:"items"`
		}
		q := `repo:` + i.fullName() + ` is:issue "` + term + `"`
		if err := i.get(ctx, "search/issues?per_page=3&q="+url.QueryEscape(q), &body); err != nil {
			i.inv.limit("issue_search_failed", true)
			continue
		}
		for _, it := range body.Items {
			if it.Number <= 0 || found[it.Number] {
				continue
			}
			found[it.Number] = true
			state := "closed"
			if it.State == "open" {
				state = "open"
			}
			i.inv.Issues = append(i.inv.Issues, report.Issue{
				Number: it.Number,
				URL:    fmt.Sprintf("https://github.com/%s/issues/%d", i.fullName(), it.Number),
				State:  state,
			})
		}
	}
}

// Investigate reads the target job and bounded history. An error means the
// target itself could not be read; missing history is reported, not fatal.
func Investigate(ctx context.Context, tr Transport, ref JobRef, opts Options) (*Investigation, error) {
	inv := &Investigation{
		Target:  report.Target{JobURL: ref.URL()},
		Skipped: map[string]int{},
	}
	if tr == nil || opts.Logs < 0 || opts.Logs > MaxLogs || opts.Runs < 1 || opts.Runs > MaxRuns {
		return nil, errors.New("invalid investigation options")
	}
	if parsed, err := ParseJobURL(ref.URL()); err != nil || parsed != ref {
		return nil, ErrBadURL
	}
	i := &investigator{tr: tr, ref: ref, inv: inv, seen: map[string]bool{}}

	defer func() { inv.Metadata = i.requests }()
	if err := i.get(ctx, fmt.Sprintf("%s/actions/jobs/%d", i.repo(), ref.JobID), &i.job); err != nil {
		return nil, fmt.Errorf("cannot read the target job: %w", err)
	}
	if i.job.ID != ref.JobID || !i.belongs(i.job, ref.RunID, i.job.RunAttempt) {
		return nil, errors.New("the job does not belong to the run and repository in the URL")
	}
	if i.job.RunAttempt < 1 {
		return nil, errIncomplete
	}
	inv.Target.Attempt = i.job.RunAttempt

	runPath := fmt.Sprintf("%s/actions/runs/%d/attempts/%d", i.repo(), ref.RunID, i.job.RunAttempt)
	if err := i.get(ctx, runPath, &i.run); err != nil {
		return nil, fmt.Errorf("cannot read the target run: %w", err)
	}
	if i.run.Repository.ID < 1 || i.run.RunAttempt != i.job.RunAttempt || i.run.WorkflowID < 1 || (i.run.HeadSHA != "" && i.run.HeadSHA != i.job.HeadSHA) || i.run.ID != ref.RunID || !strings.EqualFold(i.run.Repository.FullName, i.fullName()) {
		return nil, errors.New("run metadata does not match the URL")
	}

	data, truncated, err := i.log(ctx, ref.JobID)
	if err != nil {
		return nil, fmt.Errorf("cannot read the target log: %w", err)
	}
	res := parse.Parse(data)
	inv.Current = res.Failures
	if truncated {
		inv.limit("target_log_truncated", true)
	}
	for _, w := range res.Warnings {
		inv.limit("target_log_"+w, true)
	}
	if !failed(i.job.Conclusion) {
		inv.limit("target_job_did_not_conclude_as_failed", false)
	}
	// Later attempts describe the job even if the test reporter was unsupported.
	// Never infer that a successful attempt executed the failing test.
	if i.uniqueTarget(ctx) {
		i.reruns(ctx)
		if len(inv.Current) > 0 {
			i.identifyTarget(ctx)
			if opts.Logs == 0 {
				inv.limit("history_disabled", true)
			} else if !i.stopped {
				if i.job.RunAttempt > 4 {
					inv.limit("earlier_attempt_cap", true)
				}
				i.history(ctx, opts)
				sort.SliceStable(inv.History, func(a, b int) bool { return inv.History[a].Source.CompletedAt > inv.History[b].Source.CompletedAt })
			}
		}
	}
	if opts.Issues && !i.stopped {
		i.issues(ctx)
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil, &APIError{KindCanceled}
	}
	if ctx.Err() != nil {
		inv.limit("time_limit_reached", true)
	}
	return inv, nil
}

// uniqueTarget guards against matrix jobs with indistinguishable names.
func (i *investigator) uniqueTarget(ctx context.Context) bool {
	if parseTime(i.job.StartedAt).IsZero() || parseTime(i.run.CreatedAt).IsZero() {
		i.inv.limit("target_time_unknown", true)
		return false
	}
	siblings, err := i.jobs(ctx, i.run.ID, i.job.RunAttempt)
	named, selected := 0, false
	for _, j := range siblings {
		if j.Name == i.job.Name {
			named++
			selected = selected || j.ID == i.ref.JobID
		}
	}
	if err != nil || named != 1 || !selected {
		i.inv.limit("target_matrix_unconfirmed", true)
		return false
	}
	return true
}
