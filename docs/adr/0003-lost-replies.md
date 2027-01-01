# 0003 · Recognize original effects after lost replies

**Accepted for [#29](https://github.com/stanimirivanov/deployment-primitives/issues/29) · v1.**
The programme owner approved Q1–Q26. Each receiving owner separately
confirms the native case under Q23. See the [delivery plan](../recovery/v1/plan.md).

An Application may exist after a lost CREATE reply. A migration may commit
before the release records completion. A blind retry can duplicate work.
A familiar name or schema can also belong to a different attempt. First
establish what happened, then determine whether any proposal is safe.

## Evidence and scope

- **Q1** Use the [existing classifier](../../recovery/classify.go).
  `Matching` requires complete, independently verified original effect
  evidence. `Conflicting` requires an established contradiction. `Missing`
  requires a complete original binding and a completed authoritative read
  with neither acknowledgement nor proof. Partial attribution, interruption
  and acknowledgement alone are `Inconclusive`. No state grants authority.
- **Q2** Known conflicts take priority over gaps. Keep every additional
  reason, including gaps in otherwise contradictory observations.
- **Q3** Distinguish an unavailable read, confirmed current absence and
  positive proof that mutation never began. Only the last can support a
  separate execution assessment.
- **Q4** Separate immutable request, original logical attempt, individual
  send, resulting effect and replacement attempt. Require individual send
  attribution where the product relies on it.
- **Q5** Perfeng binds approved release descriptor and preview diff, cluster
  and AppProject UIDs, root name and spec, creator ServiceAccount and owner
  UID, original attempt, continuous guard and independently witnessed root
  UID. Check expected metadata, zero children and checkout namespaces and
  no synchronization. Name and spec alone cannot identify the original.
- **Q6** FleetIQ binds request, candidate, principal, migration intent and
  attempt, cluster, database, data and WAL PVC incarnations, full reviewed
  migration inventory and attributable commit. Require consistent active
  protected progress pending that migration before proposing completion.
  A matching schema cannot identify the transaction.
- **Q7** Preserve established historical facts separately from current
  continuation authority. Lapsed approval or uncertain exclusion blocks a
  proposal without erasing a verified effect.
- **Q8** Before even proposing FleetIQ completion require fresh replacement
  approval, exclusive ownership and verified fencing. Account for prior
  Workflows, Jobs, Pods, sessions and prepared transactions. Verify that
  database, launch and activation write paths are closed. Expired leases,
  terminated processes or absent Pods alone cannot establish exclusion.
- **Q9** Assess read-only. The SDK performs no I/O, dispatch, authorization
  or persistence. Perfeng can report the original UID with submission
  `none` and sync held. Prohibit creation, adoption, replacement, sync,
  grants, reservations and child writes. FleetIQ may propose conditional
  completion at the observed version only. Prohibit Job submission,
  transactions, phase or progress changes, activation and publication.
- **Q10** Keep separate sanitized Go callers with independently derived
  expectations and native product formats. Require zero prohibited sends.

## Trust and time

- **Q11** Before mutation the product must durably protect immutable
  request, logical attempt, writer, target, reviewed inputs, expected
  effect and preconditions. Stop on uncertain persistence. An observed
  effect alone cannot recreate intent.
- **Q12** Use protected product intent, independently controlled approval,
  the registered observer of the enrolled Kubernetes target, authoritative
  transaction and ledger evidence, independent writer exclusion controls
  and protected versioned progress. Require independently verifiable
  observation paths. A writer acknowledgement cannot replace them.
- **Q13** Protect the intent, bind the authorized CREATE to its logical
  attempt and enforce that binding at admission. Independently observe the
  assigned UID, attempt and creator ownership and retain the evidence
  against intent. The preview cannot predict the UID. Hold on any gap.
- **Q14** Where transactional, commit attribution atomically with the effect.
  Bind request, intent, attempt, database incarnation, migration ID, checksum
  and outcome. FleetIQ owns the schema. Nontransactional work needs separately
  reviewed recovery semantics before any automated continuation.
- **Q15** A replacement needs its own attempt identity and fresh approval.
  Keep request, candidate and intended effect unchanged. Preserve original
  attribution and history even when a replacement reconciles the result.
- **Q16** Retain historical intent and proof. Recheck approval, target
  incarnation, exclusive authority, fencing and progress at the freshness
  required by the operation. Drift invalidates the affected proposal.
- **Q17** Allow explicitly labelled, independently reproducible reconstruction
  from retained authoritative records with provenance and verifiable
  identity, intent and attribution. Never invent a reply, UID, send or
  transaction owner. Otherwise hold for owner reconciliation.
- **Q18** Require positive no-dispatch proof and exclusion of prior writers
  for separate execution review. Investigate current absence. Disappearance
  after a verified effect is a conflict. Never retry automatically.
- **Q19** Unrecorded completion with verified effect and qualifying pending
  progress may support a proposal bound to that exact version. Recover
  missing protected progress first. Reread and reassess on version change.
  Foreign requests conflict. Terminal requests cannot continue or replay.

## Results and delivery

- **Q20** A machine-readable assessment identifies original request, original
  attempt, effect identity, evidence state, all stable reason identifiers,
  authority state, next safe read, permitted proposal, prohibited actions
  and evidence references. Products explain operational consequences.
  This defines concepts only. No exported type is selected.
- **Q21** In order, reconcile conflicts, recover missing intent or attribution,
  repeat interrupted reads, investigate confirmed absence, reestablish
  missing authority, then return a qualified proposal. Retain secondary
  reasons. Duplicate or reordered observations leave the decision unchanged.
- **Q22** Use `recover-original-result`, `propose-completion`,
  `repeat-observation`, `recover-evidence`, `reconcile-conflict`,
  `reestablish-authority`, `review-before-execution` or `hold`.
  Never recommend generic retry, resume, execute or force.
- **Q23** Derive expectations separately from native records before SDK
  comparison. Obtain distinct Perfeng and FleetIQ owner statements on #29
  identifying exact revisions, sanitized inputs, evidence states, next
  reads, proposals, prohibitions, decision-changing facts and limitations.
  Programme approval and reviewer findings cannot substitute for either.
- **Q24** Exercise [A01–A17](../recovery/v1/plan.md#verification-matrix),
  including all three combined regressions. Preserve inputs and require
  zero dispatch and no unauthorized state changes.
- **Q25** Close #29 only with both versioned derivations and confirmations,
  corrected and expanded Go examples, applicable scenarios, offline checks,
  CI, independent standards and specification reviews and a bounded #30
  handoff. No export, consumer pin or production authority changes.
  Installed callers and live qualification remain separate deliveries.
- **Q26** After #29 and #13, keep #30 internal and pure Go. Reuse recovery,
  identity and effect descriptions for mechanical comparison and reasons.
  Products own native validation, observations, authorization, fencing,
  progress, execution and live qualification. Exclude clients, network,
  storage and product policy. Require separate interface review with both
  callers before considering export.
