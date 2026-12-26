# Bounded reads on archived main revisions

**Stop at fixtures.** Both owners already get complete blocking reads from
Python. Each could replace one `read(limit + 1)` and the length comparison.
Infrastructure still needs its custody, identity, digest and error checks.
Perfeng still needs its empty check, enrollment, authentication and remedies.
Neither could remove an open, a dependency or a retry loop. We found no shared
defect on the supported paths to offset a new wheel and two installation gates.
Keep [#3](https://github.com/stanimirivanov/deployment-primitives/issues/3)
on hold until both owners demonstrate a further need.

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

## Replay method

Use Linux, CPython 3.12.14 and separate temporary `git archive` extractions of
the revisions below. Use cached dependencies offline. The portable
[control](test_buffered.py) needs only Python. These owner runs used temporary
instrumentation outside the source trees. The native tests below alone do
not inject the stream cases.

1. Generate each file with `source_bytes(contract, case, limit)` or decode the
   original `input_hex`. Compare successful reads byte for byte with that file.
   Use only synthetic files and keep their contents out of logs.
2. At the selected binary open, return `ObservedBuffer(opened.detach(), case)`
   over the same fresh descriptor. Record `requests`, `returns` and
   `raw.events` before close. Count opens independently with a Python audit
   hook filtered to the source path. Reject socket and external process events
   during the measured call. Leave the owner's recording transports in place.
3. For each failure verify the caller's refusal and effect counts. Compare
   the raw events to distinguish a fault after a prefix from EOF.

We also repeated the five size cases and four original inputs with unmodified
buffers. All 45 observations (two selections at each Infrastructure limit
and one installed Perfeng read per case) matched, with one source open each.

### Infrastructure first

[ReleaseStore](https://github.com/stanimirivanov/k8s-infrastructure/blob/2968633115e6c3f3a1005be8c7ba7a757f9a9064/src/k8s_infrastructure_provider/records/_releases.py)
at `2968633115e6c3f3a1005be8c7ba7a757f9a9064`. Run with the provider's pinned tools.

```sh
export UV_OFFLINE=1
make doctor
make bootstrap
uv run --locked --offline --no-sync python -B -m pytest -q --disable-socket tests/test_disposable_staging.py
```

Ten passed. The recorded cold stage transferred 27 fixtures totaling 2768
bytes, warm stage zero. Missing, corrupt and redirected staged inputs stopped
without fallback. Interrupted publication left no partial selection and
retry restored all 27 entries.

For the matrix, stage mode-0600 bytes at `root/release-inputs/sha256/<digest>`
under owned mode-0700 directories. Instrument `os.fdopen`, then call
`ReleaseStore.selected(root).read(digest, limit)` twice per case. These
are local file reads, separate from the recorded cold staging transfers.
Use the digest of different bytes to get a SHA-256 mismatch. Separately
replace the name with an identical new inode just before open and again in a
fresh trial after reading. Both failed custody validation, with zero and one
read respectively. Each opened once. Inspect the cache before retrying.

### Perfeng second

[Stage evidence](https://github.com/stanimirivanov/perfeng-deploy/blob/b628c2c49482edf36b92b719875ff6736b183391/src/handoff/_stage_evidence.py)
at `b628c2c49482edf36b92b719875ff6736b183391`. With uv 0.13.7, a fresh
temporary directory T and the pinned test Cosign 3.0.2 executable available
as `PERFENG_TEST_COSIGN`, run from the archive.

```sh
export UV_OFFLINE=1 UV_PYTHON=3.12
uv build --sdist --no-sources --out-dir "$T/source"
uv build --wheel --no-sources --out-dir "$T/dist" "$T"/source/*.tar.gz
uv export --locked --no-default-groups --no-emit-project --format requirements.txt --no-header --quiet > "$T/requirements.txt"
uv venv "$T/installed"
uv pip install --python "$T/installed/bin/python" --require-hashes -r "$T/requirements.txt"
uv pip install --python "$T/installed/bin/python" --no-deps "$T"/dist/*.whl
uv sync --locked --no-install-project --extra publisher
uv pip install --python .venv/bin/python --no-deps "$T"/dist/*.whl
P=$PWD
cd "$T"
"$P/.venv/bin/python" -I -B -m pytest -q --disable-socket -m 'not integration' \
  "$P/tests/inputs/test_evidence.py" \
  "$P/tests/activation/test_root_sync.py::test_stale_root_owner_evidence_stops_dispatch"
```

Fifteen passed, one Smallstep integration test deselected. The runtime-only
installation exercised `handoff._stage_evidence.read_private`. The test
environment used the same installed wheel with locked test dependencies.
Instrument `Path.open` for one token only. Use the owner's `enrolled` fixture
and replace the SERVER token for `handoff.cli.main` with `verify-stage` at
`preparation`. Each verdict made 12 recorded metadata GETs including rechecks.
Valid original, space-padded 65,536-byte, split and interrupted signed tokens
all verified. Invalid, empty, oversized and unavailable evidence blocked.
Request valid signed evidence before retrying.

Separately use `reviewed_sync` with `release_with_due_root_input` and replace
the due token before `sync-root`. All 12 binary cases blocked with zero
recorded PATCH attempts. A valid padded token allowed one simulated PATCH.
The fixtures simulate Cosign execution and target access. This exercises the
installed CLI functions, without qualifying a live target or the full book.
Deploy must revisit [#301](https://github.com/stanimirivanov/perfeng-deploy/issues/301),
[#302](https://github.com/stanimirivanov/perfeng-deploy/issues/302) and the
[#162 installed review](https://github.com/stanimirivanov/perfeng-deploy/issues/162)
before changing the path.

### Third comparison only

[FleetIQ recovery](https://github.com/stanimirivanov/fleetiq-deploy/blob/db51113bb5a95a93d068fcf0dc1072b171a0b3ac/tools/minimal_demo_recovery_io.py)
at `db51113bb5a95a93d068fcf0dc1072b171a0b3ac`. At 64 KiB,
`read_private_bytes(path, directory=fd)` opened each source once. Both
oversized files failed the size check before reading. Empty was accepted,
EIO propagated and all other stream cases returned identical bytes.
The temporary parent failed the path-based custody check, so this comparison
used the directory descriptor interface only. No recovery or adoption claim.
