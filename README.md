# Deployment primitives

Use this repository to compare deployment behavior across projects with the
same synthetic inputs. Start with the [intent and ownership map](INTENT.md)
or the [decision on Python and Go](docs/adr/0001-hybrid.md).

## Compare bounded input offline

From the root of an unpacked source archive, run this command with Python 3
and its standard library. No installation, sibling checkout, network access,
cluster client or credentials are needed.

```sh
python3 -I -S harness/compare.py conformance/sample.json
```

Expect exit 0 and `bounded-input/v1: 4 cases matched`. To challenge the result,
copy [the sample](conformance/sample.json), change `4100ff` to `4101ff` and
pass the copy's path instead. Expect exit 1 and `below: result differs` on
stderr. The sample is a separately written example of observations. A match
only proves agreement with the fixture. The command never runs a reader.

### bounded-input/v1

[The fixture](contracts/bounded-input-v1.json) fixes the limit at four bytes.
Each case contains `input_hex` and a hand-authored `expected` result. Decode
each pair of lowercase hex digits as one byte. Preserve NUL, non-UTF-8 bytes
and line endings exactly.

| Case | Input (hex) | Required result |
| --- | --- | --- |
| `empty` | zero bytes | `ok` with an empty payload |
| `below` | `4100ff` | `ok` with the same three bytes |
| `exact` | `41000d0a` | `ok` with the same four bytes |
| `overflow` | `41000d0aff` | `too_large` with no payload field |

Supply a UTF-8 JSON object with exactly `version` (`"bounded-input/v1"`) and
`cases`. Map each case name once to its observed result. Use exactly
`{"status":"ok","payload_hex":"..."}` with lowercase hex (empty string for
zero bytes) or `{"status":"too_large"}`. Object order is immaterial.
Invalid documents, repeated keys, unsupported versions, missing or extra
cases and differing results fail the comparison.

For a real comparison, record the caller revision and command. Capture its
results independently of the expected values. Report unsupported cases and
local decisions separately. See [contribution and review checks](AGENTS.md)
for archive verification and handoff.

## Replay bounded streams offline

Run the standard-library control for [the stream cases](contracts/bounded-stream-v1.json)
from the same archive.

```sh
python3 -I -S conformance/test_buffered.py -v
```

Expect four passing tests. This exercises a blocking Python buffer and the
fixture. See [the recorded caller runs](conformance/baselines.md) for what
Infrastructure and Perfeng actually accept.

### bounded-stream/v1

Run each case at each listed limit in bytes. Repeat the bytes in `repeat_hex`
and truncate to `size` or to the limit plus `limit_delta`. Empty input produces
immediate EOF. A nonempty short read is progress. When specified, cap the
first raw read at `first_read` bytes and inject `then` once on the next raw
read. EINTR interrupts without consuming bytes. EIO fails the operation.

At the blocking stream interface, request and receive at most the limit plus
one detection byte. Count raw read-ahead separately. Require all bytes unchanged
for `same_bytes`, including zero bytes. Return no payload for `too_large` or
`io_error`. No reopen or network fallback. The caller owns the stream, file
checks, error messages and any stricter acceptance rules.

This separate stream fixture leaves the four-byte comparator and its JSON
format unchanged.

## Compare Pod policy decisions offline

From the same archive, compare [pod-policy/v1](contracts/pod-policy-v1.json)
with [observations from both callers](conformance/pod-observations.json).

```sh
python3 -I -S conformance/test_pod_policy.py -v
```

The two tests check the control, fixture digest, case coverage and recorded
decisions. Change the observed FleetIQ result for `other-uid` to `allow` in
a disposable copy to see that case fail. The tests run neither consumer.
See [the replay and decision](conformance/pod-policy.md) for the separate
native, preparation and workload checks and the limits of this comparison.
