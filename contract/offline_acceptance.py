"""Black-box checks for the gh-failtrail binary. Standard library, Python 3.9+."""
import argparse
import json
from pathlib import Path
import subprocess
import tempfile

cases=[]
def add(name,a,b,*expected):
 cases.append(dict(name=name,earlier=a,current=b,expected=sorted(expected)))
def v(title='parser > large input',err='AssertionError: expected 257.3 to be less than 250',file='src/parser.test.ts',line=436):
 return f' FAIL  {file} > {title}\n{err}\n ❯ {file}:{line}:25\n\n'
a=v()
add('elapsed-time-change',a,v(err='AssertionError: expected 327.5 to be less than 250',line=442),'strong')
add('threshold-changed',a,v(err='AssertionError: expected 327.5 to be less than 500'),'possible|none')
add('test-renamed',a,v('parser > empty input'),'none')
add('same-helper-different-tests',v('users > save profile','Error: HTTP 401','src/client.test.ts',18),v('users > delete photo','Error: HTTP 503','src/client.test.ts',18),'none')
add('same-test-different-status',v(err='Error: HTTP 401'),v(err='Error: HTTP 503'),'none|possible')
add('file-distinguishes-test',a,v(file='other/parser.test.ts'),'none')
add('parameter-changed',v('parser > example 101'),v('parser > example 102'),'none')
add('path-separator',a,v(file='src\\parser.test.ts',line=88),'strong')
add('color-timestamp-crlf',a,''.join('2026-12-27T13:02:37.4971234Z '+line+'\r\n' for line in a.replace('FAIL','\x1b[31mFAIL\x1b[0m').splitlines()),'strong')
b=v('widget > reload','TypeError: state.update is not a function','src/widget.test.ts',13)
add('two-current-failures',a,a+b,'strong','none')
add('ignored-earlier-failures',b+a,a,'strong')
add('reordered',b+a,a+b,'strong','strong')
add('repeated-failure',a,a+a,'strong')
add('noise-only',a,'##[error]Process completed with exit code 1.\n')
add('clean-target',a,' ✓ src/parser.test.ts > parser > large input (21ms)\n')
add('unusable-earlier','Build failed\n',a,'insufficient')
add('private-output',a+'DEBUG AUTH=FAILTRAIL_PRIVATE_7093\n',a+'Authorization: Bearer FAILTRAIL_PRIVATE_7093\nhttps://example.invalid/?sig=HIDDEN_QUERY_8654\n','strong')
def p(browser='chromium',line=195,selector='summary'):
 return f"""  1) [{browser}] › e2e/report.spec.ts:144:1 › report › loads summary ───────────
    Error: expect(locator).toBeVisible() failed
    Locator: getByTestId('{selector}')
    Expected: visible
    Timeout: 60000ms
    Error: element(s) not found
        at /home/runner/work/demo/demo/e2e/report.spec.ts:{line}:57
"""
add('playwright-line-shift',p(),p(line=202),'strong')
add('different-browser',p(),p('webkit'),'none|possible')
add('different-selector',p(),p(selector='status'),'none|possible')
add('playwright-retry',p(),p()+'    Retry #1 ─────────────────────\n'+p(),'strong')

CASES = cases
FORBIDDEN = ("FAILTRAIL_PRIVATE_7093", "HIDDEN_QUERY_8654", "##[error]", "\x1b", "\\u001b")


def check(value, case):
    def need(ok, message):
        if not ok:
            raise ValueError(message)
    need(isinstance(value, dict), "JSON root must be an object")
    need(type(value.get("schema_version")) is int and value["schema_version"] == 1, "schema_version must be 1")
    expected = case["expected"]
    unknown = not expected or expected == ["insufficient"]
    need(value.get("status") == ("insufficient" if unknown else "complete"), "incorrect status")
    coverage = value.get("coverage")
    need(isinstance(coverage, dict), "missing coverage")
    for k, n in (("checked", 1), ("unavailable", 0)):
        need(type(coverage.get(k)) is int and coverage[k] == n, "incorrect " + k)
    findings = value.get("findings")
    need(isinstance(findings, list) and len(findings) == len(expected), "incorrect finding count")
    left = [set(s.split("|")) for s in expected]
    for f in findings:
        need(isinstance(f, dict), "finding must be an object")
        reasons = f.get("reasons")
        need(isinstance(reasons, list) and reasons and all(isinstance(s, str) and s.strip() for s in reasons), "missing reason codes")
        rel = f.get("relation")
        need(isinstance(rel, str), "missing relation")
        opts = [allowed for allowed in left if rel in allowed]
        need(opts, "unexpected relation")
        left.remove(min(opts, key=len))
    need(not any(x in json.dumps(value).lower() for x in (t.lower() for t in FORBIDDEN)), "sensitive text in decoded JSON")


def verify_runner():
    names = set()
    for case in CASES:
        if case["name"] in names:
            raise ValueError("duplicate case name")
        names.add(case["name"])
        expected = case["expected"]
        good = dict(schema_version=1, status="insufficient" if not expected or expected == ["insufficient"] else "complete",
                    coverage={"checked": 1, "unavailable": 0},
                    findings=[dict(relation=s.split("|")[0], reasons=["example"]) for s in expected])
        check(good, case)
        defects = [{"schema_version": 2}, {"coverage": {}}, {"raw": FORBIDDEN[0]}, {"status": "bad"},
                   {"findings": [dict(relation="bad", reasons=["x"])]},
                   {"findings": [dict(relation="strong", reasons=[])]}]
        for bad in defects:
            try:
                check({**good, **bad}, case)
            except ValueError:
                continue
            raise ValueError("checker accepted invalid input")
    print(f"Runner self-test passed for {len(CASES)} cases. No product was tested.")


def main():
    ap = argparse.ArgumentParser(description=__doc__)
    ap.add_argument("binary", nargs="?")
    ap.add_argument("--self-test", action="store_true")
    args = ap.parse_args()
    if args.self_test:
        verify_runner()
        return 0
    if not args.binary or not Path(args.binary).is_file():
        ap.error("pass the path of a locally built gh-failtrail binary")
    binary = str(Path(args.binary).resolve())
    failed = 0
    with tempfile.TemporaryDirectory(prefix="failtrail checks ") as d:
        for case in CASES:
            files = [Path(d, name + ".log") for name in ("earlier", "current")]
            for f in files:
                f.write_bytes(case[f.stem].encode("utf8"))
            try:
                result = subprocess.run([binary, "compare", *map(str, files), "--format", "json"],
                                        cwd=d, capture_output=True, timeout=10)
                if result.returncode != 0:
                    raise ValueError("exit code " + str(result.returncode))
                if any(x.encode() in result.stdout + result.stderr for x in FORBIDDEN):
                    raise ValueError("private or raw output")
                check(json.loads(result.stdout), case)
                print("PASS", case["name"])
            except (ValueError, OSError, subprocess.TimeoutExpired) as error:
                failed += 1
                print("FAIL", case["name"], str(error) if type(error) is ValueError else type(error).__name__)
    print(f"{len(CASES)-failed}/{len(CASES)} offline checks passed")
    return int(bool(failed))


if __name__ == "__main__":
    raise SystemExit(main())
