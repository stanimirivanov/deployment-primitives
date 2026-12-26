"""Replay the bounded-stream examples against Python's blocking buffer."""

import errno
import io
import json
import unittest
from pathlib import Path

FIXTURE = Path(__file__).resolve().parents[1] / "contracts/bounded-stream-v1.json"


def source_bytes(contract, case, limit):
    pattern = bytes.fromhex(contract["repeat_hex"])
    size = case["size"] if "size" in case else limit + case["limit_delta"]
    copies, rest = divmod(size, len(pattern))
    return pattern * copies + pattern[:rest]


class ScriptedSource(io.RawIOBase):
    """Split the first raw read without replacing the caller's file descriptor."""

    def __init__(self, source, case):
        self.source = source
        self.case = case
        self.events = []

    def readable(self):
        return True

    def fileno(self):
        return self.source.fileno()

    def close(self):
        self.source.close()
        super().close()

    def readinto(self, buffer):
        if len(self.events) == 1 and "then" in self.case:
            fault = self.case["then"]
            self.events.append(fault)
            raise OSError({"EINTR": errno.EINTR, "EIO": errno.EIO}[fault], "synthetic read fault")
        if not self.events and "first_read" in self.case:
            buffer = memoryview(buffer)[: self.case["first_read"]]
        count = self.source.readinto(buffer)
        self.events.append(count)
        return count


class ObservedBuffer(io.BufferedReader):
    """Count calls at the blocking stream separately from raw read-ahead."""

    def __init__(self, source, case):
        super().__init__(ScriptedSource(source, case), buffer_size=8192)
        self.requests = []
        self.returns = []

    def read(self, size=-1):
        self.requests.append(size)
        data = super().read(size)
        self.returns.append(len(data))
        return data


class BufferedReads(unittest.TestCase):
    def setUp(self):
        self.contract = json.loads(FIXTURE.read_bytes())
        self.cases = self.contract["cases"]

    def test_contract(self):
        self.assertEqual(self.contract["version"], "bounded-stream/v1")
        self.assertEqual(self.contract["limits"], [65536, 16777216, 33554432])
        self.assertEqual(bytes.fromhex(self.contract["repeat_hex"]), b"DP02-private\x00\xff\r\n")
        self.assertEqual(
            self.cases.keys(),
            {
                "empty",
                "below",
                "exact",
                "overflow",
                "oversized",
                "short",
                "interrupted",
                "io_error",
            },
        )

    def test_sizes_and_buffered_budget(self):
        for limit in self.contract["limits"]:
            for name, size in [
                ("empty", 0),
                ("below", limit - 1),
                ("exact", limit),
                ("overflow", limit + 1),
                ("oversized", limit + 8192),
            ]:
                with self.subTest(limit=limit, case=name):
                    case = self.cases[name]
                    payload = source_bytes(self.contract, case, limit)
                    self.assertEqual(len(payload), size)
                    with ObservedBuffer(io.BytesIO(payload), case) as stream:
                        data = stream.read(limit + 1)
                        self.assertEqual(stream.requests, [limit + 1])
                        self.assertEqual(stream.returns, [min(size, limit + 1)])
                        self.assertGreaterEqual(sum(stream.raw.events), len(data))
                        if size == 0:
                            self.assertEqual(stream.raw.events, [0])
                    self.assertTrue(data == payload[: limit + 1], "payload differs")
                    expected = "too_large" if size > limit else "same_bytes"
                    self.assertEqual(case["expected"], expected)

    def test_short_reads_and_interruption_preserve_bytes(self):
        for name, events in [
            ("short", [17, 14, 0]),
            ("interrupted", [17, "EINTR", 14, 0]),
        ]:
            for limit in self.contract["limits"]:
                with self.subTest(limit=limit, case=name):
                    case = self.cases[name]
                    payload = source_bytes(self.contract, case, limit)
                    with ObservedBuffer(io.BytesIO(payload), case) as stream:
                        self.assertTrue(stream.read(limit + 1) == payload, "payload differs")
                        self.assertEqual(stream.raw.events, events)
                    self.assertEqual(case["expected"], "same_bytes")

    def test_io_error_is_not_eof(self):
        case = self.cases["io_error"]
        for limit in self.contract["limits"]:
            payload = source_bytes(self.contract, case, limit)
            self.assertEqual(len(payload), 31)
            with ObservedBuffer(io.BytesIO(payload), case) as stream:
                with self.assertRaises(OSError) as caught:
                    stream.read(limit + 1)
                self.assertEqual(caught.exception.errno, errno.EIO)
                self.assertEqual(stream.raw.events, [17, "EIO"])
                self.assertEqual(stream.returns, [])
            self.assertEqual(case["expected"], "io_error")


if __name__ == "__main__":
    unittest.main()
