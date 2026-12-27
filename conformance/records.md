# Record controls v1

Run `go test -count=1 ./strictjson ./conformance`. The tests use synthetic
[stored files](testdata/records-v1) and independent expected fields and
whole-file SHA-256 values in [records_test.go](records_test.go). Change a
fixture only with an explicit version decision. No writer runs here.

Each replay reads the original bytes through `bounded.Read`, checks decoded
values and compares the surviving bytes and digest to the original. Adding
one space preserves the values and must change the digest. A map loses
ordering, whitespace and string escapes. Never serialize it to recover the
original file.

| Caller | Bytes and refusal controls |
| --- | --- |
| [Infrastructure journal](https://github.com/stanimirivanov/k8s-infrastructure/blob/2968633115e6c3f3a1005be8c7ba7a757f9a9064/src/k8s_infrastructure_provider/records/_codec.py) and [registered policy](https://github.com/stanimirivanov/k8s-infrastructure/blob/2968633115e6c3f3a1005be8c7ba7a757f9a9064/src/k8s_infrastructure_provider/registered/_policy.py) | Sorted compact ASCII escapes versus UTF-8, both with LF. Preserve HTML characters and `1.0`. The disposable owner checks include nested escaped duplicates, renamed phase and a port changed from text to number. Apply the 2 MiB encrypted envelope cap before decode. Custody and prior read bounds stay with Infrastructure. |
| [Perfeng profiles](https://github.com/stanimirivanov/perfeng-deploy/blob/376ab40adce019cdd1ae75f15e03d07c0cc71a96/src/handoff/canonical_json.py) | Sorted indented UTF-8 V1 ends with LF. Compact ASCII has none. Test both separately with one extra LF for [retain](https://github.com/stanimirivanov/perfeng-deploy/blob/376ab40adce019cdd1ae75f15e03d07c0cc71a96/src/handoff/installer/_handoff.py) and [migration](https://github.com/stanimirivanov/perfeng-deploy/blob/376ab40adce019cdd1ae75f15e03d07c0cc71a96/src/handoff/_migration.py). The [selection examples](https://github.com/stanimirivanov/perfeng-deploy/blob/376ab40adce019cdd1ae75f15e03d07c0cc71a96/tests/test_selection_contract.py) require a separate finite-number check for overflowing decimals, even on a text field. |
| [FleetIQ private recovery](https://github.com/stanimirivanov/fleetiq-deploy/blob/db51113bb5a95a93d068fcf0dc1072b171a0b3ac/tools/minimal_demo_recovery_io.py) and [published request](https://github.com/stanimirivanov/fleetiq-deploy/blob/db51113bb5a95a93d068fcf0dc1072b171a0b3ac/tools/releases/contracts.mjs) | Compact insertion order plus LF for the private capture. Preserve every published byte including indentation. Exercise duplicate and non-text Pod identity, missing nullable field and case alias. FleetIQ retains private custody, publication locks, local references and schema validation. |

Perfeng checks every decimal or exponent token for finite binary64 range
before root shape and field checks. Integer tokens retain their exact
spelling regardless of magnitude. An overflowing decimal in an array or at
the root gets the number refusal. A 400-digit integer in `kubeVersion` gets
the field refusal. The [target fragment](https://github.com/stanimirivanov/perfeng-deploy/blob/376ab40adce019cdd1ae75f15e03d07c0cc71a96/src/handoff/rendering/_graph.py#L147-L149)
permits absent or empty `apiVersions` and requires
[nonempty text for every element](https://github.com/stanimirivanov/perfeng-deploy/blob/376ab40adce019cdd1ae75f15e03d07c0cc71a96/src/handoff/_validation.py#L54-L59).

The controls compare exact examples and one selection fragment. Each CLI
still owns field sets, optional fields, numeric policy, verification and
authorization. Before adoption, each owner must review any newly refused
historical input, including ambiguous published names, invalid Unicode or
non-standard numeric literals. Keep existing signed bytes under their
original custody. Installed consumer checks and release decisions remain open.
