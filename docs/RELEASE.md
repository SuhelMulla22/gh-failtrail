# Maintainer guide

## From report to main

1. Confirm `gh api --hostname github.com user --jq .login` is `SuhelMulla22`. Check the origin points to `SuhelMulla22/gh-failtrail`, inspect `git status -sb`, open PRs, workflows, tags, drafts and the latest release. Preserve local changes. Resume an outstanding first launch before planning another release.
2. Reproduce the reported behavior on an updated main and create a short-lived branch such as `git switch -c fix/selector-identity`. Record what should change, add a failing regression, fix it and follow [the contributor checks](../CONTRIBUTING.md). Run a fresh [public smoke](EVALUATION.md) using read-only credentials.
3. Review the complete diff for secrets, private data, unintended permission changes, untracked dependencies, version compatibility and docs. Use synthetic examples. Push only the scoped branch and open a PR with test evidence. Review all checks, repair failures on the branch and wait for required reviews. Never approve your own PR. Merge by an allowed method.
4. Review the delta since the previous tag. Include the changelog in the PR or a reviewed follow-up. Use a heading like `## v0.1.0` with a bullet list of changes, fixes, limitations, migration and upgrade instructions. The workflow extracts this section as notes. Never tag setup alone or an unchanged release.

## Compatibility

Follow [Semantic Versioning](https://semver.org/). Start at `v0.1.0`. A compatible correction could become `v0.1.1`. Features and new reporters increment the minor version, for example `v0.2.0` and `v0.3.0`. Before 1.0, incompatible changes also require a minor bump, explicit migration notes and a schema increment for breaking JSON changes. Keep flags, exit codes, privacy and platform support compatible on patch releases. Reserve 1.0 for an agreed stable interface. This pipeline only accepts stable three-part tags. Keep experiments untagged.

## Launch gate

For an empty public repository, enable Issues and private vulnerability reporting, confirm the Security tab offers private reporting, and verify the description and topics. Check branch protections without weakening them. Use a clean clone and rerun local tests, the acceptance checker and the live job. Inspect the push CI run on the **exact main SHA**, including all hosted platforms, before tagging. Verify each action ref against the upstream tag when updating pins. Keep CI and release Go versions in sync.

The following Bash commands are for the first launch only. Use an authenticated maintainer credential and substitute the reviewed SHA. Stop on any mismatch. Inspect remote tags and drafts first.

```bash
set -euo pipefail
git fetch origin main --tags
tag=v0.1.0
sha=$(git rev-parse origin/main)
test "$sha" = "$TESTED_SHA"
test "$(git rev-parse HEAD)" = "$sha"
test -z "$(git status --porcelain)"
git tag -a "$tag" "$sha" -m "FailTrail $tag"
git push origin "refs/tags/$tag"
gh run list --workflow release.yml --commit "$sha"
```

Use `gh run watch RUN_ID --exit-status` with the returned ID. The workflow checks the tag object, main, successful push CI, previous release and release order. It repeats CI, builds once for each of six platforms and runs the exact assets on native runners. Only the final job can write contents. It verifies the archive inventory and checksums, uploads direct [extension binaries](https://docs.github.com/en/github-cli/github-cli/creating-github-cli-extensions) to a draft and compares downloaded files before publishing. No overlapping publishers.

## After publication

Verify the public page and the latest release API, tag commit, all six direct assets and `SHA256SUMS`. From an empty directory run `gh release download "$tag"` then `sha256sum -c SHA256SUMS` on Linux. Compare against the workflow build. Check that the latest API returns the intended stable version.

Use an isolated authenticated profile on a disposable runner with no local extension. Use absolute fixture paths in `EARLIER` and `CURRENT` and an accessible failed job in `JOB_URL`. Run outside the checkout.

```sh
gh extension install SuhelMulla22/gh-failtrail
gh failtrail --help
gh failtrail --version
gh failtrail demo
gh failtrail compare "$EARLIER" "$CURRENT" --format json
gh failtrail "$JOB_URL"
gh extension upgrade failtrail
gh extension remove failtrail
```

Check version and revision, expected relations, coverage and exit statuses. An already-current response on the first release only verifies invocation. Before subsequent launches retain an unpinned installation of the previous latest release in a separate disposable profile. Confirm the old version, publish, run `gh extension upgrade failtrail`, verify the new version, regression, demo and live job. Do not count a pinned reinstall as an upgrade.

## Failure and rollback

- If tests or the build failed transiently, verify the same SHA, main and tag and use **Re-run failed jobs**. Do not push another tag to retry.
- If a draft exists, stop and inspect it. Compare the original successful build artifact with every download, checksum and notes. Confirm main and tag still match and all checks passed. Only if every byte agrees may the maintainer finish that same draft with `gh release edit "$tag" --draft=false --latest`. For an incomplete unpublished draft, preserve evidence, remove only the confirmed failed draft without deleting its tag, and rerun the failed publisher with the original artifacts. Never recreate missing artifacts under a published version.
- For a released defect, warn users in release notes and designate the known-good release as latest. Roll back a disposable install with `gh extension install SuhelMulla22/gh-failtrail --pin "$GOOD_TAG" --force`. Explain the pin before users opt in. If no prior release exists, recommend removal. Fix the actual defect through a new reviewed patch. Never move a tag or overwrite published binaries.
