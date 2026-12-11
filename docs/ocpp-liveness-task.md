# OCPP liveness and safe charging initiation — Codex task

Continue on ctek-diagnostics, building on docs/ocpp-watchdog-result.md and commit 9b6a9dc64df4c6f0314520785f6d52b025cceff8. Check current upstream for overlap before implementing.

## Hardware evidence (2026-12-11, CET)
Diagnostic build v0.188.1-beta.1 with FTW_OCPP_WATCHDOG_TRACE=1, CTEK CC2 two configured outlets, car plugged into outlet 1, ordinary Ferroamp integration, 35 A main fuse. Sanitized excerpts:
- 16:08:02.646 profile reply connector=1 answered=true accepted=true; applied 0 A.
- 16:08:04.611 both CTEK:1 and CTEK:2 telemetry stale timeout=1m0s; leaving charger at its last granted limit.
- 16:08:32.497 heartbeat received; 16:08:32.642 accepted profile 0 A.
- 16:10:58.642 accepted profile 0 A.
- 16:11:00.612 both outlets stale; last granted limit retained.
- 16:11:28.494 heartbeat received; 16:11:28.644 accepted profile 0 A.
No MeterValues in either supplied excerpt. Logs are discontinuous; exact heartbeat cadence is not established. BootNotification trigger rejected in first excerpt. Repeated Ferroamp NAK Other transaction in progress is a separate unresolved issue; do not modify Ferroamp here.
The new default routing works in these excerpts. Communication is demonstrably responsive immediately before offline classification. Actual charging initiation failure is not yet fully explained; accepted 0 A is not evidence that a positive profile would start charging.

## Required work
1. Trace current watchdog, OCPP connection/registration, outlet status, power freshness, aggregate EV accounting and fuse-budget gates. Verify applicable OCPP 1.6J specification and errata, including heartbeat negotiation, WebSocket liveness, transaction lifecycle, optional triggers and profile semantics. Cite exact sections. Investigate whether unconfirmed registration is relevant, without assuming it is causal.
2. Implement minimal generic separation of station communication health, per-outlet measured power freshness and per-outlet charging/connection state. A valid response can demonstrate communication, never refresh measured watts. Heartbeat must not make old power current. Keep true disconnect/timeouts and stale data protection. Avoid CTEK-specific logic, arbitrary watchdog extension or fabricated zero measurements.
3. Investigate and implement standards-compatible safe initiation from Preparing without transaction-relative MeterValues, if supported by evidence and existing architecture. Explicitly establish how available capacity is conservatively bounded with unknown power, including existing grants, other outlets and grid telemetry. Preserve all fuse, phase, aggregate and dispatch safeguards. If safe initiation cannot be established, retain blocking behavior and document the blocker rather than bypassing it. Do not assume accepted profile equals effective schedule or actual power. Consider optional GetCompositeSchedule/RemoteTrigger only with capability and error handling; no mandatory reliance on optional features. Preserve continuous session pause/resume behavior.
4. Regression tests: reproduce observed accepted 0 A replies every 2s with heartbeat gap >60s, no idle MeterValues; dual and single outlets; independent outlet states; stale nonzero readings; delayed/out-of-order samples; actual disconnect/reconnect, rejected/no replies, unconfirmed registration; safe start with and without adequate fresh grid data; competing EV grants, fuse clamp, pause/resume, transaction start/stop. Verify no stale watts become fresh and no unsafe allocation. Preserve Lua driver behavior. Distinguish simulator outcomes from hardware proof.
5. Keep scope OCPP and necessary narrowly scoped shared interfaces only. No unrelated energy optimization, cloud, Ferroamp or HA redesign. No changes to live home, no concurrent controllers. Retain opt-in sanitized diagnostics.
6. Run targeted tests and full make verify, relevant UI tests if changed; build amd64/arm64 diagnostic packages with existing workflow. Report upstream baseline, changes, exact safety invariants, test results, remaining uncertainties, artifact link/checksum and a minimal staged hardware validation plan. Write docs/ocpp-liveness-result.md. Commit to ctek-diagnostics, not upstream. If scope or safety is unresolved, report rather than silently broaden.

