# Pod policy on archived main revisions

**Keep the cases and hold [#6](https://github.com/stanimirivanov/deployment-primitives/issues/6)
and [#7](https://github.com/stanimirivanov/deployment-primitives/issues/7).**
Only Perfeng demonstrated a caller for an offline Restricted v1.35 verdict.
FleetIQ checks namespace enforcement labels and exact workload fields. Six
of seven native allows still failed its workload policy. Adding an evaluator
would remove neither that policy nor a schema check. Keep its JavaScript
gate. [Infrastructure's controller checks](https://github.com/stanimirivanov/k8s-infrastructure/blob/2968633115e6c3f3a1005be8c7ba7a757f9a9064/src/k8s_infrastructure_provider/delegated_argo/_security.py)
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

## Replay on Linux x86-64

Use separate temporary `git archive` extractions of the revisions below.
The following commands cover setup and controls. The matrix used temporary
probes in those archives with the steps below, independent of `expected`.

### Perfeng first

[Preparation renderer](https://github.com/stanimirivanov/perfeng-deploy/blob/c838f3c0d10ae7425778312bbf8e06c4375a8e26/src/handoff/rendering/_preparation.py)
and [checker](https://github.com/stanimirivanov/perfeng-deploy/blob/c838f3c0d10ae7425778312bbf8e06c4375a8e26/tools/preparation-policy/main.go)
at `c838f3c0d10ae7425778312bbf8e06c4375a8e26`. CPython 3.14.7,
Go 1.27.3, k8s.io/pod-security-admission v0.35.0, populated caches.

```sh
uv sync --offline --locked --extra publisher
export CGO_ENABLED=0 GOTOOLCHAIN=local GOWORK=off GOPROXY=off
mkdir bin
go -C tools/preparation-policy build -mod=readonly -trimpath -buildvcs=false -o "$PWD/bin/check-preparation-pod" .
sha256sum bin/check-preparation-pod
```

The existing checker was 13,679,303 bytes, SHA-256
`eb78cfc2fabc1caaca47fceb24512a618002166fa7f0d53d0e8ea936e2b5ee95`.

1. Pipe each template to `bin/check-preparation-pod` with a 10 s timeout.
   Exit 0 carries one violation string. Empty means both checks passed.
   A `Kubernetes Restricted v1.35:` prefix means native denial. A preparation
   message means native allow followed by local refusal. The last three
   inputs exited 1 with empty stdout and distinct type, EOF and duplicate
   field errors. The duplicate error named `spec` before container checks.
2. With `.venv/bin/python -I`, call `handoff.rendering._preparation.preparation`
   on the archived release manifests. Use synthetic script, SQL and image
   blobs, a matching synthetic Control Plane Deployment and component.
   Delegate checker calls to `handoff.rendering._git.Tools` with the bin
   directory on PATH (90 s). The original seven Jobs passed before and after.
3. Replace only the bucket Job template in memory, adding `restartPolicy: Never`
   for the Job. Compare the sent template and returned violation with the
   standalone run. All ten decoded policy cases agreed. Four completed all
   seven Jobs. Six stopped at the bucket with the checker message.
   The quoted UID gave a generic tool refusal. Insert each raw value into
   the serialized Job verbatim. Truncation stopped before the checker.
   PyYAML collapsed the duplicate to one empty spec, then the checker failed.
   The Python path cannot attest duplicate rejection. No publication,
   source history verification or installed journey was exercised.

### FleetIQ second

[Renderer](https://github.com/stanimirivanov/fleetiq-deploy/blob/db51113bb5a95a93d068fcf0dc1072b171a0b3ac/tools/manifests/render.mjs)
and [workload policy](https://github.com/stanimirivanov/fleetiq-deploy/blob/db51113bb5a95a93d068fcf0dc1072b171a0b3ac/tools/manifests/workload-policy.mjs)
at `db51113bb5a95a93d068fcf0dc1072b171a0b3ac`. Node 24.18.0.
The offline pnpm store lacked a tarball. Used the checkout's existing
dependencies copied into the archive with matching lockfile and yaml 2.9.1.
Staged public prerequisites separately with `node tools/manifests/install.mjs`.
`manifestTools()` verified all 20 local schemas and Helm 4.3.1, Kustomize
5.8.3, Kubeconform 0.8.0 and Conftest 0.71.1. Kubernetes 1.35.0 strict
Deployment schema SHA-256
`46dc7cc4bec2c9a62400491e2b8057635afbfa6838999c518f7bea5c621a989b`.

1. Run `node tools/manifests/check.mjs` offline. All nine positive states
   passed. In `node --input-type=module`, call `renderFixture(tools, {lint:true})`.
   Confirm the local fleetiq-edge Deployment template equals the control.
2. Apply each patch independently to that rendered template. Check equality
   with the standalone checker input. Call `validateSchemas(tools, resources)`
   on the full render. All 18 resources passed for each policy case with
   zero skips. For the quoted UID, repeat strict local Kubeconform on the
   Deployment alone and require one type error at runAsUser. Both raw values
   failed `documents` alone and embedded in the Deployment.
3. After schema success call `manifestPolicy(resources)` and separately
   `workloadPolicy(deployment, {maintenance:false, nonlocal:false})`.
   Both accepted the control and refused the same nine changes. Check which
   exact security context differed or the sidecar assertion. The original
   render passed again. Schema success makes no claim about API admission.

Both owners retain all existing callers, pins, provenance and receipts.
Revert the comparison to withdraw it. No consumer rollback is needed.
