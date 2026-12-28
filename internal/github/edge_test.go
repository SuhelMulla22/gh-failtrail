package github

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/SuhelMulla22/gh-failtrail/internal/match"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCapture(t *testing.T) {
	const refused = "the response contains terminal escape sequences; pass --allow-escape-sequences to output it anyway"
	for _, tc := range []struct {
		msg   string
		log   bool
		calls int
		kind  Kind
	}{
		{"", true, 1, ""}, {refused, true, 2, ""}, {refused, false, 1, KindOther},
		{"HTTP 401 --allow-escape-sequences", true, 1, KindAuth}, {"HTTP 403", true, 1, KindForbidden},
		{"HTTP 429", true, 1, KindRateLimit}, {"HTTP 410", true, 1, KindGone}, {"HTTP 404", true, 1, KindNotFound}, {"HTTP 503", true, 1, KindServer},
	} {
		calls := 0
		gh := GH{runAPI: func(_ context.Context, path string, limit int, log, allow bool) ([]byte, bool, string, error) {
			calls++
			if allow != (calls == 2) || log != tc.log {
				t.Fatal("wrong arguments")
			}
			if tc.msg != "" && !allow {
				return nil, false, tc.msg, errors.New("https://example.invalid/?sig=PRIVATE")
			}
			return []byte("\x1b[31mFAIL"), false, "", nil
		}}
		b, _, err := gh.Get(context.Background(), "endpoint", 128, tc.log)
		if calls != tc.calls || tc.kind == "" && (err != nil || len(b) == 0) || tc.kind != "" && (err == nil || kindOf(err) != tc.kind || strings.Contains(err.Error(), "PRIVATE")) {
			t.Errorf("%+v %d %v", tc, calls, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Investigate(ctx, scenario(), ref, Options{20, 5, false}); kindOf(err) != KindCanceled {
		t.Fatal(err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), -time.Second)
	defer cancel()
	if kindOf(classify(ctx, ctx.Err(), "")) != KindTimeout {
		t.Fatal("timeout")
	}
	if _, _, err := (&GH{Binary: "nonexistent-gh-test-123"}).Get(context.Background(), "x", 10, false); kindOf(err) != KindNoGH {
		t.Fatal(err)
	}
}

type intercept func(context.Context, string, int, bool) ([]byte, bool, error)

func (f intercept) Get(c context.Context, p string, n int, l bool) ([]byte, bool, error) {
	return f(c, p, n, l)
}
func TestPartialAndRetry(t *testing.T) {
	for _, kind := range []Kind{KindServer, KindRateLimit, KindForbidden, KindGone} {
		f := scenario()
		calls := 0
		tr := intercept(func(ctx context.Context, p string, n int, l bool) ([]byte, bool, error) {
			if strings.Contains(p, "workflows/7/") {
				calls++
				if calls == 1 {
					return nil, false, &APIError{kind}
				}
			}
			return f.Get(ctx, p, n, l)
		})
		inv, err := Investigate(context.Background(), tr, ref, Options{20, 5, false})
		if err != nil || !inv.Partial || kind == KindServer && calls != 2 || kind != KindServer && calls != 1 {
			t.Fatal(kind, calls, err)
		}
	}
	f := scenario()
	key := "repos/o/r/actions/runs/99/attempts/1/jobs?per_page=100&page=1"
	f.json[key].(obj)["total_count"] = 101
	inv, err := Investigate(context.Background(), f, ref, Options{20, 5, false})
	if err != nil || !inv.Partial || inv.Skipped["run_unreadable"] != 1 || len(inv.History) != 2 {
		t.Fatal(inv, err)
	}
}
func TestAttemptsAndIssues(t *testing.T) {
	f := scenario()
	const path = "repos/o/r/actions/runs/100"
	target := f.json[path].(obj)
	target["run_attempt"] = 2
	f.json[path+"/attempts/2"] = target
	f.json["repos/o/r/actions/jobs/500"].(obj)["run_attempt"] = 2
	latest := workflowRun(100, "pull_request", "feat", "2026-01-10T00:00:00Z", "success", 12)
	latest["run_attempt"] = 3
	f.json[path] = latest
	earlier := job(480, 100, "test", "2026-01-10T00:02:00Z")
	later := job(510, 100, "test", "2026-01-10T00:08:00Z")
	later["run_attempt"] = 3
	later["conclusion"] = "success"
	for n, j := range map[string]any{"1": earlier, "2": f.json["repos/o/r/actions/jobs/500"], "3": later} {
		f.json[path+"/attempts/"+n+"/jobs?per_page=100&page=1"] = obj{"total_count": 1, "jobs": []any{j}}
	}
	f.logs[480] = failLog
	f.logs[499] += "FAIL src/p.test.ts > misleading\nError: HTTP 401\n"
	f.logs[498] = "no evidence"
	f.json["search/issues?per_page=3&q="+url.QueryEscape(`repo:o/r is:issue "p.test.ts"`)] = obj{"items": []any{obj{"number": 23, "state": "open"}, obj{"number": 23}}}
	inv, err := Investigate(context.Background(), f, ref, Options{20, 5, true})
	if err != nil || len(inv.Issues) != 1 || len(inv.LaterReruns) != 1 || inv.Target.Attempt != 2 || inv.LaterReruns[0].Conclusion != "success" || inv.Logs != 6 {
		t.Fatal(inv, err)
	}
	finding := match.Analyze(inv.Current, inv.History)[0]
	if finding.Counts.SameRunAttempts != 1 || finding.Counts.StrongJobs != 2 || finding.Counts.OtherPRs != 1 {
		t.Fatal(finding.Counts)
	}
}
func TestNoTestSignalStillReportsRerun(t *testing.T) {
	f := scenario()
	f.logs[500] = "unrecognized"
	latest := workflowRun(100, "pull_request", "feat", "2026-01-10T00:00:00Z", "success", 12)
	latest["run_attempt"] = 2
	f.json["repos/o/r/actions/runs/100"] = latest
	j := job(501, 100, "test", "2026-01-10T01:00:00Z")
	j["run_attempt"], j["conclusion"] = 2, "success"
	f.json["repos/o/r/actions/runs/100/attempts/2/jobs?per_page=100&page=1"] = obj{"total_count": 1, "jobs": []any{j}}
	inv, err := Investigate(context.Background(), f, ref, Options{20, 5, false})
	if err != nil || len(inv.Current) != 0 || len(inv.LaterReruns) != 1 || inv.Logs != 1 {
		t.Fatal(inv, err)
	}
}
func TestUnsafeMetadata(t *testing.T) {
	f := scenario()
	f.json["repos/o/r/actions/jobs/500"].(obj)["run_url"] = "https://example.invalid/repos/o/r/actions/runs/100"
	if _, err := Investigate(context.Background(), f, ref, Options{20, 5, false}); err == nil {
		t.Fatal("unrelated run")
	}
	f = scenario()
	f.json["repos/o/r/actions/runs/99/attempts/1/jobs?per_page=100&page=1"].(obj)["jobs"].([]any)[0].(obj)["completed_at"] = "##[error]PRIVATE"
	f.runPages[3].(obj)["pull_requests"] = []any{}
	inv, err := Investigate(context.Background(), f, ref, Options{20, 5, false})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(inv.History)
	if strings.Contains(string(data), "PRIVATE") {
		t.Error("unvalidated time")
	}
	if match.Analyze(inv.Current, inv.History)[0].Counts.StrongJobs != 2 {
		t.Error("uncertain PR counted")
	}
	for _, s := range []string{"#bad", "#step:%0a", "?", "?sig=private", "/../2"} {
		if _, err := ParseJobURL(ref.URL() + s); err == nil {
			t.Error(s)
		}
	}
}

func TestEarlierCommitOnSamePR(t *testing.T) {
	i := investigator{isPR: true, targetPR: 42, inv: &Investigation{}}
	repo := &apiRepo{ID: 7}
	head := apiEnd{SHA: strings.Repeat("b", 40), Repo: repo, Ref: "feature"}
	pr := apiPR{Number: 42, Head: head, Base: apiEnd{Repo: repo}}
	r := apiRun{Event: "pull_request", Repository: *repo, HeadRepository: repo, HeadBranch: "feature", HeadSHA: strings.Repeat("a", 40), PullRequests: []apiPR{pr}}
	if rel, n, _ := i.relate(r); rel != match.RelSamePR || n != 42 {
		t.Fatalf("lost earlier commit: %s, %d", rel, n)
	}
	for _, variant := range []string{"fork", "ref", "ambiguous", "base", "missing", "other PR"} {
		t.Run(variant, func(t *testing.T) {
			x := r
			x.PullRequests = []apiPR{pr}
			switch variant {
			case "fork":
				x.HeadRepository = &apiRepo{ID: 8}
			case "ref":
				x.HeadBranch = "other"
			case "ambiguous":
				x.PullRequests = append(x.PullRequests, apiPR{Number: 43})
			case "base":
				x.Repository.ID = 9
			case "missing":
				x.PullRequests = nil
			case "other PR":
				x.PullRequests[0].Number = 43
			}
			if rel, _, _ := i.relate(x); rel != match.RelUnknown {
				t.Errorf("unexpected %s", rel)
			}
		})
	}
}
