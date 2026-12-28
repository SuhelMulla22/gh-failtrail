# How an investigation works

1. `cmd/gh-failtrail` owns cancellation, the four-minute deadline and build identity. `internal/cli` validates arguments, reads bounded local files, and maps outcomes to exit codes.
2. `internal/github` validates GitHub.com job URLs and reconstructs API paths. Its injected transport runs `gh api` with an argument array, explicit host and GET. It captures both streams and drops debug settings. The GitHub CLI follows the [job log redirect](https://docs.github.com/en/rest/actions/workflow-jobs). Only a recognized ANSI refusal enables a captured log retry. No raw subprocess output goes to a report.
3. `internal/parse` strips timestamps, terminal sequences and echoed run groups. It recognizes reporter headers and the first error block, normalizes workspace paths, and deduplicates by reporter, file, title, project and signature. Each body is bounded to 200 lines. The parser considers at most 512 raw records and 50 distinct failures per log.
4. `internal/match` compares each current failure with the best evidence per job. An ordering assertion can change its observation but must retain its bound. Equality assertions retain both sides. A different selector, browser or status blocks a strong match. Specific evidence is required even if frames coincide.
5. `internal/redact` checks identifiers for controls and credential patterns. `internal/report` emits text, escaped Markdown or JSON. Raw messages remain internal. Treat displayed identifiers as potentially sensitive.

## Selecting history

The selected job determines the run attempt. The attempt's job list must identify a unique matching name. Job labels must agree. Require earlier creation and start times and reject inconsistent run links. For PR events the base comes from the associated PR or a unique commit-head association. A same-repository push uses its own branch as the baseline. If the PR head has moved, an earlier run can still count as the same PR when GitHub explicitly names only the known target PR and the source repository ID and branch agree. A shared branch alone is insufficient. Missing PR provenance prevents a strong PR match.

Read at most three pages of 100 runs and five pages of 100 jobs per attempt. Within the selected window, prioritize base and distinct PRs before repeated PRs. Look back up to two attempts per earlier run. Check up to three attempts on either side of the selected attempt and reserve one log slot for previous attempts when the budget permits. Only later job conclusions are reported. Sort dated evidence newest first. Count distinct other PR numbers among strong matches. Keep same-commit evidence separate.

Each metadata response is limited to 8 MiB. A server error permits one metadata retry within the 60-call budget. Stop on rate limits. Log capture retains a 16 MiB tail and fails above a 256 MiB stream. There is one request in flight. Counters describe application calls, excluding redirects and an internal CLI compatibility retry.

## JSON schema 1

`schema_version` is the integer 1. `status` is `complete`, `partial` or `insufficient`. `findings` and `limitations` are arrays. `coverage` always has `checked` and `unavailable`, with optional `skipped`, `runs_considered`, `metadata_requests`, `log_requests` and `logs_without_recognized_failure`. Online reports include `target` and optionally `later_reruns` and `potential_issues`.

Findings sort by displayed file and title. Inspect `test`, `environment`, `error`, `occurrences_in_job`, `relation`, `reasons`, `matches`, `weak_evidence`, optional `earlier_attempts`, `counts` and `next_check`. `strong_jobs` excludes retries. The separate `same_run_attempts` count covers matching earlier attempts of the same run. A separate run on the same revision is labeled `same_commit`.

The parser removes timestamps from log prefixes while preserving literal assertion values. A port, timestamp or space inside a compared string can be meaningful. Playwright suite separators retain their original identity internally. Only the display title uses `>`. When an absolute path cannot be mapped to the workspace, the report uses its basename and adds `unverified_path` to a potential match. Search skips uncertain paths and checks whole identifiers before extracting a term.

An error cut at the 200-line limit adds `body_truncated` to the limitations. Dropping a line over 4 KiB inside an error also prevents a strong match. Either condition can produce `incomplete_error`. When both values are known, `different_error` can carry `different_http_status`, `different_expected` or `different_selector`. Raw selectors and string operands stay internal.

Other reasons include `same_test`, `same_error`, `different_error`, `different_environment`, `different_runner`, `different_test`, `shared_frame_only`, `no_same_test`, `no_specific_error`, `generic_timeout`, `environment_partially_unknown`, `unknown_provenance`, `retry_only`, `no_history_checked` and `no_failure_signal_in_history`. Clients should ignore unfamiliar additive fields and surface unknown reason codes.
