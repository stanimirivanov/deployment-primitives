# Pod policy on archived main revisions

**Historical evidence.** The following records the decision at the archived
revisions. [ADR 0002](../docs/adr/0002-go-module.md) governs current packaging.
Use the [Go controls](../README.md) for all new checks.

The comparison informed [#6](https://github.com/stanimirivanov/deployment-primitives/issues/6)
and [#7](https://github.com/stanimirivanov/deployment-primitives/issues/7).
Only Perfeng demonstrated a caller for an offline Restricted v1.35 verdict.
FleetIQ checks namespace enforcement labels and exact workload fields. Six
of seven native allows still failed its workload policy. Adding an evaluator
would remove neither that policy nor a schema check.
[Infrastructure's controller checks](https://github.com/stanimirivanov/k8s-infrastructure/blob/2968633115e6c3f3a1005be8c7ba7a757f9a9064/src/k8s_infrastructure_provider/delegated_argo/_security.py)
compare actual state with reviewed authority, a different requirement
(source inspection only). The shared maintainer should reopen the pilot
only after a second owner identifies a concrete caller and benefit.

## Results

[pod-policy/v1](../contracts/pod-policy-v1.json) SHA-256
`9cf6d283c658cacebb85dd6eb031d2e585f04ca8557a99ee13e40492ee9c12f3`.
The [recorded run](pod-observations.json) matched all 13 independently
specified rows. Each JSON Patch starts from a fresh copy of the complete
synthetic PodTemplateSpec. Feed `raw` strings as UTF-8 bytes directly to
the parsers. Never parse and reserialize those inputs first.

| Case | Restricted v1.35 | Perfeng after native allow | FleetIQ |
| --- | --- | --- | --- |
| control, UID 10001 | allow | allow | allow |
| other-uid, 10002 | allow | allow | pod context differs |
| container-uid, 10002 | allow | allow | container context differs |
| root-override | deny UID 0 | not run | container context differs |
| missing-uid | allow | needs explicit positive UID | pod context differs |
| writable-root | allow | needs read-only root | container context differs |
| sidecar with inherited defaults | allow | allow | unreviewed sidecar |
| escalation | deny escalation | not run | container context differs |
| missing-seccomp | deny missing profile | not run | pod context differs |
| localhost-seccomp | allow | needs RuntimeDefault | pod context differs |
| wrong-type, quoted UID | invalid integer | not run | invalid schema |
| truncated | invalid JSON | not run | invalid document |
| duplicate | repeated spec | not run | invalid document |

`native: invalid` means the pinned checker rejected input before evaluation.
FleetIQ's two invalid categories also precede policy. A tool failure alone
cannot establish either invalidity or denial.

## Archived method and limitations

The [original revision](https://github.com/stanimirivanov/deployment-primitives/blob/14a8a22cbac3221613334df696631ed42e910f35/conformance/pod-policy.md)
preserves the full method, caller revisions, tool versions and limitations
as evidence only. Perfeng's earlier parser collapsed a duplicate field before the
native check. FleetIQ used existing dependencies and separately staged
tools. The recordings establish neither live admission nor publication.
