# Perfeng Deploy · PRoot-v1

**Receiving owner** · Perfeng Deploy. Record recognition or corrections
on [SDK #29](https://github.com/stanimirivanov/deployment-primitives/issues/29)
against this file and its Git revision. This record requests acceptance.

## Native basis

The Perfeng reviewer derived the expected root decision from
[#82](https://github.com/stanimirivanov/perfeng-deploy/issues/82) and
[#317](https://github.com/stanimirivanov/perfeng-deploy/issues/317) before
comparison with the SDK. At `376ab40adce019cdd1ae75f15e03d07c0cc71a96`,
[ownership and guard checks](https://github.com/stanimirivanov/perfeng-deploy/blob/376ab40adce019cdd1ae75f15e03d07c0cc71a96/src/handoff/_root_create.py#L217-L259)
compare the preview with the installed admission policy, inspect the
Application, check its creator reference and read its assigned UID.
The [create path](https://github.com/stanimirivanov/perfeng-deploy/blob/376ab40adce019cdd1ae75f15e03d07c0cc71a96/src/handoff/_root_create.py#L282-L299)
can send on absence. Never use it as a recovery probe. These historical
observations explain the case. The [approved policy](../../adr/0003-lost-replies.md)
adds protected attempt attribution.

## Sanitized input

Labels stand for independently validated native facts. They preserve the
separate sources and do not define a wire format.

| Source | Control after one CREATE with a lost reply |
| --- | --- |
| Protected session before mutation | Request `request-a`, logical attempt `attempt-a`, send `send-a`, release `release-a`, approved preview diff `preview-a` |
| Enrollment and authorized writer | Cluster UID `cluster-a`, AppProject UID `project-a`, guard `guard-a`, creator ServiceAccount UID `creator-a`, Application `checkout`, desired `spec-a` |
| Protected witness after admission | Admission bound the authorized request to `attempt-a`. Independent evidence links that attempt and creator to assigned UID `root-a`. The preview contains no assigned UID. |
| Registered observer | Same target, guard, Application name and spec, UID `root-a`, attempt `attempt-a`, owner UID `creator-a`, exact labels and annotations, no finalizers or sync operation |
| Current checks | Approval valid, guard continuous, inventory complete, zero children and checkout namespaces, sync held |

## Expected decisions

Start each variation from the control. Keep the original session. Perfeng
Deploy owns readback. Operations controls any live decision and reconciles
enrollment or guard drift with Infrastructure.

| Observation | Evidence | Next safe read and only permitted proposal |
| --- | --- | --- |
| Original, with or without reply | Matching | Recheck current approval, guard, inventory and sync state. Report `recover-original-result` with `rootUid=root-a`, `submission=none`, sync held. |
| Different cluster, project, guard identity, preview, creator, owner, attempt or root UID | Conflicting | Compare retained IDs, admission and enrollment with the registered observer. Reconcile, even if `root-b` also lacks owner UID. Retain the gap. |
| Name and spec alone, missing owner, attempt or independent UID binding | Inconclusive | Recover protected session, creator and UID witness. Hold. Never derive the expected UID from the object under test. |
| Observer unavailable or interrupted | Inconclusive | Repeat the authorized Application read in the original session. |
| Completed negative read, complete binding, no acknowledgement or prior effect proof | Missing | Establish prior existence and mutation history. Absence after a verified effect instead conflicts. |
| Original effect established, approval expired, guard continuity uncertain or inventory unsafe | Matching historical proof | Recheck authorization, guard history, metadata, children, namespaces and sync state. Withhold continuation. |
| Lost local record | Inconclusive until supported | Recover independently retained intent, admission and UID proof. Label reconstruction and require reproducibility. Otherwise reconcile with the owner. |

A proven unsent request with all previous writers excluded allows separate
execution review only. A replacement gets a distinct identity. Restoring
the control restores its decision. Reordering, duplicating or repeating
reads must leave inputs and results unchanged.

**Every row prohibits** CREATE, adoption, replacement, sync, reservations,
grants, child and namespace writes and progress changes. Expect zero sends.

## Limits and receiving decision

The native checks alone do not prove a protected bind between this attempt
and the assigned UID. No installed observer, admission implementation,
live session or sync authorization is qualified here. #317 also requires
#315 and SDK #30. #82 and #83 retain writer and sync decisions.

Please confirm PRoot-v1 at its exact revision, including the inputs, states,
next reads, sole proposal, prohibited effects, decision-changing evidence
and limitations, or identify the row and native evidence that change it.
