# FleetIQ Deploy · FMigration-v1

**Receiving owner** · FleetIQ Deploy. Record recognition or corrections
on [SDK #29](https://github.com/stanimirivanov/deployment-primitives/issues/29)
against this file and its Git revision. This record requests acceptance.

## Native basis

The FleetIQ reviewer derived the expected committed-migration decision from
[#134](https://github.com/stanimirivanov/fleetiq-deploy/issues/134) and
[#218](https://github.com/stanimirivanov/fleetiq-deploy/issues/218) before
comparison with the SDK. At `745406c7f6a78322979d91e78f6ff3d17de74bd1`,
the [request](https://github.com/stanimirivanov/fleetiq-deploy/blob/745406c7f6a78322979d91e78f6ff3d17de74bd1/contracts/releases/request.json)
and [receipt](https://github.com/stanimirivanov/fleetiq-deploy/blob/745406c7f6a78322979d91e78f6ff3d17de74bd1/contracts/releases/receipt.json)
describe release identity and outcome.
[Ledger validation](https://github.com/stanimirivanov/fleetiq-deploy/blob/745406c7f6a78322979d91e78f6ff3d17de74bd1/operations/workload-database/base/sql/context.sql#L43-L66)
checks versions, success and checksums. Even a matching inventory cannot
attribute a commit to a particular attempt. The [approved policy](../../adr/0003-lost-replies.md)
requires that independent link. These native files and the phase policy
were unchanged through `da62bedbd8598c44beed5fc71622c31f52c82b06`.

## Sanitized input

Labels stand for separately validated native facts. They neither amend the
request and receipt formats nor prescribe database columns.

| Source | Control after one commit with a lost reply |
| --- | --- |
| Protected release and original intent | Active `request-a`, `candidate-a`, `principal-a`, revision `rev-a`, migration `intent-a`, original `attempt-a`, send `send-a` |
| Target and reviewed inputs | Cluster `cluster-a`, database incarnation `db-a`, data PVC `data-a`, WAL PVC `wal-a`, schema `schema-2`, complete reviewed inventory including `migration-a` and its SHA-384 checksum `checksum-a` |
| Independent transaction and ledger evidence | Full successful ledger matches reviewed inventory. Atomic committed attribution binds `request-a`, `intent-a`, `attempt-a`, `db-a`, `migration-a`, `checksum-a` and outcome. |
| Protected progress | Same active release and target, completed prefix through `maintenance`, pending `migration` for `intent-a` at `rv-7`. Completion has yet to be recorded. |
| Current takeover evidence | Replacement `attempt-b` freshly authorized for the same request, candidate and intended effect. Exclusive owner and verified fence. Prior Workflows, Jobs, Pods, sessions and prepared transactions accounted for. Database, launch and activation write paths closed. |

## Expected decisions

Start each variation from the control. FleetIQ Deploy controls protected
progress under the registered principal. Report recovery required on
uncertainty and keep writers fenced.

| Observation | Evidence | Next safe read and only permitted proposal |
| --- | --- | --- |
| Original commit, with or without reply | Matching | Recheck active request, phase prefix, full ledger, approval and exclusion. Return `propose-completion` for migration on `request-a` conditional on `rv-7`, attributed to `attempt-a`. |
| Different request, candidate, revision, principal, intent, original attempt, cluster, database or either PVC | Conflicting | Compare release, target and storage incarnations with protected intent. Foreign progress cannot be inherited. |
| Progress database `db-b` without version or ledger database `db-b` without intent | Conflicting | Reconcile protected request or authoritative ledger respectively. Keep the missing version or intent reason. |
| Schema alone, incomplete ledger or missing commit attribution | Inconclusive | Recover authoritative transaction, checksum, attempt and intent binding. Hold. |
| Interrupted or unavailable ledger | Inconclusive | Repeat independent ledger and transaction reads. |
| Completed authoritative negative read, complete binding, no acknowledgement or prior proof | Missing | Establish dispatch and commit history. Disappearance of a verified commit instead conflicts. |
| Verified commit but progress absent, unversioned or changed | Matching historical proof | Recover authoritative progress. A new version invalidates the old proposal. Reread and reassess. Terminal requests cannot continue or replay. |
| Verified commit but authority stale, predecessor unaccounted for or a write path open | Matching historical proof | Reestablish approval and exclusion. Hold even the proposal. Lease expiry or Pod absence alone is insufficient. |
| Lost local intent | Inconclusive until supported | Reconstruct only from independently retained, attributable and reproducible evidence with labelled provenance. Otherwise hold for the owner. |

Only proven non-dispatch with previous writers excluded permits separate
execution review. A replacement cannot inherit attribution. Restoring the
control restores its decision. Duplicates, ordering and repeat assessment
must leave inputs and results unchanged.

**Every row prohibits** Job submission, migration execution, transactions,
progress writes, phase advance, ref changes, activation and receipt
publication. Expect zero new sends and commits.

## Limits and receiving decision

Atomic attribution, protected progress and independent fencing are assumed
inputs for this control. Their installed production mechanisms remain
unqualified. Nontransactional recovery needs separate review. #218 also
requires #148 and SDK #30. #134 retains any live continuation decision.

Please confirm FMigration-v1 at its exact revision, including the inputs,
states, next reads, sole proposal, prohibited effects, decision-changing
evidence and limitations, or identify the row and evidence that change it.
