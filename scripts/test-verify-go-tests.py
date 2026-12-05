#!/usr/bin/env python3
"""Exercise the candidate test-result gate without starting any runtime."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("verify-go-tests.py")
REQUIRED = "nextbox/internal/core.TestLocalProtocolTraffic"


def event(action, test=None, package="nextbox/internal/core"):
    result = {"Action": action, "Package": package}
    if test is not None:
        result["Test"] = test
    return result


class RequiredGoTests(unittest.TestCase):
    def check_output(self, content, success):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "tests.jsonl"
            path.write_text(content)
            result = subprocess.run(
                [sys.executable, str(SCRIPT), "--require", REQUIRED, str(path)],
                capture_output=True, text=True,
            )
        self.assertEqual(result.returncode, 0 if success else 1, result.stdout + result.stderr)

    def check_gate(self, events, success):
        self.check_output("".join(json.dumps(item) + "\n" for item in events), success)

    def test_accepts_required_run_and_pass(self):
        self.check_gate([
            event("run", "TestLocalProtocolTraffic"),
            event("pass", "TestLocalProtocolTraffic"), event("pass"),
        ], True)

    def test_rejects_required_skip(self):
        self.check_gate([
            event("run", "TestLocalProtocolTraffic"),
            event("skip", "TestLocalProtocolTraffic"), event("pass"),
        ], False)

    def test_rejects_missing_required_test(self):
        self.check_gate([event("pass")], False)

    def test_rejects_failure_even_if_required_test_passed(self):
        self.check_gate([
            event("run", "TestLocalProtocolTraffic"),
            event("pass", "TestLocalProtocolTraffic"),
            event("fail", "TestOther"), event("fail"),
        ], False)

    def test_rejects_skipped_required_subtest(self):
        self.check_gate([
            event("run", "TestLocalProtocolTraffic"),
            event("run", "TestLocalProtocolTraffic/naive-h2"),
            event("skip", "TestLocalProtocolTraffic/naive-h2"),
            event("pass", "TestLocalProtocolTraffic"), event("pass"),
        ], False)

    def test_allows_unrelated_optional_skip(self):
        self.check_gate([
            event("run", "TestLocalProtocolTraffic"),
            event("pass", "TestLocalProtocolTraffic"),
            event("run", "TestExternalSubscription"),
            event("skip", "TestExternalSubscription"), event("pass"),
        ], True)

    def test_rejects_incomplete_test_or_package(self):
        for events in [
            [event("run", "TestLocalProtocolTraffic"), event("pass")],
            [event("pass", "TestLocalProtocolTraffic"), event("pass")],
            [event("run", "TestLocalProtocolTraffic"), event("pass", "TestLocalProtocolTraffic")],
        ]:
            with self.subTest(events=events):
                self.check_gate(events, False)

    def test_rejects_incomplete_repeated_test(self):
        self.check_gate([
            event("run", "TestLocalProtocolTraffic"),
            event("pass", "TestLocalProtocolTraffic"),
            event("run", "TestLocalProtocolTraffic"), event("pass"),
        ], False)

    def test_accepts_completed_repeated_tests(self):
        self.check_gate([
            event("run", "TestLocalProtocolTraffic"),
            event("pass", "TestLocalProtocolTraffic"),
            event("run", "TestLocalProtocolTraffic"),
            event("pass", "TestLocalProtocolTraffic"), event("pass"),
        ], True)

    def test_rejects_wrong_package(self):
        self.check_gate([
            event("run", "TestLocalProtocolTraffic", "other/core"),
            event("pass", "TestLocalProtocolTraffic", "other/core"),
            event("pass", package="other/core"),
        ], False)

    def test_rejects_empty_or_malformed_output(self):
        for content in ("", "go test failed\n", "null\n", "{\"Action\":"):
            with self.subTest(content=content):
                self.check_output(content, False)


if __name__ == "__main__":
    unittest.main()
