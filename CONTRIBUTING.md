# Contributing

Describe the problem, desired result and one way to verify it. Branch from updated `main`, for example `git switch -c fix/selector-identity`. Add a failing regression, implement the smallest fix and document the user-visible change under Unreleased. Open a PR with evidence. Wait for CI and review before merging. See the [release process](docs/RELEASE.md).

For matching bugs, include two invented log excerpts, which one came first and the relation you expected. Maintainers can apply `false positive` or `missed match` alongside the relevant `area:` label. Use `needs reproduction` when the issue needs a smaller example. Keep sensitive reports in [private reporting](SECURITY.md).

Use Go 1.27.5 and Python 3.9+ for test tooling. The CLI uses only the Go standard library. From the root on Linux or macOS run the following.

```sh
gofmt -l .
go mod tidy -diff
go mod verify
go vet ./...
go test -count=1 ./...
go build -o gh-failtrail ./cmd/gh-failtrail
python3 contract/offline_acceptance.py --self-test
python3 contract/offline_acceptance.py ./gh-failtrail
```

On Windows use `python` and `gh-failtrail.exe`. Linux CI also runs `go test -race ./...` and `go test -fuzz=FuzzParse -fuzztime=30s ./internal/parse`. Neither the core tests nor the independent checks require an account. Use the pinned versions in CI for static analysis.

## Example regression

Compare `testdata/earlier_timing.log` with `testdata/current_timing.log`. The bound stays at 250 and the result should be strong. Substitute `testdata/threshold_500.log` for the earlier log. It must lose the strong match. Check identities, reasons and counts as well as the relation.

## Adding a parser

Create invented positive and negative examples in `internal/parse`. Recognize an anchored reporter header, extract the full relative file and title, and bound the body at the next failure. Map stable facts into `Signature`. Add cases for a renamed test, a parameter change, a retry, malformed input and a secret marker. Exercise all renderers through `internal/cli` and update the limitations. Keep the independent checker intact and never commit real logs. See [starter tasks](docs/ROADMAP.md) and the [code of conduct](CODE_OF_CONDUCT.md).
