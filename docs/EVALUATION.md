# Evaluation and reproduction

## Offline

Run `gh failtrail demo` or compare the two timing fixtures in `testdata`. The synthetic test titled `parser > large input` has observations 257.3 and 327.5 against 250. Substitute the 500-bound fixture to exercise a negative case. For repeatable parser and matcher costs use `go test -bench=. -benchmem ./...` in Bash or quote `'-bench=.'` in PowerShell. The benchmark uses synthetic data and excludes GitHub latency.

## Live smoke

Choose a public failed job with visible logs. With a signed-in GitHub CLI, try this historical example while available.

```sh
gh failtrail https://github.com/oldwinter/linger/actions/runs/52095316607/job/161090694412 --format json
```

Verify the selected attempt in Actions. Compare the full test and file, assertion bound, observed value and browser or shard with the UI. Check the historical links manually. Confirm the time ordering, job labels, PR provenance and any later reruns. Never archive raw third-party logs. Report expiry separately and select a fresh failure if needed. Live tests stay outside contributor CI.

## Measuring accuracy

The smoke checks during development covered public Vitest and Playwright jobs, timing assertions, repeated failures, a changed error, later job success and unavailable logs. They were selected while developing the tool. They cannot establish precision or recall.

For an independent evaluation, label at least 30 unseen incidents from three or more repositories before running a fixed build. Include renamed tests and misleading helper frames. Record the SHA, OS, CLI versions, flags, elapsed time, metadata and log counts, skipped jobs and unavailable evidence. Count correct and incorrect strong matches, missed known occurrences and abstentions separately. Use only independently labeled comparable incidents for recall. Compare the same incidents and access conditions for any competing tool, distinguishing unsupported input from an incorrect answer. No head-to-head accuracy results are available.
