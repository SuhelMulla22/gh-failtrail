package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/SuhelMulla22/gh-failtrail/internal/match"
)

const failLog = "FAIL src/p.test.ts > p > big\nAssertionError: expected 300 to be less than 250\n"

type fake struct {
	json     map[string]any
	logs     map[int64]string
	runPages []any
	calls    int
}

func (f *fake) Get(_ context.Context, path string, _ int, isLog bool) ([]byte, bool, error) {
	if isLog {
		var id int64
		fmt.Sscanf(path, "repos/o/r/actions/jobs/%d/logs", &id)
		if s, ok := f.logs[id]; ok {
			return []byte(s), false, nil
		}
		return nil, false, &APIError{KindGone}
	}
	f.calls++
	if strings.HasPrefix(path, "repos/o/r/actions/workflows/7/runs?") {
		b, err := json.Marshal(map[string]any{"workflow_runs": f.runPages})
		return b, false, err
	}
	v, ok := f.json[path]
	if !ok {
		return nil, false, &APIError{KindNotFound}
	}
	b, err := json.Marshal(v)
	return b, false, err
}

type obj = map[string]any

func job(id, run int64, name, started string) obj {
	return obj{"id": id, "run_id": run, "run_attempt": 1, "name": name, "conclusion": "failure",
		"started_at": started, "labels": []string{"ubuntu-latest"}, "head_sha": "abc",
		"run_url": fmt.Sprintf("https://api.github.com/repos/o/r/actions/runs/%d", run)}
}

func workflowRun(id int64, event, branch, created, conclusion string, pr int) obj {
	repo := obj{"id": 1, "full_name": "o/r"}
	prs := []any{}
	if pr > 0 {
		prs = append(prs, obj{"number": pr, "base": obj{"ref": "main", "repo": obj{"id": 1}}})
	}
	return obj{"id": id, "workflow_id": 7, "run_attempt": 1, "event": event, "status": "completed",
		"conclusion": conclusion, "head_branch": branch, "created_at": created,
		"pull_requests": prs, "repository": repo, "head_repository": repo}
}

func scenario() *fake {
	target := workflowRun(100, "pull_request", "feat", "2026-01-10T00:00:00Z", "failure", 12)
	f := &fake{
		json: map[string]any{
			"repos/o/r/actions/jobs/500":            job(500, 100, "test", "2026-01-10T00:05:00Z"),
			"repos/o/r/actions/runs/100/attempts/1": target,
			"repos/o/r/actions/runs/100":            target,
		},
		logs: map[int64]string{500: failLog, 499: failLog, 498: failLog, 497: failLog},
	}
	f.json["repos/o/r/actions/runs/100/attempts/1/jobs?per_page=100&page=1"] = obj{"total_count": 1, "jobs": []any{f.json["repos/o/r/actions/jobs/500"]}}
	add := func(run obj, j obj) {
		f.runPages = append(f.runPages, run)
		path := fmt.Sprintf("repos/o/r/actions/runs/%d/attempts/1/jobs?per_page=100&page=1", run["id"])
		f.json[path] = obj{"total_count": 1, "jobs": []any{j}}
	}
	add(workflowRun(101, "push", "main", "2026-01-11T00:00:00Z", "failure", 0), job(501, 101, "test", "2026-01-11T00:05:00Z"))
	f.runPages = append(f.runPages, target)
	add(workflowRun(99, "push", "main", "2026-01-09T00:00:00Z", "failure", 0), job(499, 99, "test", "2026-01-09T00:05:00Z"))
	add(workflowRun(98, "pull_request", "a", "2026-01-08T00:00:00Z", "failure", 13), job(498, 98, "test", "2026-01-08T00:05:00Z"))
	add(workflowRun(97, "pull_request", "a", "2026-01-07T00:00:00Z", "failure", 13), job(497, 97, "test", "2026-01-07T00:05:00Z"))
	add(workflowRun(96, "pull_request", "b", "2026-01-06T00:00:00Z", "failure", 15), job(496, 96, "lint", "2026-01-06T00:05:00Z"))
	add(workflowRun(95, "pull_request", "c", "2026-01-05T00:00:00Z", "failure", 14), job(495, 95, "test", "2026-01-05T00:05:00Z"))
	add(workflowRun(94, "push", "main", "2026-01-04T00:00:00Z", "success", 0), job(494, 94, "test", "2026-01-04T00:05:00Z"))
	return f
}

var ref = JobRef{Owner: "o", Repo: "r", RunID: 100, JobID: 500}

func TestInvestigate(t *testing.T) {
	inv, err := Investigate(context.Background(), scenario(), ref, Options{Runs: 20, Logs: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.History) != 3 || inv.Unavailable != 1 || !inv.Partial {
		t.Fatalf("history %d unavailable %d partial %v", len(inv.History), inv.Unavailable, inv.Partial)
	}
	f := match.Analyze(inv.Current, inv.History)
	if len(f) != 1 || f[0].Relation != match.Strong {
		t.Fatalf("%+v", f)
	}
	c := f[0].Counts
	if c.StrongJobs != 3 || c.OtherPRs != 1 || c.BaseBranchJobs != 1 {
		t.Fatalf("%+v", c)
	}
	for _, h := range inv.History {
		if strings.Contains(h.Source.JobURL, "/runs/101/") {
			t.Fatal("future run used as earlier evidence")
		}
	}
}

func TestLogCap(t *testing.T) {
	inv, err := Investigate(context.Background(), scenario(), ref, Options{Runs: 20, Logs: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.History) != 1 || inv.Skipped["log_cap"] == 0 || !inv.Partial {
		t.Fatalf("%d %v", len(inv.History), inv.Skipped)
	}
}

func TestMismatchedRunRejected(t *testing.T) {
	f := scenario()
	f.json["repos/o/r/actions/jobs/500"] = job(500, 999, "test", "2026-01-10T00:05:00Z")
	if _, err := Investigate(context.Background(), f, ref, Options{Runs: 1, Logs: 1}); err == nil {
		t.Fatal("expected mismatch error")
	}
}

func TestListingFailureIsPartial(t *testing.T) {
	f := scenario()
	delete(f.json, "repos/o/r/actions/runs/99/attempts/1/jobs?per_page=100&page=1")
	inv, err := Investigate(context.Background(), f, ref, Options{Runs: 20, Logs: 5})
	if err != nil {
		t.Fatal(err)
	}
	if !inv.Partial || inv.Skipped["run_unreadable"] != 1 {
		t.Fatalf("%v", inv.Skipped)
	}
}

func TestRequestBudget(t *testing.T) {
	f := scenario()
	f.runPages = nil
	for id := int64(1000); id < 1099; id++ {
		f.runPages = append(f.runPages, workflowRun(id, "push", "main", "2026-01-01T00:00:00Z", "failure", 0))
		path := fmt.Sprintf("repos/o/r/actions/runs/%d/attempts/1/jobs?per_page=100&page=1", id)
		f.json[path] = obj{"total_count": 0, "jobs": []any{}}
	}
	inv, err := Investigate(context.Background(), f, ref, Options{Runs: 100, Logs: 5})
	if err != nil {
		t.Fatal(err)
	}
	if f.calls > maxRequests || !inv.Partial {
		t.Fatalf("calls %d partial %v", f.calls, inv.Partial)
	}
}

func TestParseJobURL(t *testing.T) {
	good := "https://github.com/o/r/actions/runs/1/job/2"
	for _, u := range []string{good, good + "#step:3:10", good + "?pr=5"} {
		if r, err := ParseJobURL(u); err != nil || r.URL() != good {
			t.Errorf("%s: %v", u, err)
		}
	}
	for _, u := range []string{
		"http://github.com/o/r/actions/runs/1/job/2",
		"https://github.com.evil.test/o/r/actions/runs/1/job/2",
		"https://x@github.com/o/r/actions/runs/1/job/2",
		"https://github.com:443/o/r/actions/runs/1/job/2",
		"https://github.com/o/../actions/runs/1/job/2",
		"https://github.com/o/%2e%2e/actions/runs/1/job/2",
		"https://github.com/o/r/actions/runs/0/job/2",
		good + "/extra",
		good + "?token=x",
	} {
		if _, err := ParseJobURL(u); err == nil {
			t.Errorf("accepted %s", u)
		}
	}
}

func TestCapBufferKeepsTail(t *testing.T) {
	c := &capBuffer{limit: 4, tail: true}
	for _, s := range []string{"abcd", "efgh", "ij"} {
		if _, err := c.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if got := string(c.bytes()); got != "ghij" || !c.truncated {
		t.Fatalf("%q %v", got, c.truncated)
	}
}
