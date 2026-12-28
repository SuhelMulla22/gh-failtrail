# Roadmap

## Good first contributions

- Add a synthetic Vitest suite-load failure with a nearby passing suite.
- Exercise Playwright filenames containing spaces and a title with literal separator characters.
- Add a regression for interleaved shards, including an example that must remain uncertain.

## Before expanding reporter support

Collect an independently labeled set of historical incidents. Measure missed recurrences and false matches per reporter. Improve handling of truncated blocks and ambiguous fork PRs without weakening the evidence requirements. Track performance on large synthetic logs. Consider a separate structured reporter parser only when representative fixtures and negative examples exist.
