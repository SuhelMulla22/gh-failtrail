package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SuhelMulla22/gh-failtrail/internal/report"
)

func run(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := Run(context.Background(), args, &out, &errOut, Deps{Version: "test"})
	return code, out.String(), errOut.String()
}

func write(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func compareJSON(t *testing.T, earlier, current string) report.Report {
	t.Helper()
	code, out, errOut := run("compare", write(t, "e.log", earlier), write(t, "c.log", current), "--format", "json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	var r report.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("bad JSON: %v", err)
	}
	return r
}

const (
	helper401 = "FAIL src/a.test.ts > api > reads user\nError: Request failed with HTTP 401\n ❯ src/client.ts:18:3\n"
	helper503 = "FAIL src/b.test.ts > api > writes user\nError: Request failed with HTTP 503\n ❯ src/client.ts:18:3\n"
	winPath   = "FAIL  src\\utils\\path.test.ts > paths > joins\r\nError: cannot resolve D:\\a\\demo\\demo\\src\\utils\\config.json\r\n"
	posixPath = "FAIL  src/utils/path.test.ts > paths > joins\nError: cannot resolve /home/runner/work/demo/demo/src/utils/config.json\n"
)

func playwright(browser string) string {
	block := "    Error: Timed out 5000ms waiting for expect(locator).toBeVisible()\n\n" +
		"    Locator: getByRole('button', { name: 'Submit' })\n    Expected: visible\n    Received: hidden\n\n"
	return "  1) [" + browser + "] › tests/login.spec.ts:12:5 › auth › logs in ─────\n\n" +
		block + "    Retry #1 ───────\n" + block
}

func TestRelations(t *testing.T) {
	first := "FAIL a.test.ts > s > one\nAssertionError: expected 200 to be 201\n"
	second := "FAIL a.test.ts > s > two\nTypeError: x is not a function\n"
	cases := []struct {
		name, earlier, current, status string
		relations                      []string
	}{
		{"helper", helper401, helper503, "complete", []string{"none"}},
		{"paths", winPath, posixPath, "complete", []string{"strong"}},
		{"matrix os", "RUNNER_OS: Windows\n" + winPath, "RUNNER_OS: Linux\n" + posixPath, "complete", []string{"possible"}},
		{"different error", first, "FAIL a.test.ts > s > one\nAssertionError: expected 500 to be 201\n", "complete", []string{"possible"}},
		{"browser", playwright("firefox"), playwright("chromium"), "complete", []string{"possible"}},
		{"same browser", playwright("chromium"), playwright("chromium"), "complete", []string{"strong"}},
		{"boilerplate", first, "##[error]Process completed with exit code 1.\n", "insufficient", []string{}},
		{"clean earlier", "✓ a.test.ts (1 test)\n", first, "insufficient", []string{"insufficient"}},
		{"two failures", first, first + second, "complete", []string{"strong", "none"}},
		{"echoed script", first, "##[group]Run echo\nFAIL a.test.ts > s > one\n##[endgroup]\n", "insufficient", []string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := compareJSON(t, c.earlier, c.current)
			if r.Status != c.status || len(r.Findings) != len(c.relations) {
				t.Fatalf("status %s, %d findings", r.Status, len(r.Findings))
			}
			for k, f := range r.Findings {
				if f.Relation != c.relations[k] || len(f.Reasons) == 0 {
					t.Errorf("finding %d: %s %v", k, f.Relation, f.Reasons)
				}
			}
		})
	}
}

func TestRetriesCountOnce(t *testing.T) {
	r := compareJSON(t, playwright("chromium"), playwright("chromium"))
	if len(r.Findings) != 1 || r.Findings[0].Occurrences != 2 || r.Findings[0].Counts.StrongJobs != 1 {
		t.Fatalf("%+v", r.Findings)
	}
}

func TestGolden(t *testing.T) {
	code, out, errOut := run("compare", "../../testdata/earlier_timing.log", "../../testdata/current_timing.log")
	if code != 0 {
		t.Fatal(errOut)
	}
	want, err := os.ReadFile("../../testdata/compare_timing.golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	if out != strings.ReplaceAll(string(want), "\r\n", "\n") {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
	code, out, _ = run("compare", "../../testdata/threshold_500.log", "../../testdata/current_timing.log", "--format=json")
	if code != 0 || strings.Contains(out, `"relation": "strong"`) {
		t.Fatalf("a changed bound must not be strong:\n%s", out)
	}
}

func TestPrivacy(t *testing.T) {
	log := "API_TOKEN: ghp_FAKEfake000000\n" +
		"FAIL src/auth.test.ts > auth > rejects FAKE_SECRET_value123\n" +
		"Error: request failed token=FAKESECRET999 https://example.invalid/x?sig=FAKESIG123\n" +
		"FAIL src/auth.test.ts > auth > pings @octocat\n" +
		"AssertionError: expected 'sk-FAKEfakeFAKEfake' to be 'Bearer FAKEbearer1234'\n"
	p := write(t, "s.log", log)
	for _, format := range []string{"text", "json", "markdown"} {
		code, out, errOut := run("compare", p, p, "--format", format)
		if code != 0 || strings.Contains(out+errOut, "FAKE") {
			t.Errorf("%s leaked or failed:\n%s%s", format, out, errOut)
		}
		if format == "markdown" && strings.Contains(out, "@octocat") {
			t.Errorf("live mention:\n%s", out)
		}
	}
}

func TestExitCodes(t *testing.T) {
	log := write(t, "a.log", helper401)
	cases := []struct {
		args []string
		code int
	}{
		{[]string{"--help"}, 0},
		{[]string{"--version"}, 0},
		{nil, 2},
		{[]string{"compare", log}, 2},
		{[]string{"compare", log, log, "--runs", "3"}, 2},
		{[]string{"compare", log, log, "--format", "xml"}, 2},
		{[]string{"compare", log, log + ".missing"}, 1},
		{[]string{"https://user:FAKEpw@github.com/o/r/actions/runs/1/job/2"}, 2},
		{[]string{"https://github.com/o/r/actions/runs/1/job/2", "--logs", "99"}, 2},
	}
	for _, c := range cases {
		code, out, errOut := run(c.args...)
		if code != c.code {
			t.Errorf("%v: exit %d, want %d", c.args, code, c.code)
		}
		if code != 0 && out != "" {
			t.Errorf("%v: stdout not empty on error", c.args)
		}
		if strings.Contains(errOut, "FAKEpw") {
			t.Error("credential echoed")
		}
	}
}

type simulatedAPI struct{}

func (simulatedAPI) Get(_ context.Context, p string, _ int, isLog bool) ([]byte, bool, error) {
	if isLog {
		return []byte("\x1b[31mFAIL\x1b[0m a.ts > ::warning::SECRET\nError: HTTP 401\n"), false, nil
	}
	switch p {
	case "repos/o/r/actions/jobs/2":
		return []byte(`{"id":2,"run_id":1,"run_attempt":1,"run_url":"https://api.github.com/repos/o/r/actions/runs/1","name":"test","started_at":"2026-01-10T00:00:00Z","conclusion":"failure"}`), false, nil
	case "repos/o/r/actions/runs/1/attempts/1":
		return []byte(`{"id":1,"workflow_id":2,"run_attempt":1,"repository":{"id":1,"full_name":"o/r"},"created_at":"2026-01-09T00:00:00Z"}`), false, nil
	default:
		return nil, false, errors.New("https://example.invalid/?sig=SECRET")
	}
}

func TestURLAndDemo(t *testing.T) {
	for _, format := range []string{"json", "text", "markdown"} {
		var out, diag bytes.Buffer
		code := Run(context.Background(), []string{"https://github.com/o/r/actions/runs/1/job/2#step:3:1", "--format", format, "--issues"}, &out, &diag, Deps{Transport: simulatedAPI{}})
		if code != 0 || strings.Contains(out.String()+diag.String(), "SECRET") || !strings.Contains(strings.ReplaceAll(out.String(), `\_`, "_"), "target_matrix_unconfirmed") || !strings.Contains(out.String(), "401") {
			t.Fatal(out.String(), diag.String())
		}
		if code, demo, _ := run("demo", "--format", format); code != 0 || !strings.Contains(demo, "327.5") {
			t.Fatal(demo)
		}
	}
	for _, arg := range []string{"--help=no", "--version=1", "--bad", "--issues=false", "--runs=bad", "--format"} {
		if c, _, _ := run(arg); c != 2 {
			t.Error(arg)
		}
	}
	if c, _, _ := run("demo", "--logs", "0"); c != 2 {
		t.Fatal(c)
	}
}

func TestExplainChangedEvidence(t *testing.T) {
	const head = "FAIL src/test.ts > receives data\n"
	for _, c := range []struct{ a, b, code, phrase string }{
		{"Error: HTTP 401", "Error: HTTP 503", "different_http_status", "HTTP status"},
		{"AssertionError: expected 450 to be less than 250", "AssertionError: expected 680 to be less than 500", "different_expected", "expected value"},
		{"Error: expect(locator).toBeVisible() failed\nLocator: #PRIVATE_A", "Error: expect(locator).toBeVisible() failed\nLocator: #PRIVATE_B", "different_selector", "selector"},
	} {
		a, b := write(t, "earlier.log", head+c.a), write(t, "current.log", head+c.b)
		for _, format := range []string{"text", "markdown", "json"} {
			status, out, diag := run("compare", a, b, "--format", format)
			want := c.phrase
			if format == "json" {
				want = c.code
			}
			if status != 0 || !strings.Contains(out, want) || strings.Contains(out+diag, "PRIVATE") {
				t.Errorf("missing explanation or secret in %s for %s", format, c.code)
			}
		}
	}
}
func TestCommandSecrets(t *testing.T) {
	for _, title := range []string{`login --password PRIVATE`, `login {"access_token":"PRIVATE"}`, `login --api-key PRIVATE`} {
		p := write(t, "s.log", "FAIL src/auth.ts > "+title+"\nError: HTTP 403\n")
		for _, format := range []string{"text", "markdown", "json"} {
			status, out, diag := run("compare", p, p, "--format", format)
			if status != 0 || strings.Contains(out+diag, "PRIVATE") {
				t.Error("unsafe output", format)
			}
		}
	}
}
