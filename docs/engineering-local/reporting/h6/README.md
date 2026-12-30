# H7 reporting · Deployment primitives

The [workflow](../../../../.github/workflows/h7-reporting.yml) runs only on pushes to
`feature/h7-reporting` with read access to repository contents. It does not
replace a required check or authorize a deployment, release or promotion.
Stop pushing to that branch to stop collecting evidence.

The [H6 record](record.json) and [results](results.md) are historical expectations.
Their source revision and earlier evidence hashes describe that trial only.
The H7 test checks the actual clean checkout, prints its commit and tree, verifies
the locked files and runs the observer again. A successful report requires
pass, fail, blocked and restored pass in that order. The missing case exits zero.
Comparing just exit codes loses this distinction.

The control changes a copy of the namespace schema, omits native inputs and
then restores them. The archive job includes normal and race tests and the
installed comparator. For #57 the unchanged H1 observer must see one public
reason, retained cause identities, no output, confirmed child cleanup and
both restorations in normal and race runs. The process suite independently
holds a descendant to exercise unconfirmed local cleanup.

## Replay

Use a fresh Linux amd64 checkout of the exact push SHA, Go 1.27.3 with cgo
and an empty absolute `RUNNER_TEMP` outside the checkout. Use the job's Go
environment and set `H7_SHA` to that expected full SHA. Prepare the public
inputs as shown in the workflow. Keep the staged tools under RUNNER_TEMP/native.
Run the final shell step verbatim with `GOPROXY=off GONOPROXY=none`.
For a focused check after its environment exports, run

```sh
go test -tags=h7 -count=1 -timeout 15m -v -run '^Test(Live|IncompleteEvidence)$' ./docs/engineering-local/reporting/h6/testdata
```

Require a complete job and the same SHA, tree, workflow, Go tool, prepared
inputs and claim in both places. Compare all lines beginning with `H7 `
after removing runner timestamps and sorting in C locale. Retain duplicates.
Check binary digests separately. Missing results or a different checkout
prevent a parity decision. Raw event streams stay in temporary storage.
