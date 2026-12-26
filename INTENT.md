# Intent and ownership

A maintainer should be able to tell whether two deployment callers need
the same behavior before taking on a shared dependency. Give both owners
the same versioned examples. Make a missing observation or disagreement
visible before either owner changes a caller.

| File an issue in | Responsibility |
| --- | --- |
| [deployment-primitives](https://github.com/stanimirivanov/deployment-primitives/issues) | The shared maintainer owns contracts, examples, comparison failures and defects in any shared Python library or native Go tool. |
| [k8s-infrastructure](https://github.com/stanimirivanov/k8s-infrastructure/issues) | The provider owns target identity, lifecycle, staged release custody, delegated operations and neutral receipts. |
| [perfeng-deploy](https://github.com/stanimirivanov/perfeng-deploy/issues) | Perfeng owns release choice, installer stages, evidence requirements, approval and recovery. |
| [fleetiq-deploy](https://github.com/stanimirivanov/fleetiq-deploy/issues) | FleetIQ owns its packaging, admission rules, release workflow, recovery and qualification. |

For example, zero bytes are a successful bounded input. Perfeng can still
reject empty stage evidence. Infrastructure still verifies the file,
descriptor and digest. A shared verdict grants no authority to open a file,
choose a target, send or retry a write, or declare a deployment complete.

For [the bounded-read comparison](https://github.com/stanimirivanov/deployment-primitives/issues/2),
Infrastructure checks staged release selection first. Perfeng then checks
installed stage evidence. Each returns its revision, supported command and
case results, separating local restrictions from stream behavior. Bring
unexplained differences back to the shared maintainer before proposing code.
