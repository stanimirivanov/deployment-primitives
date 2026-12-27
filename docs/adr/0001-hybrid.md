# 0001 · Share behavior first and choose the implementation per operation

**Historical.** [ADR 0002](0002-go-module.md) supersedes this packaging decision.

**Decision.** Keep language-independent contracts and examples here. A
consumer can use them while retaining its current implementation. This
decision ships no runtime artifact.

- Prefer a Python wheel for a common in-process operation such as reading
  an already opened binary stream. This keeps descriptor ownership and
  error handling with the caller and avoids a process per read.
- Prefer a pinned, standalone Go executable when two callers need the same
  upstream Kubernetes behavior, such as a Pod policy verdict. Use a bounded,
  versioned offline request and response. Keep invalid input, execution
  failure and policy denial distinct. Perfeng and FleetIQ would qualify
  the native verdict separately from their stricter rules.

A single deployment dispatcher would couple product authority and release
cycles. Separate artifacts let consumers adopt either independently, at the
cost of separate builds, platform support, provenance and rollback tests.

Keep the examples alone unless two owners demonstrate the same need and
a concrete benefit over existing tools. Before release, name a maintainer
and qualify the same candidate and restoration of the previous version
through both supported paths. Require separate release approval for each
artifact and a reviewed immutable pin change in each adopting repository.
