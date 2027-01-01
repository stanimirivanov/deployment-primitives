# 0004 · Recovery interface decisions v1

The owner accepted Q1–Q27 on 1 January 2027 for the offline work after
[#30](https://github.com/stanimirivanov/deployment-primitives/issues/30)
at `312b9ae75bdd7fc91b48d7912c2b8369cdb68ca9`. The API is a candidate.
No interface, dependency pin, adoption or activation is approved here.

[ADR 0003](0003-lost-replies.md) and the confirmed
[Perfeng](../recovery/v1/perfeng.md) and [FleetIQ](../recovery/v1/fleetiq.md)
records at `f0e997c` remain the historical baseline. The clarifications
below govern mixed cases and the prospective interface. Numbers in this
document belong to this decision, independently of ADR 0003.

## What can be shared

1. **Q1** Keep the assessment internal. Evaluate a smaller additive operation
   in the existing recovery package.
2. **Q2** Share mechanical identity comparison, original attribution, stable
   reasons and read categories. Products own native facts, authority,
   fencing, progress, operational interpretation, proposals and execution.
3. **Q3** Compare known identifiers in partial observations. Neither presence
   of a row nor matching identifiers prove existence or dispatch on their own.
4. **Q4** An unsent Perfeng CREATE has no independently assigned UID.
   Keep the effect inconclusive. Never invent a UID. A different pre-CREATE
   assessment needs separate semantics.
5. **Q5** Conflicts come first. For a verified commit and active progress,
   reread a missing or stale version before deciding phase eligibility.
   Terminal requests stay held. Retain all reasons. FleetIQ derives the
   required prefix from its actual release plan.
6. **Q6** Establish authority positively. Keep reviewed intent, original
   proof, retained version and current read independently sourced. Prevent
   invalid combinations by construction or refuse them before any effect.
7. **Q7** Separate export, experimental pins and supported adoption.
8. **Q8** Perfeng and FleetIQ qualify recovery. Infrastructure participates
   in three-CLI module qualification under [#25](https://github.com/stanimirivanov/deployment-primitives/issues/25).

## Prospective public contract

9. **Q9** Evaluate `recovery.CompareEvidence` with one comparison
   implementation. Preserve `Classify`, `Binding`, `Observations` and
   `EvidenceState`, including existing empty-observation behavior.
10. **Q10** Distinguish original intent, acknowledgement, partial and
    verified observations, completed absence, interruption and historical
    facts through explicit types and checked construction.
11. **Q11** Empty, partial, interrupted or acknowledgement-only evidence
    is inconclusive. Missing requires complete binding, affirmative
    authoritative absence and neither acknowledgement nor proof. Verified
    disappearance conflicts. A contradiction outranks a gap. Only complete
    independent proof can match.
12. **Q12** Return original attribution, evidence state, deterministic typed
    reasons, typed next-read category and relevant observation references.
    Each product assembles its own full ADR 0003 Q20 report.
13. **Q13** Native facts can restrict a common match. Preserve verified
    history when authority lapses. Require new independent evidence before
    upgrading incomplete or conflicting evidence.
14. **Q14** Protect imports, identifiers, states, reason meanings, read
    categories, precedence, determinism, input immutability, zero and
    unsupported values and freedom from I/O and executable effects.
    Hold on unfamiliar decisions.

## Evidence required before export

15. **Q15** Deliver four separately verified corrections in order. Require
    positive Perfeng authority, correct the unsent UID example, distinguish
    partial evidence from proof, then restore FleetIQ freshness precedence.
    Reproduce failures, exercise restored controls and review each revision.
16. **Q16** Compare existing public functions with product reconciliation
    against the candidate on identical cases. Require a demonstrated
    advantage in correctness, simplicity or support cost without policy
    coupling. If the baseline suffices without duplicated reconciliation,
    retain the internal implementation and record why.
17. **Q17** Identify the merged revision, canonical module path and version,
    independently verified module and go.mod sums, dependency differences,
    toolchain, platforms, reproducible artifacts, reviews and restoration.
18. **Q18** Prove rollback of prior compatible source, dependency files,
    binary and selection together. A pin downgrade alone can break imports.
19. **Q19** Require completed corrections, necessity, both owners' acceptance
    of the exact semantics, external usability, compatibility, negative
    and restored controls, independent reviews, public Go documentation,
    executable examples and a maintainer support commitment before export.
20. **Q20** Require Level 3 independent challenge with outcomes predicted
    before seeing the proposal. Cover combined gaps, false attribution,
    confused roles, stale progress, unknown results and concealed effects.
    Resolve findings and repeat affected checks on the final revision.
21. **Q21** Exercise disposable external Go callers for both products.
    Test normal use, misuse, refusal, determinism, input preservation,
    restoration and zero prohibited sends. Keep production dependencies fixed.

## Receiver decisions

22. **Q22** FleetIQ [#218](https://github.com/stanimirivanov/fleetiq-deploy/issues/218)
    is first when eligible after #148 and explicit trial approval.
    Only propose completion for the original commit at the reviewed version.
    Live continuation stays with FleetIQ #134.
23. **Q23** Perfeng [#317](https://github.com/stanimirivanov/perfeng-deploy/issues/317)
    follows #312, #315 and separate pin approval. Offline design may proceed.
    Only report the witnessed original UID with submission none and sync held.
24. **Q24** Infrastructure [#484](https://github.com/stanimirivanov/k8s-infrastructure/issues/484)
    remains held. Verify module compatibility separately. No recovery
    adapter without a demonstrated use.
25. **Q25** Record revision, evidence, limitations, rollback and responsible
    role at each gate. The SDK maintainer and both owners accept the exact
    interface. Each receiver separately approves its trial and later
    adoption. Existing operational authorities alone decide activation.
26. **Q26** [#31](https://github.com/stanimirivanov/deployment-primitives/issues/31)
    requires both installed readers in both modes on the same reviewed
    revision. Compare independent expectations, native diagnostics and
    effects. Reject swapped verdicts, missing reports and concealed sends.
    Demonstrate restoration. Keep [ADR 0002](0002-go-module.md) and #25
    three-CLI acceptance separate from lifecycle qualification in #34.
27. **Q27** Suspend affected trials on a shared defect. Isolate adapter
    failures to the receiver unless evidence implicates others. Withhold
    claims with missing evidence. Reject mismatched inputs before use.
    Failed rollback requires owner-led recovery. Continue independent
    eligible work around external dependencies.

Preserve [programme holds](https://github.com/stanimirivanov/deployment-primitives/issues/40),
including P1, Stage B, both promotions, Infrastructure #484 and #439,
Perfeng #312 and session limits, Simulator #96 and the demo freeze.
No credentials, live operations, publication, transfers, consumer pins,
deployment or writer authority follow from this decision.
