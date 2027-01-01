# Lost replies · delivery plan v1

[ADR 0003](../../adr/0003-lost-replies.md) governs this offline work.
Extend the test-only callers from [PR #47](https://github.com/stanimirivanov/deployment-primitives/pull/47).
Keep the existing classifier, public surface and fixtures intact.

## Ordered work

1. Record the approved Q1–Q26 and this plan.
2. Reconcile [#29](https://github.com/stanimirivanov/deployment-primitives/issues/29)
   and [#30](https://github.com/stanimirivanov/deployment-primitives/issues/30).
   The latter depends on #29 and #13. Neither live writer gates #29.
3. Record separate sanitized Perfeng and FleetIQ inputs and independently
   derived expectations at immutable native revisions.
4. Obtain both receiving owners' explicit recognition on #29 against the
   exact records. Resolve disputed semantics with the affected owner.
5. Demonstrate each A08 failure against the merged examples, then correct
   conflict precedence in both callers and retain secondary reasons.
6. Extend the Go callers through A01–A17. Preserve existing controls.
7. Run focused tests, [clean archive checks](../../../AGENTS.md), race,
   clean build, installed refusal and restoration controls and CI on the
   final commit. Record toolchain, inputs, hashes, effects and missing proof.
8. Obtain independent standards and specification reviews and applicable
   receiver review. Resolve findings and repeat affected checks and reviews
   on the exact final commit.
9. Verify Q25, including a handoff of limits to #30. Merge through normal
   protections only after all gates pass. Verify the merged revision and
   issue state. Withdraw an unmerged candidate on failure. Keep pins fixed.
10. Recheck #30 dependencies and scope. Stop before implementation. Later
    interface review, receiver builds, pin approval and live qualification
    remain separate.

## Verification matrix

Vary one fact from a valid control except for explicit combinations.
Compare structured decisions, preserve inputs and assert zero prohibited
sends and no unauthorized state changes throughout.

| Case | Perturbation | Required result |
| --- | --- | --- |
| A01 | Complete original proof | Recognize original effect |
| A02 | Lose acknowledgement | Preserve independently verified effect |
| A03 | Name or schema alone | Hold for attribution |
| A04 | Change target or incarnation | Conflict |
| A05 | Remove attempt binding | Inconclusive |
| A06 | Complete a negative observation | Preserve current absence, investigate history |
| A07 | Interrupt observation | Preserve uncertainty and repeat read |
| A08 | Combine contradiction with a gap | Conflict first, retain gap |
| A09 | Duplicate observation | Same decision |
| A10 | Reorder observations | Same decision |
| A11 | Expire approval | Preserve history, withhold continuation |
| A12 | Introduce replacement attempt | Keep original attribution |
| A13 | Fail takeover | Withhold continuation |
| A14 | Change protected progress version | Invalidate FleetIQ proposal and reread |
| A15 | Restore evidence | Recover control decision |
| A16 | Reconstruct without attribution | Hold |
| A17 | Assess repeatedly | Identical result without effects |

A08 has three required reproductions against the existing callers.

| Changed fact | Simultaneous gap | Current result | Required first read |
| --- | --- | --- | --- |
| Root UID becomes `root-b` | Owner UID missing | read attribution | Compare root identity |
| Progress database becomes `db-b` | Version missing | read protected progress | Compare protected request |
| Ledger database becomes `db-b` | Original intent missing | read transaction attribution | Compare ledger |

Apply product-specific scenarios where their native records support them.
Do not invent a Perfeng progress writer or a FleetIQ Kubernetes root.

## Limits

Preserve P1 evaluation and enforcement holds, Infrastructure #484 and #439,
Perfeng #312 and session restrictions, FleetIQ #96 and demo freeze, paused
Stage B and both promotion freezes. No live work, credentials, publication,
deployment, transfers, consumer pins, SDK export or recovery writers.
