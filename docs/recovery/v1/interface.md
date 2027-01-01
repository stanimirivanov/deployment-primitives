# Comparing evidence for one effect

This is a candidate under [ADR 0004](../../adr/0004-recovery-interface.md).
The SDK maintainer and both receiving owners must accept the exact reviewed
revision before export. The [examples](../../../recovery/compare_test.go)
use `github.com/stanimirivanov/deployment-primitives/recovery`.

## Inputs and trust

Keep the original protected binding separate from every observation.
Use a bounded list for one effect. Only compare validated, canonical,
nonsecret identifiers. Blanks are unknown. Other values compare byte for
byte. A reply is never an independent observation. In particular, copying
intent into an observation proves nothing. Neither a matching object name
nor a successful Job establishes the original attempt.

Construct each fact using `NewEvidence(kind, ref, binding)`. Use a unique
nonblank, nonsecret label that the product can trace to the checked source.
Supply the following roles.

| Role | Binding | Meaning |
| --- | --- | --- |
| Acknowledgement | Known reply fields | A reply was received. |
| PartialObservation | Known observed fields | Even a full set of identifiers lacks verified effect evidence. |
| VerifiedObservation | Independently observed fields | The receiver verified the effect. Missing fields still prevent a match. |
| ConfirmedAbsence | Empty | An authoritative negative read completed for this exact effect. |
| InterruptedRead | Empty | A required read failed or was interrupted. |
| PriorEffect | Empty | The original effect was independently verified earlier. |
| PriorDispatch | Empty | A send for the original effect is established. |
| NoDispatch | Empty | Non-dispatch of that effect is positively established. |

History and read status must already be bound to the original by the
caller. Refuse ambiguous provenance or pass only known partial facts.
Treat construction errors as a refusal. Never silently omit a rejected
fact. Zero and unknown kinds, invalid shapes and blank labels fail
construction. A zero Evidence or different facts sharing a label prevent
a match, while independent contradictions remain visible.

## Decision and diagnostics

`CompareEvidence` preserves Original exactly. References identify all
supplied, constructed facts, including contradictory ones. References
and Reasons are separate sorted sets owned by the caller. Repeating or
reordering facts leaves them unchanged. Next describes a read. No value
grants execution, retry or approval. Apply this precedence from the top.

| Evidence | State | Next |
| --- | --- | --- |
| Known conflict, even across gaps | Conflicting | ReadIdentity |
| Invalid evidence, partial observation or missing identifier | Inconclusive | ReadAttribution |
| Interrupted, empty, only history or reply without proof | Inconclusive | ReadObservation |
| Complete binding and authoritative absence without reply or proof | Missing | ReadHistory |
| Complete independent proof with no unresolved gaps | Matching | ReadAuthority |

Stable reason identifiers accumulate even when another decision wins.

- `changed.<field>` and `missing.<field>` mean disagreement or a blank
  for `request`, `target`, `writer`, `uid` or `attempt`.
- `changed.ack` marks a reply inconsistent with the original or another
  reply. `changed.binding` marks a reply inconsistent with an observation.
  `missing.ack` marks incomplete reply fields. `ack-only` means a reply
  without an observed row.
- `changed.existence` marks absence against verified original effect
  evidence. `changed.dispatch` marks non-dispatch against a proven send,
  verified original effect or complete acknowledgement matching intent.
- `absent` records a completed negative read. `interrupted` includes
  a missing read when there is neither a row nor completed absence.
  `partial.observation` marks unverified evidence. `invalid.evidence`
  marks zero facts passed as Evidence values or inconsistent label reuse.

Hold on unexpected states, reasons, reads or combinations. Keep the
product's full [ADR 0003](../../adr/0003-lost-replies.md) report, including
authority and prohibited effects. Preserve verified history when authority
expires. Only new independent facts justify upgrading a gap or conflict.
The [root](perfeng.md) and [migration](fleetiq.md) owners control native
validation, fencing, guarded progress, proposals and any later execution.

## Compatibility and withdrawal

The proposed support commitment covers the import path, public names and
values, diagnostic meanings, precedence, deterministic output, immutability
of inputs and absence of I/O. Existing Classify, Binding, Observations and
EvidenceState remain compatible. In particular, Classify with complete
intent and empty Observations still returns Missing. CompareEvidence with
no facts returns Inconclusive. No persistent format is introduced.

Withdraw the draft on rejection. After export, review a revert against
known consumers. Suspend affected trials on a shared defect. Restore each
receiver's previous compatible source, module files, verified binary and
selection together before removing an import it requires. Verify prior
behavior and refusal controls. A failed restoration requires owner-led
recovery. Experimental pins, supported adoption and activation are separate.
