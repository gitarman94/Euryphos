# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-16  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

## Source of truth

- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): requirements, decisions, priorities, dependencies and active work.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact TLS/SSH policy, source inventory, exception register and PQC gates.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): DRAFT; not authorized for owner or production execution.
- GitHub issues own acceptance criteria; PRs and commits contain implementation history. Do not duplicate CI logs here.

## Immediate priority — functional installer

**Continue implementation on [Server PR #192](https://github.com/gitarman94/Euryphos/pull/192).** Deliver a repeatable clean install for the supported single-host profile:
- Euryphos Master.
- Local embedded SQLite.
- Mandatory co-located NATS.
- NATS configuration and fingerprint-confirmed mTLS activation.
- Master mTLS activation and readiness.
- First administrator enabled only after all readiness checks pass.

Work order:
1. Trace the real public install entry point through Setup, the target installer and every invoked helper. Record the actual missing/incomplete stages.
2. Complete immutable/pinned source and binary acquisition with verification; OS dependencies; service identities and permissions; PKI; NATS runtime/configuration; Master configuration and SQLite; systemd/SELinux; activation; readiness and first-admin gating.
3. Make installation repeatable and recoverable: staged/atomic writes, fail-closed preflight, durable state, useful diagnostics, retry behavior and rollback.
4. Setup-over-SSH qualification is driven by `scripts/test-setup-first-install-over-ssh.sh` against a real local Setup process and strict OpenSSH 10.6p1 target. It explicitly approves the host fingerprint and verifies hybrid KEX/composite host and user signatures, the same-source commit pin and independently downloaded installer SHA-256. The Debian 13 identity path now has both parser-to-classifier unit coverage and a live Setup-status assertion for exact `debian` / `13` / `apt`; the parser fix pre-existed this iteration, while the first live blocker was malformed plan JSON in the harness, now constructed and checked with `jq`. The next live blocker was Setup's strict NATS configuration receipt decoder rejecting the helper's `websocket_authentication` field; Setup now requires mutual TLS for both broker and WSS receipt fields. A pre-existing first-install acceptance test fixture was updated to the stricter receipt contract. The test now drives Setup offline-root creation, target-held intermediate CSR, offline signing and chain installation, then Setup target-held NATS server, Master client and NATS auth-responder CSR/issuance. The initial CRL deadlock is corrected in source: the Setup first-install flow creates/reads CRL #1 during the verified `install-intermediate` operation, not through the ordinary `/api/pki/ensure-crl` route. CA chain installation precedes CRL creation/readback, and the trust-root marker is published only after the CRL has been read back successfully. This ordering lets an interrupted clean install resume while the root marker remains absent. Setup validates the helper receipt against the offline-signed intermediate, then independently reads protected PKI inventory over the same pinned SSH connection and requires exact metadata and byte-for-byte SHA-256 equality before recording success in its local journal. Existing current CRLs are read-only; stale/invalid state is not replaced. Existing-deployment refresh/revocation continue to require central Maintenance audit. Regression tests are added, but exact-head CI and full first-install qualification remain pending. Existing tests cover fingerprint rejection, NATS start failure/rollback, lost activation receipts, Master rollback failure, and pending-journal recovery. New integration fault-injection now kills the remote NATS and Master PKI helpers after durable journal creation, checks the pending journals, blocks an unauthorized NATS restart, and exercises Master systemd pre-start recovery. These tests simulate systemd restart recovery only—not an actual VM reboot. The environment remains a privileged Debian 13/systemd container, not SELinux-Enforcing full-host qualification; SSH loss during the install transaction, actual reboot, owner-workstation trust/reconnect, and full host qualification remain open.
5. Prove the clean install on a disposable full-system supported host with SELinux Enforcing and preserve redacted evidence.

**Do not pause source development for independent review, owner-workstation testing or native-host evidence.** Those are later review, authorization and qualification gates. Do not broaden this increment to remote SQL, separated/multiple NATS, HA, multi-node deployment, Windows or external Agent enrollment.

## Current repository state

- Server PR [#190](https://github.com/gitarman94/Euryphos/pull/190): draft/open; Setup/PQC source work.
- Server PR [#192](https://github.com/gitarman94/Euryphos/pull/192): draft/open; active installer implementation stream, stacked on #190.
- Server PR #192 branch `p0a-installer-serialization` is at head `d7f4d9be729bc7ab15e569c36255c35bb16c58cb` (draft/open, stacked on #190). The Debian 13 Setup status now has a live exact `debian` / `13` / `apt` assertion and parser-to-classifier regression; the initial malformed plan JSON is fixed. The first post-plan Setup-over-SSH attempt reached install and failed at NATS configuration because strict Setup decoding did not accept the helper's `websocket_authentication` receipt field; commit `6cd62d9e` models and strictly validates that field. Its first Go validation run then exposed a stale pre-existing fake receipt, updated at `15570540`. Commit `befe307c` replaces direct fixture seeding of the CA and service leaves with the Setup CA/CSR/issuance workflows; the clean-install initial-CRL sequence is now implemented inside the verified install-intermediate SSH operation with durable Setup journaling; exact-head tests remain pending. Commits `6f4c9d3` and `0452e9b` add NATS and Master helper-kill/durable-journal/systemd restart recovery injection. Exact-head CI for `0452e9b` has not yet completed; do not claim Setup-driven install, PKI activation, first-admin gating, or process-interruption qualification as passed until the exact-head production Setup-over-SSH job passes. Full VM/bare-metal SELinux-Enforcing qualification and an actual reboot remain open.
- Installer completion output now identifies the Master HTTPS endpoint as the Management Console only, identifies Agent transport as NATS WSS/TLS, limits a self-signed Master certificate to administrator-browser trust, and clearly states the clean install is not Ready before NATS/Master mTLS activation. `scripts/test-first-install-guard.sh` exercises the actual production output function and rejects HTTPS Agent/Setup labels or Master-certificate Agent trust guidance.
- Production-path Debian 13/systemd container integration passed on `dd33368`: the pinned-source `install` provisioned Master + SQLite + staged NATS; production PKI fixture setup, NATS configuration, wrong/right server fingerprint checks, actual broker systemd start and authorized mTLS publish/subscribe, Master activation with both exact fingerprints, HTTPS readiness transition, clean activation inspection and first-admin gating all passed. The integration log reports all four `[ci] PASS` assertions. This is a privileged systemd container, not full-VM/bare-metal/SELinux-Enforcing host acceptance.
- The activation implementation includes journal-bound, expiring, one-use `/run` permits for intentional NATS/Master systemd starts; Master permits also bind the exact protected enabled environment. The systemd pre-start hooks consume permits once; after reboot/interruption the volatile permit is absent and recovery restores or blocks the prior safe state. A short-lived `nats-auth` responder is used only for Setup health probes before the normal Master responder is active; its NATS JWT grants only the health-probe subject, checks the exact installed Master leaf/current CRL, and its signing/XKey material is wiped when it closes. The permanent Master responder retains its existing operational ACL. At `acb551c`, exact-head PR CI and live NATS integration passed, including NATS lost-receipt retry and Master activation replay rejection. Setup regressions cover the full 45-minute remote-install context, SSH closure and durable `needs_inspection` on cancellation, and target-side installer SHA-256 verification against the approved plan before execution. The production Debian 13/systemd container path passed the base installer and production-helper activation/readiness/first-admin sequence, but does not run complete Setup SSH orchestration. Source head `b20d963` adds build-time exact-source pinning for qualification Setup binaries; exact-head validation is pending. Full Debian 13 VM/bare-metal SELinux-Enforcing qualification, actual Setup-over-SSH end-to-end/failure-recovery, owner-workstation trust/reconnect and independent runbook review remain open; PRs remain draft.
- Agent PR [#86](https://github.com/gitarman94/Euryphos-Agent/pull/86) remains draft/open. Its strict DEC-086 scanner-tool license gate fails on 11 scanner-only dependencies; no policy exception is approved. This separate Agent issue does not displace Server installer work.

## Architecture and security invariants

| Area | Requirement / current boundary |
|---|---|
| Supported Server profile | Master + local SQLite + co-located mandatory NATS only. |
| Agent control plane | Outbound per-device NATS WSS/TLS on TCP 443. No Agent HTTPS fallback; Agent remains SSH-free. Remaining legacy compatibility retirement is #173. |
| Setup SSH | Server-to-server infrastructure installation/maintenance only. Hybrid KEX mlkem768x25519-sha256 and composite host/user signatures ssh-mldsa44-ed25519; classical-only peers fail closed. |
| TLS | TLS 1.3 and the endpoint-assigned standardized hybrid group on every Euryphos TLS leg, including private links. No downgrade or classical fallback. |
| Listener topology | Direct NATS WSS ingress on a dedicated IPv4/TCP 443. Master HTTPS and NATS can share port 443 only on distinct local IPv4 addresses. No default TLS-terminating reverse proxy. |
| Identity | Do not migrate live CA, device, NATS NKEY/JWT, XKey or persisted identity formats during Gate 0. Private keys remain on their destination host. |
| Data | Agent local state is encrypted. Server SQLite currently relies on filesystem/host protection; at-rest and backup encryption policy remains open. |

See the Cryptographic Transport Profile for exact algorithm and source-level detail. Do not infer FIPS or other certification from algorithms or CI.

## Dependency order after installer implementation

1. [#22](https://github.com/gitarman94/Euryphos/issues/22): full disposable Debian 13/systemd/SELinux-Enforcing Server install, mTLS readiness, recovery, interruption and reboot qualification.
2. [#53](https://github.com/gitarman94/Euryphos/issues/53): external Agent NATS-only WSS/TCP 443 enrollment, only after #22 passes.
3. [#183](https://github.com/gitarman94/Euryphos/issues/183): PQC Gate 0 remains open; Gate 1 blocked until Gate 0 evidence and decisions are complete.
4. [#173](https://github.com/gitarman94/Euryphos/issues/173): remove remaining Agent HTTP/config compatibility and obsolete Server device-mTLS routes/listeners after shared dependencies are removed.
5. [#107](https://github.com/gitarman94/Euryphos/issues/107): CRL freshness/session decisions and disposable-host lifecycle qualification.
6. [#171](https://github.com/gitarman94/Euryphos/issues/171): distributed/multi-NIC/multi-broker deployment remains future work and unsupported.

Open owner decisions are maintained in the backlog. Do not invent defaults for CRL freshness, established-session revocation, Policy evaluation, granular RBAC, approval/MFA, database/backup encryption, or HA/SLO targets.

## Validation rules

Keep evidence levels separate: unit/API/SQLite tests; CI/static/package/build checks; live pinned-NATS integration; disposable full-system Linux host qualification; native Windows qualification; reproducible load/failure tests. A lower evidence level never implies a higher one.

## Continuation discipline

Start from live branch/PR state. Follow the backlog order. Implement one coherent change at a time, add focused regression tests, run exact-head CI, update the owning issue and keep this handoff limited to current state. Do not claim completion without the required evidence.



## 2026-12-16 Setup PKI integration expansion

Server PR #192 commit `6cd62d9e71d70cc62bcd65ae8cbcb1a464aab7bd` corrects the Setup NATS configuration receipt parser: the remote helper's `websocket_authentication` field was previously rejected as an unknown field by Setup's strict decoder. The handler now requires `mutual_tls_uri_san_mapping` for both broker and WebSocket authentication; unit regression cases cover valid, missing and weakened receipt values. The preceding Setup-over-SSH CI reached installation and failed on this exact contract mismatch at `/api/pki/configure-nats`, HTTP 502.

The next test increment replaces direct CA/leaf fixture seeding with the real Setup API flow for offline-root creation, target-held intermediate CSR, offline signing, chain installation, and NATS server/Master client/NATS auth responder CSR issuance. The initial CRL is now created only during journaled first-install install-intermediate; the normal Setup CRL refresh/revocation endpoint still requires central Maintenance audit. The integration harness verifies the Setup receipt and read-only inventory instead of invoking the root-owned helper directly. This fix is not accepted until exact-head validation passes.


## 2026-12-16 current Setup-over-SSH implementation increment

Current Server PR #192 head: `0452e9b8a83681f8183bc6a092667e67fd4334ec` (draft/open). Exact-head CI is pending; the current branch should be treated as unqualified until its production Debian 13 Setup-over-SSH job and full Go validation finish.

The code/test progression is:
- `0eb68ab1`: fixed malformed `/api/plan` test JSON with jq, added parser-to-classifier Debian 13 regression and live status assertion.
- `6cd62d9e`: Setup now models and requires the helper's `websocket_authentication=mutual_tls_uri_san_mapping` receipt field; added handler tests for valid, missing and weakened WSS authentication.
- `befe307c`: replaced test-created CA and service-leaf fixture state with Setup offline-root, intermediate signing/install and service CSR/issuance workflows. The Setup-over-SSH test no longer uses the CA/leaf seeder or invokes the helper directly for the initial CRL. Setup now bootstraps the initial CRL as part of its own verified SSH intermediate-install step, checks the receipt against its offline-signed issuer, and independently compares the protected inventory hash. The separate direct-installer integration container retains its own isolated test fixture; it is not evidence for the Setup workflow.
- `15570540`: updated the older first-install acceptance test's valid NATS receipt fixture to include the newly mandatory WSS authentication property after CI found that stale fixture.
- `6f4c9d3` / `0452e9b`: added process-interruption injection for NATS and Master activation. Each test kills the remote PKI helper after durable journal creation. NATS is expected to fail closed on unapproved restart and explicitly recover to disabled/stopped; Master is expected to recover the exact previous disabled environment through its systemd pre-start hook. This is a restart-recovery test in a container, not a real reboot test.

Do not mark these checks done based on code presence. Require exact-head Go tests/vet, supply-chain, live NATS, OpenSSH hybrid/composite interoperability, all supported minimal-image qualification, and the complete Debian 13/systemd Setup-over-SSH run. Validate the initial-CRL bootstrap on exact-head CI, then add SSH-loss-during-install coverage and complete real VM/bare-metal SELinux-Enforcing and reboot acceptance under #22.


## 2026-12-16 first-install initial-CRL bootstrap correction

The latest installer blocker was a clean-install deadlock: CRL initialization was routed through the existing-deployment Maintenance audit capability, but an authenticated Maintenance handoff cannot exist until the first administrator is created, and that action is gated on NATS mTLS readiness. The Setup-over-SSH harness had been compensating by calling the root-owned PKI helper directly, which did not validate the actual Setup workflow. A second defect was the untagged RevocationListMetadata JSON schema: the helper emitted Go field names instead of the snake-case contract expected by Setup and the integration assertion.

The source correction adds explicit CRL JSON tags, makes the existing allowlisted install-intermediate operation create a signed empty CRL #1 only as part of first CA publication, and returns metadata plus the SHA-256 of the exact protected CRL bytes. This operation is only available within the first-install journal; Setup writes a durable start and result/unknown event and validates the returned issuer against the offline-signed CA chain, current validity, number/count and digest. An existing current CRL is returned unchanged; stale/invalid CRLs fail closed; a missing CRL beside an already-installed CA is not bootstrapped here. The ordinary Setup CRL refresh/revocation route remains centrally Maintenance-audited.

Regression tests cover JSON schema, safe initial creation/idempotence, preservation of existing revocations, refusal outside first CA publication, and Setup receipt validation. The SSH integration test now checks the Setup install-intermediate result and then independently inspects the CRL using Setup's read-only inventory API.

**Validation state:** source and regression tests have been committed to the PR branch, but exact-head CI has not yet been checked. Do not mark the installer flow accepted until Go tests/vet and the full Debian 13/systemd Setup-over-SSH run pass. #22 remains open for full-system SELinux-Enforcing, SSH-loss/reboot and other host acceptance. #53 remains blocked by #22.
