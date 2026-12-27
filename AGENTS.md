# Contributing and reviewing

Start with [intent](INTENT.md) and [ADR 0002](docs/adr/0002-go-module.md).
Name the caller, current result, promised change, preserved local decisions
and forbidden effects in the owning issue. Keep one reviewable outcome per PR.

1. Agree on observable examples with the receiving owners. Add a failing
   check through the [documented entry points](README.md) before changing
   behavior. Use synthetic inputs and independent expectations. Preserve
   reviewed fixtures and version changes explicitly.
2. Keep executable code, tests and tooling Go-only. Stay offline and
   independent of sibling repositories. Leave adapters, policy and rollout
   in the owning repositories. Never launch historical implementations.
3. Review the full diff and repeat these checks on the exact committed head.
   Use Linux amd64 with Go 1.27.3, a prepared local cache and a race-capable
   builder. Set `GOWORK=off`, `GOTOOLCHAIN=local` and `GOPROXY=off`. Extract
   `git archive HEAD` into an empty directory and run from its root.

```text
sha256sum contracts/*.json conformance/*.json
gofmt -l .
go mod tidy -diff
go mod verify
go list -m all
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...
CGO_ENABLED=0 go build -buildvcs=false -trimpath -o /path/to/bin/conformance ./cmd/conformance
```

Record the archived commit separately. Disabling VCS stamping prevents an
unrelated parent repository from affecting an archive build.
Require clean formatting and module metadata. Check file types, modes and
dependencies. Verify each negative control fails for the intended reason.
The installed comparison suite runs a fresh process for every observation
and rebuilds three corrupted embedded fixtures. Repeat the documented
[positive and negative controls](README.md#compare-bounded-input-offline)
outside the tree with only the binary and observations, an empty environment
and no network. Check the binary digest, build information and child effects.

Record base and head, fixture versions and stored SHA-256 values, commands,
results, skips and limitations in the PR. Identify the next owners and
rollback path. Hand all three owners the same reviewed revision and digests.
A passing sample alone cannot establish consumer adoption.
