# OCPP 1.6J watchdog investigation

The reported incident on diagnostic v0.188.1-beta.1 started with an accepted 0 A profile for connector 1 at 15:29:53. At 15:29:55 the 60 s watchdog marked both outlets offline and default handling returned “driver not found”. Commands resumed at 15:30:25. The next offline/recovery pair was at 15:31:25 and 15:31:55. These application events establish the order, but there is no wire trace to establish whether the same socket remained connected, whether MeterValues stopped or arrived late, or whether the charger enforced the accepted profile. The 90 s recurrence and earlier rejected boot trigger do not establish the Heartbeat interval or a causal link.

## Protocol and FTW behavior

| Signal | Evidence and applicable OCPP 1.6 rules |
| --- | --- |
| WebSocket | OCPP 1.6 JSON specification (2015-10-08), §5.3. Ping/Pong monitors transport and may replace most OCPP Heartbeats. The specification still recommends a real Heartbeat at least daily for clock synchronization. FTW tracks the socket separately from its application watchdog. |
| Heartbeat | OCPP 1.6 edition 2 (2017-09-28), §4.6. A station call gets the server time. FTW updates station health for its telemetry names. Its existing inference of 0 W for an Available outlet uses the outlet status. A Heartbeat has no power reading and does not advance the Preparing outlet's measurement timestamp. |
| Outlet and transaction | Edition 2 §§4.8–4.10. StartTransaction and StopTransaction define the session lifecycle. StatusNotification reports station or connector state, including Preparing. A plugged-in connector can report Preparing without an active transaction. |
| MeterValues | Edition 2 §§3.16.1–3.16.2 and §4.7, with April 2025 errata entries for §§3.15–3.16. Session-relative samples and clock-aligned samples have distinct configuration. Nonzero configured intervals govern periodic reporting. Clock-aligned values can be reported independently of a transaction. The transaction ID can be absent, and connector 0 identifies station-level metering. There is no unconditional requirement to send per-outlet MeterValues while idle. |
| SetChargingProfile | Edition 2 §5.16 and JSON §4.2. A correlated CALLRESULT acknowledges the request and carries the charger verdict. Acceptance records the profile decision. It supplies neither a power measurement nor the resulting schedule. |
| On-demand reads | Edition 2 §5.17 and April 2025 errata §3.46. A station implementing the optional Remote Trigger feature may accept TriggerMessage with requestedMessage=MeterValues and a connector selection. Look for the subsequent MeterValues and check its timestamp and configured measurands. Edition 2 §5.7 GetCompositeSchedule asks for the effective schedule as calculated by the station. It returns scheduling data. |

Sources: [Open Charge Alliance OCPP 1.6 specification, JSON specification and errata](https://openchargealliance.org/my-oca/ocpp/).

## Reproduction and change

The WebSocket simulator exercised single- and dual-outlet stations. Both versions of the test entered Preparing with no transaction. A sample for connector 1 was followed by an explicit watchdog scan with a forced elapsed window. The socket stayed up and the charger accepted a pause command. The reply did not move the watchdog's telemetry clock or change the power timestamp. Heartbeat restored station health without moving the Preparing measurement timestamp. Connector 2 stayed at its own unmetered reading, accepted its own profile, and did not publish an hour-old MeterValues sample as current power. The test then started a transaction, paused and resumed, checked rejection, disconnected the socket, verified command failure, and reconnected. This reproduces the distinction between watchdog expiry and socket loss without relying on a wall-clock 60/90-second cadence.

The default routing error is independent of the profile: the watchdog calls SendDriverDefault, which previously sent every name through the Lua registry. The API now delegates approved built-in OCPP names to the existing OCPP DefaultMode. That policy retains the last granted limit and requires no socket write. Registered Lua names retain priority. The routing test covers both outlet names.

FTW's telemetry watchdog also gates whether retained readings enter aggregate EV load calculations. Refreshing its health on a profile reply could restore held watts to those calculations even though their measurement timestamp did not change. The change therefore records the profile reply as optional diagnostics and preserves the watchdog and existing power handling. The implementation uses OCPP message semantics and introduces no vendor-specific branch. The physical cause of the repeating interval remains open.

## Upstream comparison

Fork base checked: d5b56c91d9e3039a10de49e187120ab1ae222f39. Upstream srcfl/ftw master checked: 4ab79ff935ca3d5d548aef2ddfa9232276bb1c3f. Upstream 9c81344bebe23685a6d04b9baf19d5f108b8a678 adjusts synchronization in a stalled-boot test. Upstream 4ab79ff935ca3d5d548aef2ddfa9232276bb1c3f adjusts minimum loadpoint amp/phase behavior. Neither covers default routing or the diagnostic messages. The fix and simulator regression can be reviewed independently of the fork's existing composite-schedule support.

## Hardware review procedure

1. Use an isolated copy with only one active controller for the station. Record the identity of the package, its architecture and digest, and the site's configured watchdog interval. Keep the existing 35 A diagnostic configuration and site protection settings.
2. On the diagnostic Core process set FTW_OCPP_WATCHDOG_TRACE=1 before launching, then capture local logs for a short observation window. This logs Heartbeat timestamps, MeterValues connector/transaction-presence/entry-count metadata, and the profile reply outcome when the callback completes. Use the existing connection, status, profile and watchdog events for correlation. The added trace omits raw messages, meter values, transaction IDs and credentials. Use one test station so anonymous station-level entries can be correlated. Remove the environment setting after capture.
3. Observe Available, then Preparing with a connected car, then a short controlled charge with pause/resume. Note the times of the last MeterValues and Heartbeat, profile acceptance, socket close/reconnect, any watchdog transition and the corresponding default dispatch. Compare both outlets. If transport frames are needed to distinguish a quiet session from a disconnect, collect only timestamps and frame types in the isolated lab.
4. While the station is connected, use an authenticated local FTW API session to send these two requests sequentially. Replace CHARGER_ID with the URL-encoded OCPP station ID, without the outlet suffix. Requests ask for 60 seconds in amperes.

```http
POST /api/ocpp/chargers/CHARGER_ID/composite-schedule?connector=1
POST /api/ocpp/chargers/CHARGER_ID/composite-schedule?connector=2
```

Compare accepted_profile (FTW's latest accepted outlet profile when available) with reported (charger verdict and returned schedule) and with the time of the independently observed meter reading. Save the reply or HTTP status for each outlet. A busy diagnostic request can return 409. Query again after it completes.

## Verification

Code commit: 9b6a9dc64df4c6f0314520785f6d52b025cceff8. Local Windows run passed: go test -count=1 ./internal/ocpp/... ./internal/telemetry (OCPP, chargersocket and telemetry packages). The simulator also passed with FTW_OCPP_WATCHDOG_TRACE=1, emitting the expected Heartbeat, profile reply and per-connector MeterValues metadata.

The Linux run passed the targeted OCPP suite and make verify (including the API package, vet and build). It built ftw-linux-amd64.tar.gz and ftw-linux-arm64.tar.gz as isolated v0.188.1-beta.1 diagnostics and validated each archive checksum, version, architecture and state schema. The ZIP artifact SHA-256 is 035ff86dab625b3d630b6b7bc9979a9193221825945889781ffa3a72b7f46ada. [Linux CI](https://github.com/Heddan76/ftw/actions/runs/48805193177) · [Diagnostic packages](https://github.com/Heddan76/ftw/actions/runs/48805193177/artifacts/16531824060)

Hardware verification remains for review.
