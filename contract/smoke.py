"""Exercise release flags and the real CLI from an unrelated directory."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

binary = Path(sys.argv[1]).resolve()
data = Path(__file__).resolve().parents[1] / "testdata"


def run(*args, code=0):
    with tempfile.TemporaryDirectory() as cwd:
        result = subprocess.run([binary, *args], cwd=cwd, capture_output=True, timeout=15)
    if result.returncode != code or (code and (result.stdout or not result.stderr)):
        raise SystemExit(f"unexpected CLI result for {args[0]}")
    if b"PRIVATE" in result.stdout + result.stderr or b"\x1b" in result.stdout + result.stderr:
        raise SystemExit("unsafe output")
    return result.stdout.decode().replace("\r\n", "\n")


if run("--version").strip() != f"gh-failtrail {sys.argv[2]} ({sys.argv[3]})":
    raise SystemExit("version or source revision mismatch")
demo = run("demo")
if "compare" not in run("--help") or demo != (data / "compare_timing.golden.txt").read_text(encoding="utf-8"):
    raise SystemExit("unexpected help or demo")
if f"```text\n{demo}```" not in (data.parent / "README.md").read_text(encoding="utf-8"):
    raise SystemExit("README demo does not match the binary")
if run("compare", data / "earlier_timing.log", data / "current_timing.log") != demo:
    raise SystemExit("timing fixtures and demo disagree")
changed = json.loads(run("compare", data / "earlier_timing.log", data / "threshold_500.log", "--format", "json"))
finding = changed["findings"][0]
if finding["relation"] != "possible" or "different_expected" not in finding["reasons"]:
    raise SystemExit("changed threshold example lost its explanation")
if "strong" not in run("demo", "--format", "markdown"):
    raise SystemExit("missing Markdown result")
run("https://user:PRIVATE@github.com/o/r/actions/runs/1/job/2", code=2)
run("compare", "missing.log", "other.log", code=1)
with tempfile.TemporaryDirectory() as temp:
    log = Path(temp) / "sample.log"
    log.write_bytes(b"\x1b[31mFAIL\x1b[0m a.ts > AUTH=PRIVATE\nError: HTTP 401\n")
    for fmt in ("text", "markdown", "json"):
        out = run("compare", log, log, "--format", fmt)
        if fmt == "json" and json.loads(out)["findings"][0]["error"]["http_status"] != 401:
            raise SystemExit("lost error code")
print("CLI smoke passed")
