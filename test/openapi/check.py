#!/usr/bin/env python3
# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (c) 2026 Noschvie
# Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service
"""Check api/openapi.yaml against the backend.

1. The document is valid OpenAPI.
2. Every response recorded by the API conformance tests
   (IRRIGATION_TEST_RECORD_DIR, see test/conformance/client.go) matches the
   document: status and body schema.

Differences that are already known are listed in a baseline file
(test/openapi/baseline-<backend>.txt). They are reported as "known" and do
not fail the check; a new difference fails it, and so does a baseline entry
that does not occur is noted, so it can be removed once the
document is aligned. Responses that a test
marked as expected deviation (deviations.go) or as undocumented are
reported apart.

Usage: check.py [--records DIR] [--backend go] [--require-all]
                [--update-baseline]
  --require-all       fail if an operation of the document was never recorded
  --update-baseline   write the current differences as the new baseline
"""

import argparse
import glob
import json
import sys
from collections import Counter, defaultdict
from pathlib import Path
from urllib.parse import urlsplit

import yaml
from openapi_core import OpenAPI
from openapi_core.testing import MockRequest, MockResponse
from openapi_spec_validator import validate

ROOT = Path(__file__).resolve().parents[2]
SPEC = ROOT / "api" / "openapi.yaml"
METHODS = {"get", "put", "post", "delete", "patch"}
HOST = "http://localhost:3000"

failures = []
known = []


def fail(msg):
    failures.append(msg)
    print("FAIL ", msg)


def operations(doc, backend):
    ops = {}
    for path, item in doc["paths"].items():
        for method, op in item.items():
            if method in METHODS and backend in op.get("x-backends", ["node", "go"]):
                ops[(method.upper(), path)] = op
    return ops


def report(msg, baseline, current):
    """A difference: known if listed in the baseline, else a failure."""
    current.add(msg)
    if msg in baseline:
        known.append(msg)
        print("known", msg)
    else:
        fail(msg)


def signature(e):
    """Stable description of a validation error without the response values,
    so that baseline entries do not depend on ids or timestamps."""
    cause = getattr(e, "__cause__", None)
    errors = getattr(cause, "schema_errors", None)
    if errors:
        parts = set()
        for se in errors:
            for err in (se.context or [se]):
                path = ".".join("[]" if isinstance(p, int) else str(p) for p in err.absolute_path) or "body"
                want = err.validator_value if err.validator in ("type", "format", "required") else ""
                parts.add(f"{path.replace('.[]', '[]')} {err.validator} {want}".strip())
        return "; ".join(sorted(parts))
    detail = cause or e
    text = str(detail).strip().splitlines()[0] if str(detail).strip() else type(detail).__name__
    return f"{type(e).__name__}: {text[:160]}"


def check_records(openapi, ops, directory, backend, require_all, baseline, current):
    files = sorted(glob.glob(str(Path(directory) / f"{backend}.jsonl")))
    if not files:
        fail(f"no records for backend {backend} in {directory}")
        return
    seen = Counter()
    deviations = defaultdict(set)
    undocumented = set()
    total = 0
    for f in files:
        for line in open(f, encoding="utf-8"):
            ex = json.loads(line)
            total += 1
            method, tpl, status = ex["method"], ex["path"], ex["status"]
            path = urlsplit(ex["url"]).path
            if ex.get("undocumented"):
                undocumented.add(f"{method} {tpl} -> {status}")
                continue
            if (method, tpl) not in ops:
                fail(f"{method} {tpl} ({ex['test']}): no operation in the document; "
                     "mark the call as Undocumented() or document it")
                continue
            seen[(method, tpl, status)] += 1
            body = ex.get("body")
            raw = json.dumps(body).encode() if body is not None else ex.get("bodyText", "").encode()
            ctype = (ex.get("contentType") or "").split(";")[0] or None
            req = MockRequest(HOST, method.lower(), path, path_pattern="/api" + tpl)
            resp = MockResponse(raw, status_code=status, content_type=ctype)
            try:
                openapi.validate_response(req, resp)
            except Exception as e:  # noqa: BLE001 - report every kind of mismatch
                msg = f"{method} {tpl} -> {status}: {signature(e)}"
                if ex.get("deviations"):
                    deviations[msg].update(ex["deviations"])
                    continue
                if msg not in current:
                    report(msg, baseline, current)
    print(f"records: {total}")
    for msg, ids in sorted(deviations.items()):
        print(f"expected deviation ({', '.join(sorted(ids))}): {msg}")
    for u in sorted(undocumented):
        print(f"undocumented: {u}")
    covered = {(m, t) for m, t, _ in seen}
    missing = sorted(set(ops) - covered)
    for m, t in missing:
        msg = f"operation {m} {t} never recorded"
        if require_all:
            fail(msg)
        else:
            print("note ", msg)
    print(f"operations covered: {len(covered)}/{len(ops)}, "
          f"distinct (operation, status): {len(seen)}")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--records")
    ap.add_argument("--backend", choices=["go"], default="go")
    ap.add_argument("--require-all", action="store_true")
    ap.add_argument("--update-baseline", action="store_true")
    args = ap.parse_args()

    baseline_file = Path(__file__).with_name(f"baseline-{args.backend}.txt")
    baseline = set()
    if baseline_file.exists():
        baseline = {l.strip() for l in baseline_file.read_text(encoding="utf-8").splitlines()
                    if l.strip() and not l.startswith("#")}
    current = set()

    doc = yaml.safe_load(SPEC.read_text(encoding="utf-8"))
    validate(doc)
    print(f"{SPEC.relative_to(ROOT)}: valid OpenAPI {doc['openapi']}")
    ops = operations(doc, args.backend)
    if args.records:
        check_records(OpenAPI.from_dict(doc), ops, args.records, args.backend,
                      args.require_all, baseline, current)

    if args.update_baseline:
        header = ("# Known differences between openapi.yaml and the backend "
                  f"\"{args.backend}\".\n# Written by test/openapi/check.py "
                  "--update-baseline; entries are removed as the document is aligned.\n")
        baseline_file.write_text(header + "".join(f"{m}\n" for m in sorted(current)), encoding="utf-8")
        print(f"baseline written: {baseline_file.relative_to(ROOT)} ({len(current)} entries)")
        return
    if args.records:
        for msg in sorted(baseline - current):
            print(f"note  baseline entry did not occur in this run (remove it once the document is aligned): {msg}")
    print(f"\nknown differences: {len(known)}")
    if failures:
        print(f"{len(failures)} failure(s)")
        sys.exit(1)
    print("OK")


if __name__ == "__main__":
    main()
