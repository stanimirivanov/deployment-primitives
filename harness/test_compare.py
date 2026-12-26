"""Exercise the documented command in a fresh process for each control."""

import json
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
SAMPLE = ROOT / "conformance/sample.json"


def compare(path, root=ROOT):
    return subprocess.run(
        [sys.executable, "-I", "-S", root / "harness/compare.py", path],
        capture_output=True, text=True,
    )


class Comparison(unittest.TestCase):
    def setUp(self):
        self.sample = json.loads(SAMPLE.read_text(encoding="utf-8"))

    def assert_refused(self, reason, raw=None):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "observed.json"
            path.write_text(raw or json.dumps(self.sample), encoding="utf-8")
            result = compare(path)
        self.assertEqual(result.returncode, 1)
        self.assertEqual(result.stdout, "")
        self.assertIn(f"comparison failed: {reason}", result.stderr)

    def test_sample(self):
        result = compare(SAMPLE)
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("4 cases matched", result.stdout)

    def test_repeated_case(self):
        raw = json.dumps(self.sample).replace('"cases": {', '"cases": {"exact": {}, ')
        self.assert_refused("duplicate key", raw)

    def test_unknown_version(self):
        self.sample["version"] = "bounded-input/v2"
        self.assert_refused("unsupported version")

    def test_missing_case(self):
        del self.sample["cases"]["empty"]
        self.assert_refused("expected exactly the v1 cases")

    def test_extra_case(self):
        self.sample["cases"]["another"] = {"status": "too_large"}
        self.assert_refused("expected exactly the v1 cases")

    def test_unexpected_field(self):
        self.sample["limit"] = 5
        self.assert_refused("unexpected fields")

    def test_changed_byte(self):
        self.sample["cases"]["below"]["payload_hex"] = "4101ff"
        self.assert_refused("below: result differs")

    def test_normalized_line_ending(self):
        self.sample["cases"]["exact"]["payload_hex"] = "41000a"
        self.assert_refused("exact: result differs")

    def test_overflow_success(self):
        self.sample["cases"]["overflow"] = {"status": "ok", "payload_hex": "41000d0aff"}
        self.assert_refused("overflow: result differs")

    def test_refusal_with_payload(self):
        self.sample["cases"]["overflow"]["payload_hex"] = ""
        self.assert_refused("overflow: result differs")

    def test_wrong_verdict(self):
        self.sample["cases"]["empty"] = {"status": "too_large"}
        self.assert_refused("empty: result differs")


class Fixture(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        (self.root / "harness").mkdir()
        shutil.copy(ROOT / "harness/compare.py", self.root / "harness")
        self.path = Path("contracts/bounded-input-v1.json")
        (self.root / self.path.parent).mkdir()
        self.contract = json.loads((ROOT / self.path).read_text(encoding="utf-8"))

    def assert_invalid(self):
        (self.root / self.path).write_text(json.dumps(self.contract), encoding="utf-8")
        result = compare(SAMPLE, self.root)
        self.assertEqual(result.returncode, 1)
        self.assertIn("comparison failed: invalid fixture", result.stderr)

    def test_wrong_limit(self):
        self.contract["limit"] = 5
        self.assert_invalid()

    def test_short_overflow_input(self):
        self.contract["cases"]["overflow"]["input_hex"] = "41000d0a"
        self.assert_invalid()

    def test_inconsistent_expectation(self):
        self.contract["cases"]["exact"]["input_hex"] = "41000a0d"
        self.assert_invalid()


if __name__ == "__main__":
    unittest.main()
