<p align="center">
  <img src="docs/failtrail.svg" width="84" height="84" alt="">
</p>
<h1 align="center">FailTrail</h1>
<p align="center">
  Find earlier occurrences of a failing Vitest or Playwright test from one GitHub Actions job URL.
</p>
<p align="center">
  <a href="https://github.com/SuhelMulla22/gh-failtrail/actions/workflows/ci.yml"><img alt="CI on main" src="https://github.com/SuhelMulla22/gh-failtrail/actions/workflows/ci.yml/badge.svg?branch=main"></a>
  <a href="https://github.com/SuhelMulla22/gh-failtrail/releases/latest"><img alt="Latest release" src="https://img.shields.io/github/v/release/SuhelMulla22/gh-failtrail"></a>
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/github/license/SuhelMulla22/gh-failtrail"></a>
</p>
<p align="center">
  <a href="#quick-start">Quick start</a> ·
  <a href="#investigate-a-job">Investigate a job</a> ·
  <a href="#read-the-evidence">Read the evidence</a> ·
  <a href="docs/TROUBLESHOOTING.md">Troubleshooting</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

A test just failed on your PR. Did it also fail on the base branch, on someone else's PR, or only on a retry of your commit?

FailTrail is a GitHub CLI extension. It checks recent runs of the same workflow, links to the jobs it found, and explains which details agree or differ. **No workflow changes required.** You can also compare two saved logs entirely offline.

## Quick start

Install [GitHub CLI](https://cli.github.com/), then run these commands on Linux, macOS or Windows (amd64 or arm64).

```sh
gh extension install SuhelMulla22/gh-failtrail
gh failtrail demo
```

The built-in demo compares two synthetic Vitest logs. Both observations exceed the same limit of 250. Try it anywhere, even outside a checkout.

```text
FailTrail  complete  |  1 current failure

TEST       parser > large input
File       src/parser.test.ts
Result     Matching earlier failure found (strong)
Why        same test, same specific error
Error      AssertionError: less than 250 (observed now: 327.5)
Evidence   earlier log, observed 257.3
Next check Compare the observed values and runner load against the limit.

Coverage   1 checked, 0 unavailable
Note       Recurrence alone cannot establish cause or clear a PR for merge.
```

## Investigate a job

Sign in with `gh auth login --hostname github.com`. In Actions, open the failed **job** and copy its URL. Look for both `/runs/` and `/job/`. A run overview alone cannot identify the failing matrix job.

```sh
gh failtrail https://github.com/oldwinter/linger/actions/runs/52095316607/job/161090694412
```

This public example depends on GitHub's log retention. Substitute your own job when the logs expire.

| To do this | Append to the job URL command |
| --- | --- |
| Limit history to 10 workflow runs and 2 earlier logs | `--runs 10 --logs 2` |
| Inspect the target and retry metadata without downloading earlier logs | `--logs 0` |
| Find potentially related issues in the same repository | `--issues` |
| Save a report to review before sharing | `--format markdown > report.md` |
| Read structured findings in a script | `--format json` |

### Compare local logs

Put the earlier plain-text log first. Each finding describes a failure in the **current** log. Neither `compare` nor `demo` contacts GitHub.

```sh
gh failtrail compare earlier.log current.log
gh failtrail compare earlier.log current.log --format json
```

From a checkout, try changing the assertion bound while keeping the test name the same.

```sh
gh failtrail compare testdata/earlier_timing.log testdata/threshold_500.log
```

The result drops to `possible` because the expected value changed from 250 to 500.

## Read the evidence

| Finding | What the logs support | What to check next |
| --- | --- | --- |
| `strong` | The same test and specific error appeared in a comparable log. | Open the earlier job and compare the failing step. |
| `possible` | The test looks related, but evidence differs or is incomplete. | Compare the selector, assertion, environment and PR association. |
| `none` | Recognized history contained other tests. | Widen the search window or reproduce locally. |
| `insufficient` | No independent comparison was available. | Check skipped jobs, expired logs and retry evidence. |

FailTrail recognizes Vitest `FAIL` blocks and numbered Playwright failures. It compares the file, full title, reporter, project and error details. Line numbers and measured durations can change. Different HTTP codes, selectors, assertion bounds or known operating systems block a strong match. A shared helper or generic timeout alone is insufficient.

Repeats count once per job. Same-commit retries are separate from independent history. A passing rerun cannot establish that the specific test ran. A `partial` investigation can still contain useful evidence. Review coverage and limitations before drawing conclusions.

**For scripts**, use [schema 1 JSON](docs/ARCHITECTURE.md). Exit `0` means analysis finished, including inconclusive results. Exit `1` indicates a read or API failure and `2` indicates invalid input. Diagnostics go to standard error.

## Privacy and limits

- GitHub.com only. FailTrail uses read-only `gh api` requests with your account. It needs Actions and repository metadata access, plus PR or issue read access for those lookups. It never posts comments, reruns jobs or sends logs to an AI service.
- Only `--issues` sends up to three filtered test or file identifiers to GitHub Search. Hits are unverified suggestions. Reports omit raw messages, selectors and signed URLs. Review names, paths, branch labels and numbers before sharing.
- Defaults are 20 previous runs and 5 historical logs. The ranges are 1–100 and 0–20 respectively. The budget is 60 metadata requests, 60 seconds per request and four minutes overall.
- FailTrail reads logs serially and considers the last 16 MiB and up to 150,000 newline separators per log. It drops lines over 4 KiB, inspects up to 200 lines per error block and reports up to 50 distinct failures. Custom reporters, interleaved output, renamed jobs and missing metadata can hide matches.

## Installation and maintenance

```sh
gh failtrail --help
gh failtrail --version
gh extension upgrade failtrail
gh extension remove failtrail
```

Upgrade applies to unpinned release installs. See [troubleshooting](docs/TROUBLESHOOTING.md) for pinned versions, rollback and missing logs.

### Build from source

The CLI uses the Go standard library. CI runs Go 1.27.5. From the repository root on Linux or macOS, run

```sh
go build -o gh-failtrail ./cmd/gh-failtrail
./gh-failtrail demo
```

On Windows, use PowerShell.

```powershell
go build -o gh-failtrail.exe ./cmd/gh-failtrail
.\gh-failtrail.exe demo
```

For a local extension install, build in a directory named `gh-failtrail` and run `gh extension install .` there. Keep local and release installs separate.

## Contribute

The CLI passes local logs or bounded GitHub history to the parser and matcher, then renders the evidence as text, Markdown or JSON. See [architecture](docs/ARCHITECTURE.md), [evaluation](docs/EVALUATION.md) and the [roadmap](docs/ROADMAP.md).

Found a wrong match? [Open an issue](https://github.com/SuhelMulla22/gh-failtrail/issues/new/choose) with a small invented example. Keep real logs private. Read the [contribution guide](CONTRIBUTING.md) or [report a security concern privately](SECURITY.md).

[Changelog](CHANGELOG.md) · [Release process](docs/RELEASE.md) · [MIT license](LICENSE)
