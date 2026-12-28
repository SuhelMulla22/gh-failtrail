# Roadmap

## Good first contributions

- Add a synthetic Vitest suite-load failure with a nearby passing suite.
- Add a synthetic Playwright fixture with a retry that changes its error and a separate failed test.
- Investigate how to associate interleaved shards with individual test records when reliable prefixes exist.

## Before expanding reporter support

Collect an independently labeled set of historical incidents. Measure missed recurrences and false matches per reporter. Improve handling of truncated blocks and ambiguous fork PRs without weakening the evidence requirements. Track performance on large synthetic logs. Consider a separate structured reporter parser only when representative fixtures and negative examples exist.
