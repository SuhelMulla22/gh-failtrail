# Changelog

## Unreleased

## v0.1.1 — more precise failure comparisons

- Preserve literal timestamps, ports, whitespace and longer assertion diffs. Distinguish Playwright title text from nested suites.
- Treat ambiguous absolute paths, incomplete assertions and cut-off error blocks conservatively. These comparisons may now return `possible`.
- Explain changed HTTP status, selector or expected value in all output formats. Offline reports omit unrelated PR counts.
- Filter additional credential patterns and check complete identifiers before optional issue search.

Upgrade with `gh extension upgrade failtrail`. Flags and exit codes are unchanged. JSON remains at schema 1 with additional reason codes. Use JSON for automation because human-readable output changed. Missing metadata and expired logs can still limit results.

## v0.1.0 — initial release

- Investigate a failed GitHub Actions job with bounded, read-only history, separate retry evidence and optional issue search.
- Compare Vitest and Playwright logs offline or try the built-in demo.
- Inspect matching reasons and limitations in text, Markdown or schema 1 JSON.
- Recognize an earlier commit of the same PR when GitHub reports its newer head and the run association is corroborated.
- Preserve paths containing spaces in project-labeled Vitest and Playwright logs. Keep retry text inside test titles and flag conflicting shards.
- Preserve assertion bounds, selectors, parameters and HTTP status differences. Suppress ambiguous matrix matches and filter sensitive identifiers.

Known limits include GitHub.com only, text reporters, finite history, log retention and uncertain PR associations. Review reports before sharing them.

Install with `gh extension install SuhelMulla22/gh-failtrail`. Use `gh extension upgrade failtrail` for future unpinned upgrades. This first version has no previous public interface to migrate.
