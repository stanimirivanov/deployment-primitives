"""Compare the archived observations without implementing either Pod policy."""

import hashlib
import json
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
FIXTURE = HERE.parent / "contracts/pod-policy-v1.json"
RUN = HERE / "pod-observations.json"


def unique(pairs):
    result = dict(pairs)
    if len(result) != len(pairs):
        raise ValueError("duplicate key")
    return result


class PodPolicy(unittest.TestCase):
    def test_control(self):
        fixture = json.loads(FIXTURE.read_bytes(), object_pairs_hook=unique)
        self.assertEqual(fixture["version"], "pod-policy/v1")
        self.assertEqual(fixture["profile"], "Restricted v1.35")
        pod = fixture["template"]["spec"]
        self.assertEqual(pod["securityContext"]["runAsUser"], 10001)
        self.assertEqual(len(pod["containers"]), 1)
        self.assertEqual(fixture["cases"]["control"]["patch"], [])

    def test_decisions(self):
        fixture = json.loads(FIXTURE.read_bytes(), object_pairs_hook=unique)
        cases = fixture["cases"]
        self.assertEqual(
            cases.keys(),
            {
                "control",
                "other-uid",
                "container-uid",
                "root-override",
                "missing-uid",
                "writable-root",
                "sidecar",
                "escalation",
                "missing-seccomp",
                "localhost-seccomp",
                "wrong-type",
                "truncated",
                "duplicate",
            },
        )
        run = json.loads(RUN.read_bytes(), object_pairs_hook=unique)
        self.assertEqual(
            run["fixture_sha256"], hashlib.sha256(FIXTURE.read_bytes()).hexdigest()
        )
        self.assertEqual(run["cases"].keys(), cases.keys())
        for name, case in cases.items():
            with self.subTest(case=name):
                self.assertEqual(run["cases"][name], case["expected"])


if __name__ == "__main__":
    unittest.main()
