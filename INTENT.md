# Intent and ownership

Three independently installed Go CLIs need the same mechanical check before
using reviewed local assets. A maintainer can compare their observations against
the same frozen examples. Keep caller-specific policy and authority separate.

| File an issue in | Responsibility |
| --- | --- |
| [deployment-primitives](https://github.com/stanimirivanov/deployment-primitives/issues) | The shared maintainer owns the Go module, byte contracts, examples, comparator and all-or-nothing snapshots. |
| [k8s-infrastructure](https://github.com/stanimirivanov/k8s-infrastructure/issues) | The provider owns target identity, lifecycle, staged release custody, delegated operations and neutral receipts. |
| [perfeng-deploy](https://github.com/stanimirivanov/perfeng-deploy/issues) | Perfeng owns release choice, installer stages, evidence requirements, approval and recovery. |
| [fleetiq-deploy](https://github.com/stanimirivanov/fleetiq-deploy/issues) | FleetIQ owns packaging, admission rules, release workflow, recovery and qualification. |

For example, zero bytes are a successful bounded input. Perfeng can still
reject empty stage evidence. Infrastructure still checks the selected release.
FleetIQ still rejects unregistered tools. A verified set grants no authority
to acquire a missing file, choose a target, dispatch a write or declare success.

Use [the module decision](docs/adr/0002-go-module.md) and
[offline checks](AGENTS.md) for a shared change. Report unsupported cases,
local restrictions and differences before proposing a rollout.
