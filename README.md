# FailTrail

Give FailTrail a failed GitHub Actions job URL to see where the same Vitest or Playwright failure appeared before and what the logs actually support.

## Quick start

Install [GitHub CLI](https://cli.github.com/) and use the latest published binary release. If no release is available for your platform, [build from source](#build-from-source).

```sh
gh extension install SuhelMulla22/gh-failtrail
gh failtrail --version
gh failtrail demo
```

The demo uses synthetic logs through the same parser and matcher as `compare`. It works offline, including outside a source checkout.

```text
FailTrail: 1 current failure(s), status complete

TEST       parser > large input
File       src/parser.test.ts
Result     Matching earlier failure found (strong)
Why        same test; same specific error
Error      AssertionError: less_than 250 (observed now: 327.5)
Evidence   strong: 1 job(s) on 0 other PR(s); possible: 0 job(s)
  strong   earlier log (local_file), observed 257.3
Next check Compare the observed values and runner load against the limit.

Coverage   1 checked, 0 unavailable
Note       A matching log shows recurrence, not cause. It does not clear a PR.
```

## Investigate a failed job

Sign in with `gh auth login --hostname github.com`. Copy the **job** URL from Actions, including both numeric IDs. A workflow overview alone cannot identify the failing matrix job. This public example depends on log retention.

```sh
gh failtrail https://github.com/oldwinter/linger/actions/runs/52095316607/job/161090694412
```

Append `--format json` for scripts or `--format markdown` for a report. Add `--issues` to search this repository's issues for up to three filtered test or file identifiers. Hits are suggestions. FailTrail never posts a comment or reruns a job.

To compare files locally, put the earlier log first.

```sh
gh failtrail compare earlier.log current.log
gh failtrail compare earlier.log current.log --format json
gh failtrail --help
```

### Reading a report

| Result | Evidence |
| --- | --- |
| `strong` | Same relative file, full test title, reporter, compatible environment and specific error |
| `possible` | Same identity with different or uncertain error, environment or PR evidence |
| `none` | Recognized history contains different tests |
| `insufficient` | No usable independent comparison |

A report can be `partial` even when a match was found. Check skipped counts, limitations, links and next checks. Repeats within a job count once. Earlier attempts and later reruns stay separate from independent history. A passing job cannot prove that any specific test ran. Recurrence cannot establish the cause, prove flakiness or clear a PR for merge.

Vitest `FAIL` blocks and numbered Playwright failures retain nested titles, parameters, browser projects, selectors, status codes and assertion bounds. Source positions and changing observations in ordering assertions can vary. A shared helper or generic timeout is insufficient. Custom reporters, missing metadata, renamed jobs, truncated output and interleaved failures can hide evidence. GitHub.com only.

### Limits and permissions

- URL mode reads with `gh api` using your account. Grant access to Actions and repository metadata, plus PR and issue read access for those lookups. No workflow changes, uploaded logs or AI services are required.
- `--runs` considers 20 previous runs of the same workflow (1–100). `--logs` permits 5 historical logs (0–20) in addition to the target. Use zero for target analysis and rerun metadata only.
- At most 60 metadata calls, 60 seconds per call and four minutes per invocation. Logs are read serially. Only the last 16 MiB and up to 150,000 newline separators per log are considered. Lines over 4 KiB are discarded. Up to 50 distinct failures are reported.
- Reports omit raw errors, selectors and signed links. Names, paths, branches, numbers and project labels can still be sensitive. Review before sharing. Only `--issues` sends filtered log identifiers to GitHub Search.
- Standard output contains the report. Diagnostics go to standard error. Exit 0 includes inconclusive analysis, 1 means a fatal read or API error, and 2 means invalid input. JSON uses schema version 1.

## Build from source

Use a current Go toolchain (CI uses Go 1.27.5). From the project root run the following on Linux or macOS.

```sh
go build -o gh-failtrail ./cmd/gh-failtrail
./gh-failtrail compare testdata/earlier_timing.log testdata/current_timing.log
```

On Windows use PowerShell.

```powershell
go build -o gh-failtrail.exe ./cmd/gh-failtrail
.\gh-failtrail.exe demo
```

To install locally, build in a directory named `gh-failtrail` and run `gh extension install .` there. Keep development installs separate from release installs. Release targets are Linux, macOS and Windows on amd64 and arm64.

## Maintenance

Use `gh extension upgrade failtrail` for an unpinned release install and `gh extension remove failtrail` to uninstall. See [troubleshooting](docs/TROUBLESHOOTING.md) for missing logs, authentication, pinned versions and rollback.

The CLI hands local logs or bounded GitHub history to a pure parser and matcher, then renders the evidence. See [architecture and JSON](docs/ARCHITECTURE.md), [evaluation](docs/EVALUATION.md), [roadmap](docs/ROADMAP.md), [contributing](CONTRIBUTING.md), [security](SECURITY.md) and [releases](docs/RELEASE.md).

[MIT license](LICENSE)
