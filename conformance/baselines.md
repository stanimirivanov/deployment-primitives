# Bounded reads on archived main revisions

**Historical evidence.** The following records the decision at the archived
revisions. [ADR 0002](../docs/adr/0002-go-module.md) governs current packaging.
Use the [Go controls](../README.md) for all new checks.

Both archived callers obtained complete blocking reads. Neither could
remove an open, a dependency or a retry loop with a shared buffer alone.
That finding informed the original [candidate decision](https://github.com/stanimirivanov/deployment-primitives/issues/3).

## Observations

The [stream fixture](../contracts/bounded-stream-v1.json) has SHA-256
`58978def756918b5b28de21798bda41f18924f938c1b65d2d6d2b55716fe500b`.
Run all eight cases at each caller's own limit L. Infrastructure returned
identical results on first selection and reselection at both 16 and 32 MiB.
Perfeng ran at 64 KiB. Binary test inputs deliberately lack a valid signature.

| Case | Raw events or size | Bytes returned by buffered read | Infrastructure release | Perfeng evidence reader → stage |
| --- | --- | --- | --- | --- |
| empty | EOF immediately | 0 | exact empty bytes | empty refusal → blocked |
| below | L − 1 | L − 1 | identical | identical → invalid JWT |
| exact | L | L | identical | identical → invalid JWT |
| overflow | L + 1 | L + 1 | unsafe input | oversized refusal → blocked |
| oversized | L + 8192 | L + 1 | unsafe input | oversized refusal → blocked |
| short | 17, 14, EOF | 31 | identical | identical → invalid JWT |
| interrupted | 17, EINTR, 14, EOF | 31 | identical | identical → invalid JWT |
| io_error | 17, EIO | no return | unsafe input | OSError → evidence unavailable |

One source open and one buffered request per invocation, for 16,777,217, 33,554,433
or 65,537 bytes respectively. No refused operation returned a payload. No
synthetic marker in diagnostics, socket attempt or network fallback. The
instrumented 8192-byte buffer consumed L + 8192 raw bytes for `oversized`.
The L + 1 bound applies to the stream call. It cannot bound physical I/O.

The [original fixture](../contracts/bounded-input-v1.json) has SHA-256
`ed9fd8cd6d5bd20baa9063b93854b2aa62fabd9fce594545be962106bd05e0ec`.
Infrastructure also passed all four cases twice with L = 4. We classified
the five-byte refusal by the measured read length and matching staged digest.
The application alone reports a general unsafe input. At native limits, both
read three, four and five bytes unchanged. The five bytes fit. Empty results
were as above. Perfeng's fixed limit cannot run the four-byte overflow case
literally. All three nonempty samples failed JWT verification.

**Boundary probe.** Forcing the buffered method itself to return just 17 of
31 available bytes caused a digest mismatch in Infrastructure and a 17-byte
result from Perfeng's byte reader. Neither loops over arbitrary partial
streams. Both open ordinary files with blocking buffering. The raw short-read
case above exercises that buffering. A replacement that allows partial
returns would need separate qualification.

## Archived method and limitations

The [original revision](https://github.com/stanimirivanov/deployment-primitives/blob/14a8a22cbac3221613334df696631ed42e910f35/conformance/baselines.md)
preserves the full method, caller revisions, tool versions and limitations
as evidence only. The 45 unmodified buffered observations matched.
Infrastructure refused changed file identity. Perfeng blocked invalid,
empty and unavailable evidence before simulated writes. The FleetIQ
comparison used an existing directory descriptor. None qualifies an
installed Go consumer.
