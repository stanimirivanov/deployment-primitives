# Contributing and reviewing

Start with [intent](INTENT.md) and [the architecture decision](docs/adr/0001-hybrid.md).
Name the caller, current result, promised change, preserved local decisions
and forbidden effects in the owning issue. Keep one reviewable outcome per PR.

1. Agree on observable examples with the receiving owners. Add a failing
   check through the [documented command](README.md) before changing behavior.
   Use synthetic inputs. Keep expectations independent of implementations
   and observations. Preserve reviewed fixtures and version changes explicitly.
2. Keep the comparison offline and independent of sibling repositories.
   Leave consumer adapters, policy and rollout in their owning repositories.
3. Review the full diff and repeat these checks on the exact committed head.
   Derive the expected results independently. Verify each negative control
   fails for the intended reason. Each comparator test launches a fresh process.

```sh
set -eu
archive=$(mktemp -d)
git archive HEAD -o "$archive/source.tar"
mkdir "$archive/source"
tar -xf "$archive/source.tar" -C "$archive/source"
cd "$archive/source"
sha256sum contracts/bounded-input-v1.json
sha256sum contracts/bounded-stream-v1.json
sha256sum contracts/pod-policy-v1.json
python3 -I -S harness/compare.py conformance/sample.json
python3 -I -S harness/test_compare.py -v
python3 -I -S conformance/test_buffered.py -v
python3 -I -S conformance/test_pod_policy.py -v
```

Record base and head, fixture version and SHA-256 of the file as stored,
commands, results, skips and limitations in the PR. Identify the next owner
and rollback path. Hand both pilot owners the same reviewed revision and
digest. A passing sample certifies no production reader, wheel or binary.
