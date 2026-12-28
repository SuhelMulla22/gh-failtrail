# Troubleshooting

| Symptom | Next check |
| --- | --- |
| Extension missing | Check `gh extension list` and the published release assets for your OS and architecture. See the [source build](../README.md#build-from-source) if your target is unavailable. |
| Invalid URL | Copy the job page on github.com. Keep `/actions/runs/123/job/456`. Remove unexpected query parameters. A step fragment such as `#step:3:10` is safe. |
| Authentication or permission error | Run `gh auth status --hostname github.com` locally and check your active account, organization SSO and Actions read access. Never paste authentication output into an issue. |
| Forbidden, missing or expired logs | Open the job in the browser. A private job may be indistinguishable from a missing one. Use `compare` if you saved the logs. |
| Rate limit or timeout | Wait for the API budget to reset, or try `--runs 5 --logs 1`. |
| Inconclusive or partial | Inspect `coverage` and `limitations`. Check the reporter, full test name, selected attempt and runner labels. A checked log can lack a recognizable failure. |
| Colored logs fail | Upgrade GitHub CLI. Versions 2.89.0 and 2.108.0 were tested with captured colored output. Avoid printing raw logs or signed URLs to a terminal. |
| Version stays pinned | Inspect `gh extension list`. A local install follows its local binary. Keep intentional pins. See the [release guide](RELEASE.md) before switching versions. |

Offline comparisons expect two regular UTF-8 text files. Use `--` before names that start with a dash. The executable runs from any directory when supplied with valid paths.
