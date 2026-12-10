# OCPP 1.6J interoperability study result

**Decision for review.** Reproduce the two-outlet profile interaction on a
deterministic charge-point peer first. FTW sends both outlets a
`TxDefaultProfile` at stack level 1. Its tests demonstrate that the two
messages reach the right outlets, but do not evaluate replacement,
composition, or effective current. A separate source-level deviation is
FTW's boot trigger on a reconnect after a previously accepted boot. No
reviewed evidence establishes the cause of the CC2's failed start.

## Baselines and authorities

- Baseline is [v0.186.0-beta.1](https://github.com/srcfl/ftw/tree/4d0588e691d7175b09de1bb1e6ba43a26016495d)
  at `4d0588e691d7175b09de1bb1e6ba43a26016495d`. The fork's starting
  commit `99c2edea5d8181ab1355755529d11578ae371b77` adds the assignment
  and a preceding CI workflow. The protocol sources match the baseline.
  [PR #2223](https://github.com/srcfl/ftw/pull/2223) merged as
  `ef9197e8` and is in the baseline. It splits outlet state, transactions,
  metering, boot limits and profile IDs while keeping a whole-station
  compatibility path.
- Fetched [upstream master](https://github.com/srcfl/ftw/tree/00bcc1dcf0a1c57b21318a3ed4a4cdde5c6149fc)
  at `00bcc1dcf0a1c57b21318a3ed4a4cdde5c6149fc` on 2026-12-10.
  The baseline is its ancestor. The diff is empty for
  `go/internal/ocpp`, `go/internal/loadpoint`, the pinned Go
  dependencies and `docs/ocpp.md`. The reviewed changes in Core wiring
  and control concern other areas. The OCPP behavior below remains
  present at the inspected upstream head.
- **S** is OCA *OCPP 1.6 edition 2 FINAL*, 2017-09-28. **J** is
  *OCPP-J 1.6 Specification*, v1.6, 2015-10-08. **E** and **JE** are
  the general and JSON errata, both release 2025-04 dated 2025-04-30.
  The official bundle also supplied the operation-specific JSON schemas
  under `schemas/json`. JE §1.1 identifies the updated
  `StopTransaction.req` schema with `urn:OCPP:1.6:2025:04`.
  Specification, schema and errata files were inspected locally.
  [OCA official download](https://openchargealliance.org/my-oca/ocpp/).
- OCA's *OCPP 1.6 Test Procedure & Test Plans* v2.4.1 final §8.1.1
  specifies edition 2, the general v4.0 errata release of 2019-10-23,
  and Security Whitepaper edition 3 as the certification test basis.
  This study also checks the newer general and JSON errata in the
  current protocol bundle. OCTT test case references below are from
  *TestCaseDocument 2026-02*, §3 for the central system under test.
  Certification considers Core mandatory on both sides and Smart
  Charging mandatory for a CSMS certificate, optional on the charge
  point. Protocol feature-profile support and certification scope are
  different questions. This is a scoped review without an OCTT run or
  certification claim.
  [OCA certification](https://openchargealliance.org/certificationocpp/certification-ocpp-1-6/)
  [Test plans](https://openchargealliance.org/wp-content/uploads/2026/07/02.-Test-Procedure-Test-Plans_OCPP16_v2.4.1_final.pdf)
  [Test cases](https://openchargealliance.org/wp-content/uploads/2026/03/CompliancyTestTool-TestCaseDocument.pdf).

## Baseline evidence matrix

FTW references are relative to this repository. Library references are to
[ocpp-go v0.19.0](https://github.com/lorenzodonini/ocpp-go/tree/v0.19.0),
pinned at [go.mod:41](../go/go.mod#L41). “Coverage gap” describes missing
evidence for the stated path. “Certification gap” refers to the published
CSMS test scope, independent of what a local automatic session requires.

| Operation | Normative reference | Applicable requirement | Source | Existing test | Classification | Evidence gap | Symptom relevance and next step |
|---|---|---|---|---|---|---|---|
| WebSocket and JSON framing | J §§3.1–3.2, 4.1–4.2; JE §§3.1, 3.8, 3.10, 5 | Negotiate `ocpp1.6`; exchange UTF-8 JSON arrays for CALL, CALLRESULT and CALLERROR with the defined shape. Pre-acceptance `SecurityError` on other calls is a recommendation. | [server.go:122](../go/internal/ocpp/server.go#L122), library `ocppj/ocppj.go`, `ocppj/server.go` | `TestWrongOCPPVersionIsLogged`, library `ocppj` codec suite | Binding delegated to library; pre-acceptance recommendation gap | FTW separates transport authentication, adoption and identity but exposes ordinary handlers before a boot on the current socket. Registration history across reconnect is not established by that fact alone. | Low when calls already succeed. Exercise initial boot and reconnect independently with correlated envelopes. |
| Correlation and errors | J §§4.1.1, 4.1.4, 4.2.2–4.2.3; JE §§3.1, 3.5, 5 | Echo message ID on result/error. Error envelope differs from an operation's business status. The sender's ID uniqueness applies within the connection. | Library `ocppj/server.go:267`, `ocppj/dispatcher.go`; [control.go:329](../go/internal/ocpp/control.go#L329) | Library `ocppj` suite, `TestRejectedProfileIsAnError`, `TestOldSocketAcceptedCommandCannotAcknowledgeReplacement` | Existing correlated path and negative tests; raw-wire coverage gap | No OCA schema/envelope oracle for FTW integration, including timeout, absent result and reconnect. | Medium for a misleading accepted log. Capture both message IDs and socket epoch before reading application state. |
| BootNotification and boot trigger | S §§4.2, 5.17, 6.3–6.4; E §3.40 (heading points to §5.18, text concerns TriggerMessage); OCTT TC_001_CSMS | Boot response carries status, current time and interval. After an accepted boot, E §3.40 prohibits issuing a new boot trigger until the station sends a BootNotification. | [handlers.go:588](../go/internal/ocpp/handlers.go#L588), [handlers.go:643](../go/internal/ocpp/handlers.go#L643), [identity_probe.go:25](../go/internal/ocpp/identity_probe.go#L25), [identity_probe.go:100](../go/internal/ocpp/identity_probe.go#L100) | `TestBootAndMeterValuesPushDerEV`, `TestReconnectRequestsFreshBootOverBothOCPPProtocols` | Normal boot response present. Source-level deviation for a continuing prior registration after a transport-only reconnect. TriggerMessage belongs to optional Remote Trigger. | FTW resets identity on socket changes and probes an adopted station lacking fresh boot on that socket. No accepted-registration guard on that path. The unit test expects the reconnect trigger. | Medium if the failure follows reconnect; lower for a stable session. Reconnect a registered peer without rebooting it and verify suppression in any future fix. |
| Heartbeat | S §§4.6, 6.29–6.30; J §5.3 | A Heartbeat request receives current time. WebSocket ping can maintain transport but is a different mechanism. | [handlers.go:678](../go/internal/ocpp/handlers.go#L678), [server.go:122](../go/internal/ocpp/server.go#L122) | `TestSilentChargerSocketFollowsHeartbeat`, `TestHeartbeatDefaultIsHalfTheWatchdog` | Required Core response present; transport/timer policy | No dedicated assertion of response time field on the raw wire during concurrent calls. | Low; confirm connection stability without attributing outlet state to heartbeat. |
| StatusNotification | S §§4.9, 6.47–6.48, 7.7; E §§3.19, 3.64; OCTT TC_003_CSMS, TC_004_2_CSMS | Connector 0 is station status with a limited enum. Outlet states are independent. Confirm valid notifications. | [handlers.go:724](../go/internal/ocpp/handlers.go#L724), [handlers.go:745](../go/internal/ocpp/handlers.go#L745), [handlers.go:782](../go/internal/ocpp/handlers.go#L782) | `TestAvailableOnOneOutletLeavesTheOtherCharging`, `TestConnectorZeroFaultReachesEveryOutlet`, `TestOCPPChargePointAvailableIsNotACableStatus` | Required response and correct station Available separation. Project policy fans station fault/unavailability out locally. | No exact dual-outlet timeline matching the reported repeated states. A station fault can influence local availability without proving each CP outlet sent that state. | High for reconstructing the failure. Attribute each transition to its message connector and timestamp. Include an authorization timeout control. |
| Authorize | S §§4.1, 6.1–6.2; OCTT TC_003_CSMS and TC_023_1/2/3_CSMS | Respond with `idTagInfo`. Whether an identifier is valid depends on the system's authorization policy. | [handlers.go:701](../go/internal/ocpp/handlers.go#L701), [handlers.go:934](../go/internal/ocpp/handlers.go#L934) | `TestStartStopTransactionTracksSession` covers accepted start; no rejected tag test for this policy | Response shape present; accept-all policy; negative certification scenarios unavailable | No distinction between blocked, expired and invalid identifiers. Charge-point transport authentication/adoption does not determine the EV's authorization state. | High as a discriminator. Establish whether the station sends Authorize or StartTransaction at all. |
| StartTransaction | S §§4.8, 6.45–6.46; E §§3.17–3.18, 3.54; OCTT TC_003_CSMS, TC_037_1_CSMS | Start names a positive outlet. Return transaction ID and authorization. Positive unique transaction IDs are recommended. Handle follow-on transaction ID -1 after missing start confirmation. | [handlers.go:908](../go/internal/ocpp/handlers.go#L908), [handlers.go:892](../go/internal/ocpp/handlers.go#L892) | `TestInterleavedTransactionsOnTwoOutletsBothClose`, `TestOCPP16TransactionIDsDoNotRepeatAfterRestart` | Positive outlet path present. Permissive correction of invalid connector 0 is an interop risk on a split station. | No duplicate-start/lost-confirmation or zero-connector rejection test at JSON boundary. Handler falls back to outlet 1 if it cannot identify a sole outlet. Internal charging flag at start is an inference. | High if a Start arrives on connector 0 or with unexpected ID. Replay legal dual starts first and compare flags with actual metering. |
| StopTransaction | S §§4.10, 6.49–6.50; E §3.18; JE §§2.1, 2.6; OCTT TC_005_1_CSMS, TC_039_CSMS | Stop names the transaction ID. Confirmation may omit `idTagInfo`. `reason` is optional. Respond to ID -1 following lost start confirmation. | [handlers.go:945](../go/internal/ocpp/handlers.go#L945) | `TestInterleavedTransactionsOnTwoOutletsBothClose`, `TestOCPP16StopForAnotherTransactionKeepsTheRunningOne` | ACK and outlet routing present; offline/schema coverage gap | ACK for unknown ID keeps other sessions intact. No explicit ID -1 test against the updated JSON schema with both outlets active. | Medium after sessions begin. Exercise an interleaved stop and an uncorrelated legacy stop on a simulator. |
| RemoteStartTransaction | S §§5.11, 5.16.2, 6.33–6.34; E §§3.32, 3.41–3.42; OCTT TC_010_CSMS, TC_011_1_CSMS, TC_026_CSMS, TC_059_CSMS | If requested, send an idTag and optionally a positive connector. Any included profile is `TxProfile` without transactionId. Accepted means the station will attempt a start. Normal local start need not involve this request. | [control.go:151](../go/internal/ocpp/control.go#L151), [handlers.go:701](../go/internal/ocpp/handlers.go#L701); simulator [handlers16.go:48](../go/cmd/sim-ocpp/ocppcp/handlers16.go#L48) | `TestLifecycleActionsAreNoOps`; simulator can acknowledge only | Absent production CSMS operation, Core certification gap | No initiator or remote-result state machine in this path. Existing fake remote acceptance does not start a matching session. | Conditional. Separate a station awaiting remote authorization from an automatic or locally authorized start. |
| RemoteStopTransaction | S §§5.12, 6.35–6.36; E §3.33; OCTT TC_012_CSMS, TC_028_CSMS | Request addresses an ongoing transaction ID. A successful remote stop leads to StopTransaction. A current limit is an independent operation. | [control.go:1](../go/internal/ocpp/control.go#L1), [control.go:151](../go/internal/ocpp/control.go#L151); simulator [handlers16.go:52](../go/cmd/sim-ocpp/ocppcp/handlers16.go#L52) | `TestLifecycleActionsAreNoOps`, `TestPauseSendsZeroAmpLimit` | Absent production CSMS operation, Core certification gap | No emitted remote stop or transaction-ended assertion for a pause. | Low for a failure before any transaction began. Keep remote-stop semantics separate from zero-current control. |
| MeterValues | S §§4.7, 6.31–6.32, 7.20; E §§3.15–3.16; JE §2.1 | Connector 0 denotes the station meter, positive connectors denote outlets. Optional transactionId ties samples to the transaction. Defaults apply to omitted measurands and units. Confirm the request. | [handlers.go:821](../go/internal/ocpp/handlers.go#L821), [handlers.go:836](../go/internal/ocpp/handlers.go#L836); library `ocpp1.6/types/types.go:294` accepts both Celsius spellings | `TestMeterValuesStayOnTheirOutlet`, `TestDualChargerMeteringOnlyItsTotal`, `TestSingleSocketConnectorZeroMeterIsTheOutlet` | Required response present. Single-outlet connector-0 mapping is compatibility behavior. | No synchronized independent measurement. Raw/signed sample and alternate units are not demonstrated as FTW telemetry inputs. | High for separating accepted profiles from applied behavior. Compare station totals and per-outlet readings without double counting. |
| GetConfiguration | S §§5.8, 6.23–6.24, 9.1 and 9.4; OCTT TC_019_1/2_CSMS | No keys requests all settings. Specific keys return known configuration and can list unknown keys. Smart Charging values inform applicable units, stack and profile limits. | [capabilities.go:43](../go/internal/ocpp/capabilities.go#L43) | `TestCapabilityProbeRecordsSmartCharging`, `TestCapabilityProbeUnknownWhenKeyMissing` | Core request implemented as a single-feature probe; narrower than published certification cases | Probe reads `SupportedFeatureProfiles`, without reading phase/units, capacity of the profile store, or local/remote authorization behavior. | High. In a future simulator compare `ChargingScheduleAllowedChargingRateUnit`, `ChargeProfileMaxStackLevel`, `MaxChargingProfilesInstalled`, `AuthorizeRemoteTxRequests` and `ConnectionTimeOut`. |
| SetChargingProfile | S §§3.13.1–3.13.3, 5.16.1–5.16.4, 6.43–6.44, 7.8–7.10; E §§3.34, 3.53, 3.65–3.66; OCTT TC_056/057_CSMS and CP-side TC_082_CS | Connector-0 `TxDefaultProfile` supplies defaults to all outlets. A shared station ceiling is `ChargePointMaxProfile` on 0. Connector-specific defaults apply to the named outlet. Transaction-specific control needs `TxProfile` and matching ID. Stack, validity, kind, duration and schedule units govern application. Omitted numberPhases defaults to three, and using fewer phases does not rescale the transmitted limit under E §3.34. | [control.go:100](../go/internal/ocpp/control.go#L100), [control.go:263](../go/internal/ocpp/control.go#L263), [control.go:428](../go/internal/ocpp/control.go#L428), [boot_limit.go:166](../go/internal/ocpp/boot_limit.go#L166) | `TestOutletLimitGoesToItsConnector`, `TestRefusedOutletLimitIsNotRetried`, `TestChargingProfileIsRelativeSoItCannotBeReadAsNotYetStarted`, `TestPauseSendsZeroAmpLimit` | Supported Smart Charging subset. Same-stack two-outlet replacement concern. Relative persistent default and 0 A pause are implementation choices. | Acknowledgement-only fake. No composite, effective time intervals or per-outlet current. No demonstrated support for transaction-specific profiles or a shared station profile on this path. | Highest. Test purpose/kind/stack/ID and profile replacement before proposing a behavioral change. |
| ClearChargingProfile | S §§5.5, 6.13–6.14; E §§3.25–3.27; OCTT TC_067_CSMS | Optional ID takes precedence over other filters. Without ID, supplied filters combine. Empty selectors can clear the entire profile store. Inspect `Accepted` versus `Unknown`. | Production sender [control.go:428](../go/internal/ocpp/control.go#L428) only sends Set; simulator [handlers16.go:91](../go/cmd/sim-ocpp/ocppcp/handlers16.go#L91) | No FTW CSMS case. Simulator responds without deleting stored profiles. | Smart Charging diagnostic/certification coverage gap | Cannot attribute surviving zero, default or transaction-specific profile via existing FTW clear flow. | High for diagnosis. Test selective removal of a fixture-owned ID on the fake, preserving other constraints. |
| GetCompositeSchedule | S §§3.13.3, 5.7, 6.21–6.22; E §§3.28–3.30, 3.57; OCTT TC_066_CSMS | Request a connector and duration, optionally with a rate unit. For connector 0, expected flow is station-level. The resulting schedule may include local restrictions. A rejected or unsupported result carries no applied-limit evidence. | No production sender in [control.go](../go/internal/ocpp/control.go); simulator [handlers16.go:95](../go/cmd/sim-ocpp/ocppcp/handlers16.go#L95) returns rejected | No FTW CSMS composite test | Smart Charging diagnostic/certification coverage gap | Cannot tell accepted profile from selected schedule. Schedule also cannot prove current or identify a proprietary constraint's origin. | Highest for diagnosis. Compare both connector schedules before and after each profile on the fake, then correlate with measurements where evidence is separately approved. |

## Prioritized interpretation

The assignment records connectors 0, 1 and 2, repeated Preparing and
Available on connector 1, an accepted 15.94 A request and intermittent
zero requests. The failed start persisted after a reboot, removal of
the aggregate entry, faster metering, a different car and unplugging
the other outlet. These are reported observations without a raw OCPP
trace or independently measured current in this study.

1. **Check same-purpose, same-stack replacement on two outlets.** Both
   outlet defaults use stack 1 and distinct IDs (2 and 3). S §3.13.2
   describes same-purpose/stack replacement at charge-point scope,
   while §3.13.1 explicitly scopes override of a connector-0 default to
   the named outlet. The current simulator's sequence and FTW's tests
   only establish emitted IDs and acceptance. A peer applying
   station-wide replacement could accept both writes while retaining
   only the last stack-1 default, potentially exposing an older zero
   or other default on the first outlet. Treat firmware behavior and
   the exact interaction between the two provisions as an evidence
   gap. Test both replacement interpretations before proposing an
   interoperability fix. Removing the aggregate loadpoint suppresses
   future aggregate orders but does not itself clear stored profiles.
2. **Trace the lifetime of a zero-current profile and the start
   transaction independently.** FTW clamps a below-minimum request to
   zero and can also send a managed boot limit. Its relative default has
   no explicit expiration and begins at period offset zero. Absence of
   validity dates is allowed by the profile model. A default is not
   an instruction to start. An active `TxProfile` takes precedence
   over the default. Neither a successful 15.94 A request nor a
   locally inferred charging flag establishes energy flow. Test zero
   then nonzero on each connector with no transaction, an active
   transaction, and a competing transaction-specific profile. Compare
   accepted response, composite schedule and actual sample as separate
   assertions. Trace planner offer, boot-limit origin and command order
   separately from protocol status. A planner-selected zero does not
   by itself violate OCPP. Shorter MeterValues timing and earlier
   equipment swaps do not establish profile precedence.
3. **Reproduce the accepted-registration reconnect deviation.** An
   adopted 1.6 station with no fresh boot on the replacement socket
   can be sent `TriggerMessage(BootNotification)`. A station that
   has already had an accepted boot and merely reconnects is the
   restricted E §3.40 case. This is independently actionable as a
   protocol regression test. It explains the reported behavior only
   if such a reconnect and a resulting state change precede the
   failed start.
4. **Distinguish local authorization from a missing remote-start
   workflow.** A synthetic local plug-and-authorize run should produce
   a positive connector StartTransaction before testing a
   remote-authorized run. Preparing followed by Available is
   compatible with a session that never starts or times out. It does
   not identify a missing RemoteStart requirement in a local
   workflow. RemoteStart and RemoteStop are separately assessable
   Core certification gaps.

## Minimal protocol tests for the next approved phase

Reuse the OCPP-J 1.6 Go peer, FTW's `startServer` / `connectCharger`
test helpers and the simulated charge point under `go/cmd/sim-ocpp`.
Add an independent profile store as the oracle, with selectable
replacement scope where the two-outlet behavior is being investigated.
The existing fake's unconditional response is insufficient for this
oracle. Reuse OCA schemas for request and confirmation bodies and J
for the array envelope. Generate synthetic ids and timestamps. Keep all
tests on loopback with no household endpoint.

1. Cold boot, then report station Available and a different status for
   each outlet. Replay one local start on each connector and stop them
   in opposite order. Record envelope IDs, outlet IDs, idTag policy
   outcomes and transaction IDs. Add positive-clock MeterValues, a
   connector-0 station total and an ID -1 follow-up after simulated
   lost start confirmation. Assert independent outlet and station
   totals.
2. On registered reconnect without a boot, verify the expected
   trigger restriction. Test known replies, malformed or unsupported
   operation errors, stale or mismatched correlation, and the
   difference between an operation rejection and CALLERROR. Keep
   transport faults separate from valid operation replies.
3. Send profiles in both outlet orders. Check effective schedules on 1
   and 2, plus station aggregate, for a connector-0 default, separate
   defaults, a boot zero followed by a positive limit, and an active
   `TxProfile`. Vary stack level, duration and units in the oracle.
   Verify that clearing one fixture-owned profile does not clear
   unrelated caps. Use accepted/rejected/unsupported schedule
   responses to distinguish missing capability from measured behavior.
4. Compare a local start and a remote-authorized start on the peer,
   respecting `AuthorizeRemoteTxRequests`. Verify when
   `StartTransaction` arrives. If a separate remote stop is studied,
   use its matching transaction ID and observe the subsequent stop.
   Keep zero-current pausing as its own test.

## Verification performed in the study

- Go 1.26.0 on Windows: `go test ./internal/ocpp/... -count=1`,
  `go test github.com/lorenzodonini/ocpp-go/ocppj -count=1` and
  `go vet ./internal/ocpp/...` passed. The repository diff whitespace
  check passed. The full `make verify` command could not start because
  this environment lacks `make`.
- Reviewed the exact upstream diff and the official OCA documents and
  schemas. No new protocol tests, production code, device commands,
  private traces, or physical validation were included. The report
  stops here for review.

## Follow-up — simulated profile replacement and baseline reconnect

The [OCPP 1.6J reproductions](../go/internal/ocpp/conformance_study_test.go)
use the existing FTW central-system server and `ocpp-go` charge-point
peer over a loopback WebSocket. The peer implements a deliberately
limited profile store for constant relative ampere defaults. FTW's
normal command path sends each profile, and the test harness reads the
peer's result using `GetCompositeSchedule` over the same connection.
This does not add a production composite-schedule feature. Neither
model establishes which behavior the CC2 firmware implements.

Each run seeds a connector-0 zero default, sends 16 A to the first
outlet and 10 A to the second, then updates the first outlet to 12 A.
Both connector orders are exercised. All profile writes receive
`Accepted`.

| Replacement scope in the simulated peer | Limits after both stack-1 profiles, first/second | Limits after updating the first outlet, first/second |
|---|---|---|
| Per connector | 16 A / 10 A | 12 A / 10 A |
| Across the station | 0 A / 10 A | 12 A / 0 A |

The station-scope model reproduces an accepted offer disappearing from
one outlet after a write to the other, exposing the earlier zero
default. The connector-scope model preserves both offers. The order
reversal makes the distinguishing observation independent of a
particular outlet. Confirming the same mechanism on a CC2 would
require time-aligned requests, per-outlet composite schedules and
measured current. The simulator contains no active transaction,
external balancing, or physical current model.

The reconnect reproducer records an explicit `Accepted`
`BootNotification.conf`, closes only the WebSocket, and reconnects
the same logical charge point without sending a second boot. It
observes FTW send `TriggerMessage(BootNotification)`, reproducing
the behavior identified against errata §3.40. The test passes when
the deviation is reproduced. A subsequent production correction
should invert that assertion. No registration or profile control
logic was changed.

The targeted tests passed 20 consecutive invocations. The full OCPP
package suite and targeted Go vet passed using a workspace-local
Go build cache after the shared cache returned an access error.
No Home Assistant add-on or physical charge point was started.

## Fix — OCPP 1.6J reconnect after accepted registration

The CSMS now remembers that it accepted an OCPP 1.6J boot for a charge
point for the lifetime of the running Core process. That registration
blocks the identity probe across WebSocket reconnects in accordance
with general errata §3.40. Current hardware identity still requires a
voluntary BootNotification on the replacement socket. The fix neither
carries that hardware identity over from the old socket nor persists
the accepted registration across a Core restart. A station that has
not yet registered can still be probed. The OCPP 2.0.1 probe remains
on its existing path.

The updated wire regression verifies the accepted initial boot, absence
of a pending probe and absence of a trigger after reconnect, then
verifies that a voluntary boot on the replacement socket restores
current identity. With the new test retained and the original
production sources supplied through a Go overlay, the test failed
with an unexpected BootNotification trigger. With the fix, the
targeted tests passed 20 repetitions, including the OCPP 2.0.1
reconnect and the initial identity-probe cases. The full
`go test ./internal/ocpp/... -count=1` and
`go vet ./internal/ocpp/...` passed. No add-on, production controller
or physical charger was started. Profile arbitration remains a
separate investigation.

## Follow-up — distinct stack levels for the two outlets

The [distinct-stack wire test](../go/internal/ocpp/conformance_study_test.go)
retains profile IDs 2 and 3 and sets stack levels 1 and 2 for
connectors 1 and 2, respectively. It passes those targets through
FTW's existing OCPP 1.6J encoder and reply handling. The stack
override exists only in the test. The normal control path still
uses stack level 1 for both outlets.

The peer starts with the same connector-0, stack-0 zero default as
the same-stack test. In both send orders and with both replacement
scopes (connector-wide and station-wide), the peer acknowledged
every profile. The two connector composites were checked over
OCPP after each write. Values below are given in send order.

| Step | First outlet | Second outlet |
|---|---:|---:|
| Initial defaults | 0 A | 0 A |
| Write first outlet | 16 A | 0 A |
| Write second outlet | 16 A | 10 A |
| Update first outlet | 12 A | 10 A |
| Update second outlet | 12 A | 8 A |

Distinct stack levels avoided displacement in the simulated
station-wide replacement model. The same-stack control still
reproduces displacement. This validates the proposed separation
against both simulated replacement models. CC2's firmware behavior
and ability to accept stack level 2 remain unverified. In particular,
a live design would need evidence for the charger's supported stack
levels, profile capacity and effective schedules on both connectors.

Both targeted tests passed 20 repetitions, the full OCPP package
suite passed, and targeted Go vet passed. No HA add-on, production
controller or physical charge point was started.

## Implementation — stack selection from charger capability

FTW now requests `ChargeProfileMaxStackLevel` alongside
`SupportedFeatureProfiles` on OCPP 1.6J (edition 2 §9.4.1).
A numeric maximum of at least 2 enables stack 2 for connector 2.
Connector 1 stays on stack 1. Profile IDs stay 2 and 3, so a new
order replaces the previous profile ID for the same outlet.
The capability belongs to the current connection and is requested
again on reconnect. Both outlets use the existing stack-1 behavior
while the probe is pending or when support is missing, malformed
or below 2. That fallback still allows displacement in the simulated
station-wide replacement model. A rejected profile remains an error.
FTW does not automatically retry on another stack or clear other
profiles. OCPP 2.0.1 and the station-wide profile keep their existing
stack selection.

The updated loopback test drives the normal FTW command path after
the simulated charge point reports its capability. Both outlet
orders preserve both profiles with reported maximum 2, for both
replacement scopes. At maximum 1 the peer refuses any stack over 1
and the test verifies that FTW sends only stack 1 and preserves the
existing outcome for each replacement scope. Missing and malformed
capability values follow the same fallback. A separate reconnect
test switches from reported support to an answer without the limit
and verifies the old capability is discarded. The simulator does not
establish which capability the physical CC2 reports or whether it
implements the modeled profile replacement rules.

The targeted profile and reconnect tests passed 20 repetitions.
`go test ./internal/ocpp/... -count=1`, targeted `go vet` and Git
whitespace checks passed. No HA add-on or physical charge point was
started.

## Implementation — on-demand GetCompositeSchedule

FTW's local diagnostic endpoint now requests a 60-second ampere
schedule for OCPP 1.6J connector 1 or 2. It returns the charger
confirmation separately from the most recent explicit outlet
profile recorded as accepted on the same socket before the
query. A normal rejected confirmation is retained. The API does
not infer applied current or change charging control. See the
[API instructions](ocpp.md#read-an-outlets-reported-schedule).

The existing loopback simulator now invokes the production read
path. It checks both outlet orders and both stack-replacement
models, including a deliberate divergence where an accepted
nonzero profile is displaced and the charger reports the old 0 A
default. The test also checks a normal rejected schedule before
the fixture has profiles. An HTTP test verifies routing and
keeps the accepted command distinct from the OCPP verdict.
The focused profile and composite tests passed 20 repetitions
on Windows. The wider Windows build cannot compile the project's
existing Linux-specific native-update code. This branch's Linux
workflow runs the repository checks without starting the add-on.
No physical charger, Home Assistant add-on or live controller
was operated by these tests.

The first Linux run reached the full Go suite and found a diagnostic
catalogue classification failure for the initial GET route. The route
now uses local POST for an explicit charger query and stays out of
the routine diagnostic GET catalogue. It still only reads the charger.

The [corrected Linux run](https://github.com/Heddan76/ftw/actions/runs/48615103510)
passed `make verify` for `98494ac706447f91b3eb75e34593b424ef0ee40c`,
including the Core and protocol test suites, repository checks,
Go vet and the Core build. The Windows OCPP package tests and
targeted vet also passed.
