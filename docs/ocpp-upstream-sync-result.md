# Upstream sync result before CC2 hardware test

## Revisions and merge

| Input | Exact revision |
|---|---|
| Original Core baseline v0.186.0-beta.1 | `4d0588e691d7175b09de1bb1e6ba43a26016495d` |
| Upstream recorded in the conformance study | `00bcc1dcf0a1c57b21318a3ed4a4cdde5c6149fc` |
| Verified upstream default branch, `srcfl/ftw:master` | `00bcc1dcf0a1c57b21318a3ed4a4cdde5c6149fc` |
| Published diagnostic branch before merge | `3c5a83986c75282211f7057227c44d33f4659561` |
| Merged Core tested and packaged | `1b0125687e615d240febb335b8e310a8a3b1fb1f` |

`git ls-remote --symref` verified the upstream default branch when fetched.
The previously recorded upstream SHA was still its tip. The baseline was
the merge base. The diagnostic branch received a two-parent merge without
rewriting published history. Git merged both shared integration files
automatically. The merge left the diagnostic OCPP package, dedicated
API handler and OCPP documentation unchanged from its first parent.
The merge also aligned the diagnostic workflow's package metadata.
[Merge commit](https://github.com/Heddan76/ftw/commit/1b0125687e615d240febb335b8e310a8a3b1fb1f).

## Overlap decisions

The upstream delta from the original baseline contains no changes in
`go/internal/ocpp`, `go/go.mod`, `go/go.sum` or `docs/ocpp.md`.
The upstream delta from the study SHA is empty. The OCPP-related
upstream change since the baseline is the Chargers tab refresh fix.
It corrects rendering after the existing inventory call returns.
[Upstream PR #2225](https://github.com/srcfl/ftw/pull/2225).

| Local change or related observation | Classification | Evidence and decision |
|---|---|---|
| Suppress the 1.6J boot trigger after accepted registration | Unrelated upstream changes | Upstream's [reconnect probe](https://github.com/srcfl/ftw/blob/00bcc1dcf0a1c57b21318a3ed4a4cdde5c6149fc/go/internal/ocpp/identity_probe.go#L25) still lacks the accepted-registration guard. The local fix and regression test were retained. [Local commit](https://github.com/Heddan76/ftw/commit/f0aba98c). |
| Select distinct outlet stacks after capability discovery | Unrelated upstream changes | Upstream still probes [feature profiles](https://github.com/srcfl/ftw/blob/00bcc1dcf0a1c57b21318a3ed4a4cdde5c6149fc/go/internal/ocpp/capabilities.go#L43) and uses the [same default outlet stack](https://github.com/srcfl/ftw/blob/00bcc1dcf0a1c57b21318a3ed4a4cdde5c6149fc/go/internal/ocpp/control.go#L107). The local stack-capability and fallback tests were retained. [Local commit](https://github.com/Heddan76/ftw/commit/fdb6b4db). |
| Local GetCompositeSchedule diagnostics | Unrelated upstream changes | Upstream exposes [charger inventory](https://github.com/srcfl/ftw/blob/00bcc1dcf0a1c57b21318a3ed4a4cdde5c6149fc/go/internal/api/api_ocpp.go), and PR #2225 refreshes that inventory in the UI. The local POST makes a distinct on-demand OCPP request for connector 1 or 2 and returns the last accepted profile alongside the charger response. The endpoint and tests were retained. [Local implementation](https://github.com/Heddan76/ftw/commit/fe630241) and [local POST](https://github.com/Heddan76/ftw/commit/98494ac7). |
| Connector isolation and distinct profile IDs from the original baseline | Equivalent shared ancestry | [Upstream PR #2223](https://github.com/srcfl/ftw/pull/2223) is already in both branches via the baseline. Its connector-specific state, addressing and profile IDs are retained. The similarly named local stack change is separate. |
| Reported disappearance of warnings for unconfigured IDs 0–2 | Unresolved | No matching warning removal was identified in the reviewed upstream range. The [status handler](https://github.com/srcfl/ftw/blob/00bcc1dcf0a1c57b21318a3ed4a4cdde5c6149fc/go/internal/ocpp/handlers.go#L745) already treats connector 0 as station status and routes positive IDs to outlet state. The [pending-station message](https://github.com/srcfl/ftw/blob/00bcc1dcf0a1c57b21318a3ed4a4cdde5c6149fc/go/internal/ocpp/handlers.go#L588) is logged at Info. PR #2225 concerns initial UI rendering. Attribution requires the exact warning, emitting component and versions observed. |

No equivalent implementation was found for any of the three diagnostic
changes. None was removed. No local energy-control or configuration
migration change was introduced during the merge. Upstream's two existing
trailing-whitespace lines in its changelog were carried through verbatim.
The diff against the upstream parent passed the whitespace check.

## Verification and packages

[Linux run 48621563871](https://github.com/Heddan76/ftw/actions/runs/48621563871)
passed the targeted OCPP suites and full Linux `make verify` for
`1b0125687e615d240febb335b8e310a8a3b1fb1f`. The latter includes Core and
protocol tests, vet and build. The local Chargers tab test suite also
passed all 33 tests.

The workflow built `ftw-linux-amd64.tar.gz` and
`ftw-linux-arm64.tar.gz` with their two SHA-256 files.
In CI, `sha256sum -c` passed for both archives. The workflow checked
each internal `release-version.json` for `v0.188.1-beta.1`, the requested
architecture and positive state schema metadata. That version identifies
the upstream beta line. The merge SHA and artifact identify this fork
build. The uploaded ZIP digest reported by Actions is
`4ccfdd18b8de2c4154e0a514896764f6e7c4a505ac5a90d42b389523e2b73407`.
GitHub listed the four-file artifact as available on 2026-12-11.
[Installation packages](https://github.com/Heddan76/ftw/actions/runs/48621563871/artifacts/16442707532).

The companion HA branch aligns its app version, bundle metadata and Core
pin with the tested package. Its historical lab workflow keeps explicit
build arguments for its original baseline. The source and package pin
were pushed separately.
[HA packaging commit](https://github.com/Heddan76/home-assistant-addons/commit/33443a6c99f9e717771f974a5e15766f1d0bb1f7).

## Handoff

The Core test and package checks are complete. No live deployment,
controller start, charger command or physical validation was performed.
The reported connector warning and CC2 hardware behavior remain open
for review.
