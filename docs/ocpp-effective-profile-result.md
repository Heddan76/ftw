# OCPP effective profile investigation

## Physical evidence and limits

On 11 December 2026 a CTEK CC2 on firmware r4.11.10-0-g87e99e15e stayed online with the liveness build. Only outlets 1 and 2 were configured, with a 35 A main fuse and an e-Golf connected to outlet 1. Outlet 2 reported Available. With a 4140 W minimum and 5000 W maximum, the Charge now request led to accepted 7.24 A replies on outlet 1 every two seconds from 17:20:54 through at least 17:40:08. The supplied material shows no StartTransaction or MeterValues. Nanogrid showed Connected and reported zero assigned and measured current. The authenticated HA ingress request for connector 1 returned Core's previous generic 502 text, with no corresponding result in the supplied logs. The 502 does not distinguish station refusal from a response processing or transport failure. A physical pause was requested separately and remains unconfirmed in this record.

The reported precision is a protocol deviation. The accepted replies and the lack of transaction evidence do not identify the cause of the physical non-start. Repeated replacement, station balancing policy, a retained profile and authorization state remain separate hypotheses. Ferroamp's NAK is outside this investigation.

## Wire encoding and OCPP rules

| Field | FTW OCPP 1.6J behavior for explicit outlets |
| --- | --- |
| Operation and scope | SetChargingProfile, connector 1 or 2, purpose TxDefaultProfile, kind Relative. No transactionId, recurrence, validFrom or validTo is set. |
| Identity and stack | Outlet 1 uses ID 2, stack 1. Outlet 2 uses ID 3, stack 2 if reported ChargeProfileMaxStackLevel supports it, otherwise stack 1. The separate whole-station compatibility path uses TxDefaultProfile ID 1, stack 0 on connector 0 and may retry connector 1 after rejection. It does not install a ChargePointMaxProfile. |
| Schedule | Amperes per phase, one period at startPeriod 0, with startSchedule and duration omitted. numberPhases is 1 only when the command pins one phase. Otherwise it is omitted and OCPP's default applies when a phase count is needed. There is no minChargingRate. |
| Precision | The old encoding could send 7.24 A. Edition 2 §7.14 allows one fractional digit for period limit. FTW now encodes 7.2 A for this example and stores the transmitted value as the accepted limit when the charger confirms it. Rounding is downward so the controller's ceiling is respected. This change is scoped to OCPP 1.6. |

Edition 2 §§7.8–7.10 and 7.12–7.14 define those fields. Errata §§3.67, 3.69–3.71 clarify purposes, per-phase amperes, and the first period. §§3.13.1–3.13.3 and 5.16.4 permit installing a TxDefaultProfile in advance of a transaction. The charger determines the anchor of a Relative profile, such as transaction start. A schedule with one period and no end does not require Core to send it again for each two-second tick. Under §5.16.4 repeated use of the same ID or purpose/stack replaces the profile and causes reevaluation. Replacement is expected protocol behavior and the supplied data does not show whether this firmware has a timing issue under repetition. No cadence change was made.

For active constraints, §§3.13.1–3.13.3 combine the eligible TxProfile or TxDefaultProfile with the station-wide ChargePointMaxProfile and explain the stack precedence. A station-wide maximum is shared across connectors. The composition may yield zero even after accepting a positive default on one connector. The previous dual-outlet simulator covered both replacement interpretations with and without reported support for stack 2. That simulator does not establish the CC2's installed profiles. Errata §3.37 requires persistence across reboot or power cycle, and §3.26 defines the matching of ClearChargingProfile filters. A reboot or a new backend is therefore insufficient evidence of an empty profile store. No profiles were cleared or protections changed.

Edition 2 §§3.5, 4.1, 4.2, 4.8 and 4.9 distinguish local authorization, accepted registration, connector status and a station-originated transaction. A positive default governs charging once the station initiates an authorized transaction. §5.11 RemoteStartTransaction has separate authorization rules and §§5.16.1–5.16.3 and errata §§3.41–3.42 describe transaction profiles. FTW did not add RemoteStartTransaction or reset a session. Registration accepted earlier on the same Core process survives a socket reconnect. Current hardware identity can still be unknown, and a rejected boot trigger does not establish registration status. Errata §3.35 addresses a rejected BootNotification trigger after acceptance. [OCPP 1.6 edition 2, OCPP-J 1.6 and April 2025 errata](https://openchargealliance.org/my-oca/ocpp/)

## Composite schedule diagnostics

The authenticated local route validates connector 1 or 2, requires an online adopted OCPP 1.6 charger, snapshots FTW's last accepted outlet profile and queues a GetCompositeSchedule on the current WebSocket for 60 seconds in amperes. An accepted response requires the requested connector, schedule start and schedule. A valid Rejected response is returned as a station verdict alongside FTW's accepted profile. Edition 2 §5.7 and §§6.21–6.22, with errata §§3.27–3.30 and 3.51, make this a point-in-time schedule from receipt to receipt plus duration. It reflects active schedules and may include local constraints. It does not measure power or determine the reason for an authorization failure.

| HTTP result | Meaning |
| --- | --- |
| 200 | Reported Accepted or Rejected. Compare reported with accepted_profile, when available. |
| 404 unavailable | No eligible online OCPP 1.6 station at submission. |
| 409 busy | Another diagnostic still owns the SDK request. |
| 502 call_error | A correlated OCPP-J CALLERROR, including NotSupported. The JSON ocpp_code is allow-listed. |
| 502 invalid_response | Parsed confirmation missing required diagnostic fields or a malformed reply that can be correlated with the pending request on its socket. |
| 502 transport_error | Send or SDK failure without a usable wire result. |
| 503 disconnected | The socket closed or was replaced during the diagnostic. |
| 504 timeout | No usable result before the request deadline. A frame whose envelope cannot be correlated can still lead to this outcome. |
| 408 canceled | Caller context canceled. A disconnected HTTP caller may be unable to receive it. |

An invalid but identifiable response is surfaced while the SDK still owns that request. The slot stays busy until the SDK completes, times out or disconnects. The SDK has its own pending-request timeout beyond Core's 10 s wait and serializes requests per station socket. No diagnostic bypasses the request queue. OCPP-J §§4.2.1–4.2.3 distinguish the call, result and error used for classification.

The existing FTW_OCPP_WATCHDOG_TRACE=1 setting also enables bounded-field logs for profile construction, its verdict and the composite request and result. These additions omit raw messages, peer error descriptions, IDs of wire messages, authorization identifiers and ingress secrets. Core's OCPP 1.6 Authorize and StartTransaction log lines also omit idTag. A request log records submission or construction. An accepted result, rather than that log alone, establishes the station answered.

## Staged hardware validation

1. Confirm the previous pause on the charger before trying another candidate. Verify the diagnostic artifact checksum, use a single controller and leave the 35 A configuration and current protection in force. Capture the effective firmware and whether Core saw an accepted boot. Use a short opt-in trace window with only the test station.
2. With the car connected and before any positive offer, make sequential authenticated local POST requests to /api/ocpp/chargers/CTEK/composite-schedule?connector=1 and the same path with connector=2. Record HTTP status, JSON outcome, accepted profile and schedule when present. Repeat during one bounded Charge now offer from the normal loadpoint flow with qualified grid and phase telemetry, then pause via the same normal controls. Correlate timestamps, connector status and the loadpoint command reason with local authorization outcome, transaction start, assigned current and measured phase currents. Retain the full time ordering and redact identity and access secrets. This test remains pending.
3. Read back the station's feature and limit configuration without writes. FTW's existing §5.8 GetConfiguration probe requests SupportedFeatureProfiles and ChargeProfileMaxStackLevel. A read-only station service or known-working backend can also read §§9.4.2–9.4.5 rate units, maximum periods, optional phase switching and installed profile capacity, and authorization policy under §9.1. OCPP 1.6 has no generic installed-profile enumeration. Obtain retained profiles and station/local allocator limits from vendor diagnostics if available. A connector-0 composite schedule from a supported diagnostic backend can help characterize the shared constraint (§5.7). Core's existing endpoint deliberately addresses only outlets 1 and 2.
4. Ask for vendor-side rejection or wait reasons and local authorization decisions with credentials redacted, or compare with a known successful capture using the same vehicle, connector, firmware, authorization mode and safe site limits. A comparison backend must operate alone. Compare first positive offer, exact profile fields, repetition cadence, station-side effective selection, Nanogrid assigned current and transaction initiation. The simulator separates protocol cases and cannot establish how the firmware interprets them.

## Baselines and validation

Task baseline 51b7a3c89432879ee2af063874b8ae48bf27dc60. The prior [conformance](ocpp-conformance-result.md), [watchdog](ocpp-watchdog-result.md) and [liveness](ocpp-liveness-result.md) results explain the unchanged split outlet model and station health behavior. Current upstream checked at srcfl/ftw master 4ab79ff935ca3d5d548aef2ddfa9232276bb1c3f. The phase-minimum adjustment at that commit is adjacent to allocation. The stalled callback test sync at 9c81344bebe23685a6d04b9baf19d5f108b8a678 is test-only. Upstream has neither the fork's composite endpoint nor the one-decimal outbound OCPP 1.6 limit.

Implementation commits 1a7f1ee9812dd25effaa3c97b034bdd437cdc56d, b2697bc7cb170042815c1321df410ed948cbc5cf and ef0076ea20f6920d5867c4f97e876b7bbef6fdc0. The simulator covers the encoded repeated profile in Preparing, rejection, NotSupported CALLERROR without peer text, invalid semantic and wire responses, timeout, busy, and disconnect. Existing tests cover dual-outlet independent schedules, transaction continuity and reconnect. The API tests cover the sanitized HTTP distinctions.

Linux GitHub Actions passed the targeted OCPP suite and make verify on ef0076ea20f6920d5867c4f97e876b7bbef6fdc0, including the API suite. The workflow built isolated v0.188.1-beta.1 packages for amd64 and arm64 and validated each archive's SHA-256, version, architecture and state schema. The ZIP artifact SHA-256 is 95660ab012252cdc07494bb32241aa6dd1bdabe7b9a265e33dd1e838d4e88150. [Linux CI](https://github.com/Heddan76/ftw/actions/runs/48829057215) · [Diagnostic packages](https://github.com/Heddan76/ftw/actions/runs/48829057215/artifacts/16546988873)

No local Windows OCPP tests, firewall changes, live deployment or physical charge or pause actions were performed for this task.
