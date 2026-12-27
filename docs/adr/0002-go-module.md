# 0002 · Verify local input sets in one Go module

**Accepted for [D1](https://github.com/stanimirivanov/deployment-primitives/issues/17).**
Supersedes the packaging decision in [ADR 0001](0001-hybrid.md).

The three installed Go CLIs must check complete selections, including warm
inputs. The earlier stream comparison alone could establish neither safe
file custody nor stable use after verification. Link one reviewed module
directly into each CLI. Share bounded reads, read-only custody, snapshots
and offline examples. Keep the comparator a maintainer-only binary.

The shared maintainer owns the module and examples. Each receiver controls
its independent build, release and rollback. Linux amd64 requires local
descriptor access and anonymous staging space. Reverification costs local
I/O and scratch space up to the caller's aggregate limit. There is no
shared runtime, activation, policy verdict or state service.

Before adoption, qualify the same immutable revision through all three
installed callers. Review pin changes separately. Withdraw an unactivated
candidate on failure. After activation use only a verified compatible Go
revision and data selection. Without one, stop and retain evidence for
owner-led recovery. Historical comparisons and custody remain intact.
