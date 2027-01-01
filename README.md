# Deployment primitives

The Go module `github.com/stanimirivanov/deployment-primitives` lets Infrastructure,
Perfeng and FleetIQ verify a selected set of local bytes before use. Each CLI
supplies trusted metadata and retains its own [decisions](INTENT.md).
[ADR 0002](docs/adr/0002-go-module.md) covers packaging and rollback.

## Verify local inputs

Build with Go 1.27.3 on Linux amd64. Use a trusted local filesystem with
`/proc/self/fd` and a trusted temporary directory supporting `O_TMPFILE`.
Budget temporary space for the set. Manifest parsing also uses go.yaml.in/yaml/v3 v3.0.6.

The owner opens the approved directory with `os.OpenRoot`, keeps it open
through verification and closes it afterwards. Supply canonical relative
names and SHA-256 values from an independent release record. For example,
to consume a descriptor with a known size and an owner-selected cap:

```go
func consume(ctx context.Context, root *os.Root, digest [32]byte, size int64,
    use func(io.Reader) error) error {
    const capBytes = 16 << 20
    entries := []inputset.Entry{
        {Name: "release/asset", SHA256: digest, Size: &size, MaxBytes: capBytes},
    }
    set, err := inputset.Verify(ctx, root, entries, inputset.Limits{Members: 1, Bytes: capBytes})
    if err != nil {
        return err
    }
    defer set.Close()
    asset, err := set.Open("release/asset")
    if err != nil {
        return err
    }
    defer asset.Close()
    return use(asset)
}
```

- A nil `Size` means only the maximum is known. A pointer to zero requires
  empty input. The set must be nonempty. Known sizes must fit in advance.
  The aggregate ceiling also applies to the actual total, including entries
  of unknown length. Names must be unique UTF-8 paths without empty, dot,
  parent, NUL or backslash components.
- `custody.OpenRegular` anchors each open to the supplied directory. The
  root, parents and regular file must belong to the effective user or UID 0,
  without group or other write bits or set-ID bits. Links, special files and
  multiply linked files fail. `File.Check` rechecks the chain and opened
  identity after reading. A caller can impose additional rules with
  `custody.Policy`. Owners still qualify the root, mount boundaries, locks,
  private modes and source authority. Keep stricter checks under the owner's
  custody throughout verification.
- Every call reads afresh, including warm selections. One anonymous file
  stages the bytes. A failure returns a nil set. Inspect `*inputset.Error`
  for the zero-based index (−1 for a set error). Use `errors.Is` to distinguish
  `fs.ErrNotExist`, `custody.ErrUnsafe`, `io.ErrUnexpectedEOF`,
  `bounded.ErrTooLarge`, `inputset.ErrDigest` and cancellation. A missing
  selected member confers no download permission. Report only safe labels.
- `Open` returns independent read-only views. Finish reading and check errors
  before dependent work. Set `Close` releases storage and invalidates every
  view. Subsequent reads return `fs.ErrClosed` even for empty or exhausted views.
  Cancellation is cooperative between reads. It cannot interrupt a blocked
  filesystem syscall. Changes to source paths cannot change verified bytes.
  For a native tool, copy verified bytes into an exclusive file in a private
  directory. While the writer is still open, acquire a read-only descriptor
  through `/proc/self/fd/<writer-fd>` and confirm both refer to the same file.
  Close the writer before executing the pinned descriptor. Never reopen the
  copy by its original pathname. See the
  [replacement test](inputset/native_test.go). Verification never launches it.

Infrastructure rechecks staged declarations and assets before reservation.
Perfeng binds retained members to descriptors and separately verifies graph,
receipt, enrollment and attestation. FleetIQ checks the complete locked tool
and schema selection before rendering and enforces versions and local-only
references. Each owner must prove refusal on substitution and recovery after
restoring the reviewed bytes through its installed CLI.

## Run a pinned native command

Only the caller can authorize execution. Keep the read-only pin above, the
private directory, any locks and the verified inode protected through return.
Supply literal argv including the program name. No PATH lookup, implicit
environment, shell expansion or work-directory selection occurs.

```go
spec := process.Spec{
    Executable: pin,
    MaxStdout: 16 << 20, MaxStderr: 16 << 20,
    Timeout: 120 * time.Second, Cleanup: 2 * time.Second,
}
argv := []string{"helm", "version", "--short"}
result, err := process.Run(ctx, spec.WithInvocation(argv, workDir, isolatedEnv, nil))
if err != nil {
    return err
}
return verifyVersion(result.Stdout())
```

The caller supplies the version check and environment. WithInvocation returns
a copy that borrows argv, the absolute working directory, the environment
and private stdin. Keep the inputs unchanged through return. Run rejects
a missing invocation or duplicate environment keys. Nil and empty
environments are both empty. ExtraFiles start at fd 3 in order, followed by
the executable. Use close-on-exec on unrelated descriptors. The child shares
open file descriptions, including offsets and flock locks. POSIX process
locks stay with the parent. Trust the tool with every passed descriptor.

Set MaxStdin for private input. Each limit counts bytes and zero permits
only an empty stream. Excess input prevents launch. Run copies stdin, drains
both outputs concurrently, discards diagnostics and buffers stdout up to its
cap. Budget memory for input and output copies plus buffering. An incomplete
write fails. A complete write alone cannot prove the tool consumed the data.
Only success releases private stdout. Spec and Result keep private values
out of formatting, including inside a caller's unexported fields where Go
skips formatting methods. Never log the original inputs or the bytes from
Stdout.

### Lifetime and recovery

Use Linux amd64 with procfs, clone-time pidfds and
`pidfd_send_signal(PIDFD_SIGNAL_PROCESS_GROUP)`. Run checks for group
signalling before launch. Each invocation starts a new session, so unrelated
processes cannot join its group. The pidfd identifies the group even after
the leader exits. No numeric process group ID is used to send a signal.
Run requires trusted native tools whose descendants stay in that group,
unchanged signal permissions, normal child and orphan reaping, responsive
local filesystems and a working scheduler. It cannot contain a daemon that
changes sessions or preempt a stuck kernel call during setup or execution.

The cooperative budget starts at entry. The earlier of the context
deadline and Timeout includes validation, preparation, synchronous launch,
work and cleanup. Reserve a positive Cleanup shorter than Timeout. Run
checks cancellation and the work cutoff (deadline minus Cleanup) just
before submitting the launch. A refusal at this point creates no child.

A permitted launch can block in the runtime or kernel and execute after
the cutoff. Run checks again on return, even on a launch error, and after
releasing borrowed descriptors before starting private I/O. Cancellation,
failure or cutoff triggers SIGKILL for the owned group. Cleanup uses only
the remaining reserve within the original deadline. Run checks leader
status, pipe closure and group disappearance even with closed output pipes.
A blocked operation can delay return. Qualify any stricter caller limit
separately.

Read `result.Evidence` even on failure. Elapsed measures time from entry
through resource release. Overrun measures excess beyond the total deadline.
Authorized records submission permission. Created, Executed and Completed
use `process.No` for pre-submission refusal. On a submission error these
remain `process.Unknown` because the runtime can create and reap a child
internally. A returned PID proves creation. Completed records a terminal
leader status, including a signal. Executed is conservatively Yes only
with successful launch and a zero exit. Otherwise after submission it
remains Unknown. Neither a missing marker nor a reap proves non-execution.
CleanupConfirmed describes this invocation alone. If false, the SDK can
still be reaping its child. A parent can carry an earlier command's
ErrCleanup through cancellation even when this invocation never started.

Use `errors.Is` and `errors.As` because several observations can coexist.

| Observation | Caller action |
| --- | --- |
| ErrInvalid, ErrStart, ErrStdinLimit | Check the specification, platform, tool custody and input before trying again. |
| ErrStdoutLimit, ErrStderrLimit, ErrStdin, ErrStdout, ErrStderr | Discard the exchange. No partial payload is available. |
| ErrTimeout or context.DeadlineExceeded | The operation or caller budget reached its work cutoff. This can precede actual context expiry. |
| context.Canceled or an observed private cancellation cause | Stop the workflow. Match the cause without rendering it. |
| *process.ExitError | Inspect Status.Exited and ExitStatus or Status.Signaled and Signal, including supervisor termination. |
| ErrDescendants | The leader left members in its group. Reject its result even on exit zero. |
| CleanupConfirmed is false | The current command's reaping or group disappearance is unconfirmed. Stop and reconcile its ownership and effects. |
| ErrCleanup with CleanupConfirmed true | The parent carries a cleanup failure. Reconcile the earlier operation before dependent work. |

For example, a caller passing a previous failure to `cancel` must check
both operations. With an already canceled parent and valid `spec`, this
call has no authorization, child or output. The earlier failure still
matches through `errors.Is`. Run and RenderChecked show the public reason
once and keep private cause text out of diagnostics.

```go
ctx, cancel := context.WithCancelCause(parent)
cancel(process.ErrCleanup) // Previous invocation.
result, err := process.Run(ctx, spec)
if !result.Evidence.CleanupConfirmed {
    reconcileCurrent()
}
if errors.Is(err, process.ErrCleanup) && errors.Is(context.Cause(ctx), process.ErrCleanup) {
    reconcilePrevious()
}
if err != nil {
    return err
}
```

Use this operation for qualified observations. It grants no mutation
authority. Effectful callers own separate authorization, operation identity,
durable intent, preconditions, submission evidence, observation and recovery.
Reconcile an uncertain effect before retry.

[Offline examples](process/consumers_test.go) cover selected provider
host observations, four FleetIQ version probes and synthetic Perfeng input.
Perfeng CheckHost stays verification-only. Before migrating admission checks,
the owner still needs a typed distinction between the expected denial, another
denial and an unrelated failure. This API never releases stderr.

## Decode a bounded record

Pass the original, bounded bytes to `strictjson.DecodeObject`. Supply positive
limits for the whole file (including whitespace) and container depth (root
object = 1, each nested array or object adds one, maximum 10,000). Bound the
read first, before hashing or copying. Memory for the decoded tree depends
on the number of values and may exceed the input size.

For example, a caller requiring exactly one integer version field can use
`encoding/json.Number` and an exact key lookup.

```go
func checkVersion(raw []byte) error {
    obj, err := strictjson.DecodeObject(raw, strictjson.Limits{MaxBytes: 4096, MaxDepth: 8})
    if err != nil {
        return err
    }
    if len(obj) != 1 || obj["version"] != json.Number("1") {
        return errors.New("expected version 1")
    }
    return nil
}
```

The decoder requires one UTF-8 object with unique decoded names at every
level. It returns a nil map on failure. Use `errors.Is` with `ErrLimits`,
`ErrTooLarge`, `ErrTooDeep`, `ErrSyntax` (including invalid UTF-8 and trailing
data), `ErrDuplicateName`, `ErrNonFinite` (`NaN`, `Infinity` or `-Infinity`)
or `ErrObject` (a valid non-object). Errors omit input details.

Objects are `map[string]any`, arrays are `[]any`. Strings and booleans retain
their types. Use `v, present := obj[key]` to distinguish null from absence.
Names are case-sensitive. Check all allowed fields in each exact schema.
Numbers preserve their token text, including `1.0` and `1e1000`. The caller
checks range and spelling before conversion. Keep the original bytes for
digests and signatures. Decoding grants no authority to rewrite them.

When a caller must check numbers before even the root object requirement,
use `strictjson.DecodeObjectWithNumberCheck(raw, limits, accept)`. The
side-effect-free `func(json.Number) bool` receives each exact number as it
is read, including at the root and inside arrays. Returning false stops
decoding with `ErrNumberRejected` and a nil map. A nil check is equivalent
to `DecodeObject`. The caller defines the numeric policy.

For inputs with multiple errors, the byte cap applies first, followed by
UTF-8 validation of the entire file. During parsing, number checks run as
tokens arrive. Each object reports duplicate decoded names when it closes.
An invalid value in a repeated field therefore fails before the duplicate
check. A duplicate in a completed inner object stops parsing before later
fields. Root shape and owner schema checks follow successful parsing.

The [record controls](conformance/records.md) exercise historical encodings
and owner-specific refusals without a consumer checkout.

## Render a checked local inventory

Use `manifest.RenderChecked(ctx, tools, inputs, profile)` once per reviewed
render selection. Supply a trusted root and independent `inputset.Entry`
pins for the selected renderer, kubeconform and exactly one standalone JSON
schema per expected API version and kind. The owner binds these pins to
the engine and Kubernetes version. Keep all borrowed inputs stable during
the call. Use a private, trusted executable temporary filesystem. As with
`process.Run`, use reviewed native binaries in an offline environment.
The SDK provides no sandbox for untrusted code.

- Use engine `helm` for one trusted, deterministic template in a generated
  v2 chart and release named `checked`. Use `kustomize` for a stream of
  local resources in a generated composition. No arbitrary chart trees,
  dependencies, plugin options, remote loaders or overlays. Keep values,
  overlays, lint and product-specific restrictions with the receiver.
- Set Kubernetes to a three-part version and Expected to a nonempty exact
  inventory of API version, kind, literal namespace and name. Omit the
  namespace for an absent field. No defaulting or discovery. Duplicate,
  missing, extra and List resources fail the whole call.
- Budget the verified set separately with Limits. MaxBytes caps input,
  each command stream and total canonical output. Timeout covers the
  selection and child calls, with Cleanup reserved by each process inside
  the remaining deadline. Local file I/O and decoding are synchronous.
  Reconcile any process.ErrCleanup before further work.
- Supply UTF-8 YAML with unique string keys, strings, decimal integers
  up to 15 characters, true, false and null. Quote ambiguous strings.
  Anchors, aliases, explicit tags, empty documents, plugin annotations and
  external schema references fail closed. Use fragment references only.
- Each returned Document holds the SHA-256 Digest of its private JSON()
  bytes, checked alone with strict local kubeconform. Documents sort by
  the four identity fields above. Preserve the target version, profile and
  pin record alongside this inventory. Treat the result as private.
  Require independent policy approval for these same bytes. In particular
  a schema pass cannot override any [pod refusal](#pod-policyv1).
  FleetIQ preview, Perfeng preparation and Infrastructure asset owners
  retain admission, compatibility and rollout decisions.

For the additional Linux amd64 native control, set MANIFEST_NATIVE_ROOT
to a prepared directory containing helm 4.3.1, kustomize 5.8.3,
kubeconform 0.8.0 and schemas/namespace_v1.json from FleetIQ 95b2891.
Run `go test -count=1 -v ./manifest` and require both TestLockedNative
subtests to pass. Without this input only the synthetic checks run.
No consumer adoption follows from these controls. On failure discard the
inventory and retain the prior reviewed selection.

## Compare bounded input offline

From a clean source archive, build the maintainer command and run the
independently authored sample. Use an empty output directory outside the
archive. The contract is embedded and its stored SHA-256 checked at runtime.

```text
CGO_ENABLED=0 go build -buildvcs=false -trimpath -o /path/to/bin/conformance ./cmd/conformance
/path/to/bin/conformance conformance/sample.json
```

Expect exit 0 and `bounded-input/v1: 4 cases matched`. In a disposable copy
change `4100ff` to `4101ff`. Expect exit 1, empty stdout and
`comparison failed: below: result differs` on stderr. A match proves agreement
with this fixture only. No installation, sibling checkout, network access,
cluster client or credentials are needed to run it.

### bounded-input/v1

[The fixture](contracts/bounded-input-v1.json) fixes the limit at four bytes.
Each case contains `input_hex` and a hand-authored `expected` result.
Preserve NUL, non-UTF-8 bytes and line endings exactly.

| Case | Input (hex) | Required result |
| --- | --- | --- |
| `empty` | zero bytes | `ok` with an empty payload |
| `below` | `4100ff` | `ok` with the same three bytes |
| `exact` | `41000d0a` | `ok` with the same four bytes |
| `overflow` | `41000d0aff` | `too_large` with no payload field |

Supply a regular UTF-8 JSON file of at most 64 KiB with exactly `version`
(`"bounded-input/v1"`) and `cases`. Map each name once to its observed result.
Use exactly `{"status":"ok","payload_hex":"..."}` with lowercase hex (empty
string for zero bytes) or `{"status":"too_large"}`. Object order is immaterial.
Invalid documents, repeated keys, unsupported versions, missing or extra
cases and differing results fail the comparison.

### bounded-stream/v1

`go test -count=1 -run TestStreams ./conformance` exercises
[the eight cases](contracts/bounded-stream-v1.json) at 64 KiB, 16 MiB and
32 MiB. Repeat `repeat_hex` to `size` or the limit plus `limit_delta`.
Apply `first_read` and inject `then` once. `bounded.Read` preserves short reads,
retries EINTR and refuses EIO, overflow and repeated lack of progress.
It requests at most the remaining budget plus a detection byte. Raw read-ahead
is separate. `bounded.Copy` is for private staging only. Discard its destination
on any failure. The caller owns the stream and decides whether empty is valid.
See [archived caller observations](conformance/baselines.md).
Both APIs retry bare `syscall.EINTR` and transparent single wrappers or
nonempty joins whose every branch ends in that value. A custom `Is(error) bool`
on a wrapper or another leaf makes the result ambiguous. Both APIs stop and
return the original read error. `Read` returns nil bytes, while `Copy` may
have staged a prefix. Never decode or act on that prefix.

The synthetic reader in `bounded` demonstrates how even valid `{}` can arrive
with an incomplete read. It does not reproduce that error on a file or pipe.
Separately, `TestCompleteSelectionBeforeUse` verifies real files against trusted
metadata before decoding. Removing the final newline leaves valid JSON but
blocks use on cold and warm verification. Restoring it permits use again.
A clean EOF alone cannot establish the expected length or digest.

### pod-policy/v1

`go test -count=1 -run TestPodPolicy ./conformance` compares the
[13 expected decisions](contracts/pod-policy-v1.json) with
[recorded observations](conformance/pod-observations.json). It checks the
control, fixture digest, coverage and a changed FleetIQ `other-uid` verdict.
It runs neither consumer. See [policy evidence](conformance/pod-policy.md)
and [archive verification](AGENTS.md).

## Compare target and writer evidence

Call `identity.Match(expected, observed)` with two independent projections
of the same required fields. For example, compare the registered cluster UID
and approved writer UID with the observed namespace UID and actor UID.

```go
expected := map[string]string{"clusterUID": registeredUID, "writerUID": approvedWriterUID}
observed := map[string]string{"clusterUID": namespaceUID, "writerUID": actorUID}
result := identity.Match(expected, observed)
```

Include every field required by the caller, even when unavailable (use an
empty value). A field omitted on both sides cannot be detected. Reject
`identity.Missing` and `identity.Mismatch`. A conflicting identifier takes
priority over incomplete evidence. Only `identity.Same` reports exact equality.
Log only the result. Keep credentials out of the comparison.

Infrastructure still verifies the daemon, endpoint, CA and registration.
Perfeng checks the observer and each scoped writer independently for
foundations and preparation. FleetIQ retains the original Job UID.
Each owner verifies observation sources, accepted principals and access.
Equality alone authorizes no action.

## Observe an original single-attempt Job

Pass the recorded namespace, name and UID to `kubeobserve.ObserveJob`.
Use `WaitRollout` for the same check across a Job watch. The caller supplies
one deadline covering every read, including FleetIQ's other checks within
its original 15 seconds. An unbounded or expired context yields Unknown.
The adapter must respect cancellation and block for the next update after
the initial snapshot. Close it on return. A dropped stream yields Unknown.
Only Pending continues the watch.

The read-only adapter verifies the target and decodes a bounded batch/v1
Job. Reject wrong kinds, malformed fields and invalid Pod UID lists with
`ErrMalformed`. Return `ErrAbsent` only for authoritative absence. Preserve
observed metadata independently, all conditions and Pod counts (omitted
counts default to zero). Set UncountedPods for either outstanding list.
A replacement is Stale. Missing identifiers and contradictory terminal
evidence are Malformed. An indeterminate verdict condition yields Unknown.

Succeeded requires Complete=True, one success and no unresolved or failed
Pods. Failed includes FailureTarget=True, which can precede Pod shutdown.
Neither result establishes the product effect. Infrastructure retains its
qualification rules, Perfeng verifies independent evidence and FleetIQ
checks watch continuity, the original Pod and its exit. No observation
authorizes replacement, replay or another write.

## Plan and recover an action

Use `effects.Describe(action, selection)` with an owner-supplied ordered
`Action.Steps` list. Give every effect its exact scope, including the
transition or proof identity. Bind the target and all input identities in
`Selection.Key`. Use `Cold` for a missing prerequisite download, `Warm`
for a cache-only check and `Always` for unconditional steps. Preview reads
`Plan.Steps()` without an adapter. Record observations independently at
the application's execution boundaries. Compare the complete ordered
`Trace` with `Plan.Compare`. A mismatch identifies the first differing
index. This cannot detect an effect omitted by both the owner and recorder.

For local Linux amd64 storage, all writers must agree on one stable lock
object and protect the namespace against uncooperative changes. Use an
absolute clean directory under root or effective-user ownership without
links or group/other writes (root sticky ancestors allowed). Use a private
0700 directory for confidential names. Acquire `lock.Scope{Directory: dir}`
for directory flock or set `Name` to a persistent lock leaf. Set
`RequireEmpty` for empty capture locks. Supply a context deadline for
contention, then defer handle Close. Descriptors close on exec. Use only
single-component record names distinct from all lock names. The SDK
supports effective-user-owned single-link 0600 files. Separate group exports,
nested reservation layouts and inherited locks need owner integration.

- `durable.CreateOnce` publishes exclusively using renameat2 with
  RENAME_NOREPLACE. `RetainIdentical` also accepts equal bytes and syncs
  them again without replacement. Reserve `ReplaceLocked` for mutable
  journals. Use a local filesystem supporting atomic rename and fsync.
  A crash may leave private .stage- files. Never treat these as records.
- `receipt.Store{Lock: h, Name: leaf}.CommitOnce(attempt, evidence)`
  retains a version 1 JSON envelope containing the attempt and base64
  evidence. Supply a strict JSON object up to 64 MiB and depth 128.
  Request, target, writer and attempt ID are nonempty UTF-8 strings up
  to 4096 bytes each. Use distinct immutable names for intent, observed
  acknowledgement and independent proof. Owners check schema and authority.
- On a lost reply or `durable.ErrUncertain`, reacquire the same scope if
  needed. Call `LoadBound` with the original attempt, phase and independently
  retained SHA-256 of exact evidence bytes. Readback proves current visibility
  only. After matching, CommitOnce can resync identical bytes under the
  same uninterrupted lock. On missing or conflicting evidence stop for
  owner reconciliation. Never infer permission to repeat the operation.

Infrastructure and FleetIQ own action definitions. Their reservation and
restart rules and Perfeng's observation policy remain independent. This new
format does not migrate existing records. Keep previous readers and original
evidence until each owner verifies compatibility and recovery.

## Classify interrupted effects

Call `recovery.Classify(intent, observations)` for one effect. Project the
original request digest, target, writer, UID and attempt into a Binding.
Validate digest syntax, source trust and product evidence before comparison.
For a create, independently bind the assigned UID to the original attempt.
Leave it blank if unknown. Never copy it from the candidate being tested.

Supply Accepted only for an observed acknowledgement. A lost reply can
leave it nil. Supply Proof only for an independently observed effect.
A saved plan, same-name root or successful Job alone cannot establish
the applied resource, original root or committed transaction. Mark any
gap in the required observation as Interrupted, even with partial data.

- Conflicting means a known byte difference between any two records.
- Missing means a complete intent with neither record after a completed read.
- Inconclusive covers interruption, incomplete fields and acceptance alone.
- Matching requires complete original intent and independent proof, plus
  complete consistent acceptance if supplied.

No result authorizes dispatch. Keep missing, conflicting and inconclusive
evidence held for local reconciliation. Each owner retains its own checks
and decides whether to return the original result. No storage format changes.

### Compare several observations

Use the proposed [recovery.CompareEvidence](docs/recovery/v1/interface.md)
when the caller must reconcile several facts about one original effect.
An empty set is inconclusive. Only an explicit completed negative read
can establish absence. The existing Classify contract above is unchanged.
Run the [examples](recovery/compare_test.go) with
`go test -run ExampleCompareEvidence ./recovery`. Receiver adoption and
dependency changes require separate decisions under [ADR 0004](docs/adr/0004-recovery-interface.md).

### Internal assessment after a lost reply

The [internal assessment](internal/assessment/assess.go) serves the two
[offline callers](#compare-lost-replies-offline) under
[ADR 0003](docs/adr/0003-lost-replies.md). Run
`go test -count=1 ./internal/assessment ./conformance ./recovery`.
Each caller validates native records, supplies a bounded set of checked
facts and translates the returned read scope and reasons into its own
operational language. The assessment delegates identity comparison to
CompareEvidence, which uses Classify to check each proof against intent.
It compares all known identities even if the original lacks a field.
Observed values never fill that gap. Duplicate or reordered proofs leave
the decision and sorted reason identifiers unchanged.

A caller must select either original-result reporting or conditional
completion and positively establish current authority. Completion requires
an active request pending the original effect and a protected progress
version equal to the separately reviewed version. Missing progress or
version drift preserves the verified effect and requires a fresh read.
Terminal progress holds. Every next step describes a read. No operation
is performed, approved or retried.

The internal package adds no public API or consumer dependency. Installed
adoption, independent interface review, pins and live qualification remain
separate. To withdraw this candidate keep all receiver revisions unchanged.

## Verify a recorded distribution

Run `go test -count=1 ./transfer ./archive ./oci ./provenance` offline.
[The distribution test](provenance/distribution_test.go) uses synthetic Perfeng
and FleetIQ selections, in-memory HTTP responses and recorded verifier
outcomes. It exercises SDK composition only. Each receiver still qualifies
its installed caller and maintained verifier independently.

1. Choose one store. For HTTPS use `transfer.Fetch` with an explicit
   context-aware RoundTripper, exact destination policy, trust settings
   and optional origin authorization. The transport must interrupt reads
   on close and must not add credentials or follow redirects itself.
   Apply an outer deadline to the full operation. A local miss ends the
   local attempt. Never infer a network source.
2. Stage privately. `archive.Walk` accepts regular files in plain tar,
   single-stream gzip tar or single-disk ZIP32 in local record order.
   Use canonical UTF-8 slash paths. No directory entries, extended tar
   headers, links, archive comments or concatenation. Budget memory for
   input, decoded stream, staged members and metadata. Bound input reads
   in the adapter. Visitor errors stop iteration. Discard all staging on
   any failure, including a short write.
3. Give `oci.VerifyGraph` the independently pinned SHA-256 descriptor in
   policy and the observed root descriptor. Supply media allowlists by
   role and immutable digest reads. Supported roots are OCI image manifests
   and indexes or Docker v2 manifests and lists. An index selects exactly
   one OS, architecture and variant and verifies every child manifest.
   Nested indexes, embedded data and external URLs are unsupported.
   Provide the expected artifact type when present. A referrer requires
   its own pin and the previously verified subject inventory. Keep the
   exact verified bytes for later use. An inventory does not secure a reread.
4. Pass the selected subject inventory to `provenance.VerifySubject`
   alongside independently selected repository, revision, builder and
   validity interval. Bound proof bytes before use and bind them to the
   selected proof layer. The caller's verifier authenticates issuer, time,
   subject and source using its own trust configuration. The SDK returns
   facts only. Operations owns enrollment, destination and promotion.
   No proof, other product's approval or stale selection confers authority.

On refusal retain no usable partial result. Restore the original reviewed
inputs and repeat verification from the root. Withdraw an unadopted SDK
candidate without changing any receiver pin.

## Compare lost replies offline

Run `go test -count=1 -run LostReply ./conformance`. These two test-only
callers freeze synthetic projections for [#29](https://github.com/stanimirivanov/deployment-primitives/issues/29).
The controls start after one send with no usable reply. Vary one fact
at a time, then combine contradictions with gaps. An interrupted read leaves
the outcome unknown. A completed negative read requires a complete original
binding and investigation of prior effects. Neither
caller has a transport, grant or progress writer. The labels stand for
independently verified values, never input to an authorization decision.

### Perfeng root

[Perfeng #82](https://github.com/stanimirivanov/perfeng-deploy/issues/82) ·
[installer](https://github.com/stanimirivanov/perfeng-deploy/blob/86703c5f98c06e094457acb0432f3071ca1033f2/src/handoff/_root_create.py#L217-L307) ·
[Go case](conformance/lost_root_test.go)

Deploy preserves the session. Operations reconciles with Infrastructure
on enrollment or guard drift. The observer separately checks the approved
descriptor and preview, cluster and AppProject UIDs, continuous guard,
creator ServiceAccount reference, Application metadata and desired spec.
The original UID witness comes from independent evidence after creation,
never from the preview or a name lookup alone. All rows prohibit CREATE,
adoption, replacement, sync and child writes. Keep sync held.

| Observation | Next safe read | Only proposal |
| --- | --- | --- |
| Original UID and owner | Confirm current approval, guard, zero children and checkout namespaces, no sync operation | Recover the original rootUid with submission none |
| Changed identity | Compare retained IDs and preview with observer and enrollment records | Stop for reconciliation |
| Same name and spec without attribution | Read original UID witness and creator owner reference | Hold |
| Missing observation | Repeat independent Application read in the original session | Hold |

The create command can write on confirmed absence. Never use it as an
unconditional probe. A later create needs a separate evaluation.

### FleetIQ migration

[FleetIQ #134](https://github.com/stanimirivanov/fleetiq-deploy/issues/134) ·
[request](https://github.com/stanimirivanov/fleetiq-deploy/blob/95b289116c57a47e4b601997c5222a0bf6392a62/contracts/releases/request.json) ·
[phase admission](https://github.com/stanimirivanov/fleetiq-deploy/blob/95b289116c57a47e4b601997c5222a0bf6392a62/tools/releases/phase-policy.mjs#L46-L96) ·
[Go case](conformance/lost_migration_test.go)

FleetIQ Deploy owns protected progress under the registered principal.
This example assumes reviewed migration prerequisites. The intent label
represents evidence linking the original transaction to the pending step,
without prescribing a PostgreSQL column. A replacement attempt needs fresh
approval and exclusive authority. All rows prohibit migration submission,
progress writes, activation and receipt publication. Keep writers fenced
and report recovery-required with missing proof on uncertainty.

| Observation | Next safe read | Only proposal |
| --- | --- | --- |
| Attributed commit and pending migration | Recheck active request, phase prefix, ledger, fence and takeover evidence | Conditional migration completion for the original request at the observed progress version |
| Changed identity | Compare candidate, principal, cluster, database, PVCs and phase revision with protected intent | Reject inheritance or replay |
| Matching schema without attribution | Read transaction ledger against original intent | Hold |
| Missing progress or observation | Reread the missing protected record or ledger | Hold |
| Unproved takeover | Account for prior Workflow, Jobs, Pods, sessions and prepared transactions and verify database, launch and activation paths closed | Refuse takeover |

The [Perfeng owner](https://github.com/stanimirivanov/deployment-primitives/issues/29#issuecomment-8279528056)
confirmed [PRoot-v1](docs/recovery/v1/perfeng.md). The [FleetIQ owner](https://github.com/stanimirivanov/deployment-primitives/issues/29#issuecomment-8279538557)
confirmed [FMigration-v1](docs/recovery/v1/fleetiq.md). See
[ADR 0003](docs/adr/0003-lost-replies.md) and the [verification matrix](docs/recovery/v1/plan.md#verification-matrix).
Run `go test -count=1 -v -run LostReply ./conformance` to see the cases.
Known contradictions take precedence while retaining secondary reasons.
Keep verified original effects separate from current authority. Read
protected progress again if its version changes. Installed readback,
observation trust and live qualification remain with the products.
