# OCPP 1.6J interoperability study — Codex assignment

This is the current approved task, superseding configuration import and full diagnostic installation work. Goal: resolve CTEK CC2 interoperability through standard-compliant FTW behavior, not vendor-specific workarounds. Baseline v0.186.0-beta.1; compare current upstream changes before proposing fixes.

## Sources
Obtain official Open Charge Alliance OCPP 1.6 specification, JSON schemas, applicable errata and certification test cases from https://openchargealliance.org/download-ocpp/ and https://openchargealliance.org/certificationocpp/certification-ocpp-1-6/. Record exact document versions and section references. Do not invent normative requirements or redistribute restricted documents. If unavailable, report the gap.

## Study only
Review existing FTW OCPP implementation and tests, including merged upstream PR #2223. Compare relevant CSMS-side behavior against normative requirements, distinguishing mandatory Core behavior, conditional requirements, optional feature profiles, and implementation choices. Cover JSON framing, correlation, errors, BootNotification, Heartbeat, StatusNotification, Authorize, StartTransaction, StopTransaction, RemoteStartTransaction, RemoteStopTransaction, MeterValues, GetConfiguration, SetChargingProfile, ClearChargingProfile and GetCompositeSchedule. Focus on connector 0 vs 1/2, transaction lifecycle, authorization, profile purpose/kind/stack/ID, schedule units and validity, accepted vs applied profiles, and zero-current pauses. Absence of optional functionality is not itself noncompliance. Do not assume remote start is required or accepted profiles imply actual charging.

Observed symptoms: CTEK OCPP 1.6J reports connectors 0,1,2. Connector 1 alternates Preparing and Available without Charging; FTW logs accepted 15.94 A limits and sometimes zero limits. Removing aggregate connector entry, reboot, shorter MeterValues interval, other car and unplugging other EV did not resolve issue. Root cause unverified. Distinguish protocol findings from planner behavior and hardware hypotheses.

Deliver docs/ocpp-conformance-result.md with evidence matrix: operation, normative reference, applicable requirement, source file/line, existing test, classification, evidence gap, relevance and proposed next step. Prioritize concrete deviations likely to explain symptoms. Identify minimal reproducible protocol tests and existing libraries/tests to reuse. No code changes in this phase. No full certification claim.

Out of scope: configuration import, Ferroamp integration, battery, Cloud, Nova, app, history, new energy control, deployment. User reports independent installed electrical protections; do not modify or bypass them. No live commands or physical tests in this phase. No secrets or private logs in public repo. Commit report to ctek-diagnostics and stop for review.
