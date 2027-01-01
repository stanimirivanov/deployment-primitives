# H6 · Locked namespace rendering

stanimirivanov/deployment-primitives · SDK maintainer · Development · offline reporting

Tested `4ab46219a7aa06f4dee0b5988d9ed779818f514e` against [this inventory](record.json). [Replay and profile limits](README.md).

Reject invalid documents and return the exact namespace bytes, identity and digest through both engines.

| Scenario | Exit | package | TestLockedNative | TestLockedNative/helm | TestLockedNative/kustomize | Verdict |
|---|---|---|---|---|---|---|
| complete | 0 | pass | pass | pass | pass | **pass** |
| fault | 1 | fail | fail | fail | fail | **fail** |
| unavailable | 0 | pass | skip | absent | absent | **blocked** |
| restored | 0 | pass | pass | pass | pass | **pass** |

A substituted namespace schema caused digest mismatch in both engines. Without MANIFEST_NATIVE_ROOT the parent skipped and neither child ran.

**Retry.** Restore the pinned namespace schema and tools, then repeat both children.

**Still open.** The separate H1 replay still counted two public reasons in four cases. SDK #57 and installed qualification #25 remain open.
