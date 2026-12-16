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
4. The existing production installer container remains separate from Setup-over-SSH qualification. `scripts/test-setup-first-install-over-ssh.sh` starts a local Setup application and strict OpenSSH 10.6p1, explicitly approves the host fingerprint, verifies hybrid KEX/composite host and user signatures, checks the same-source commit pin and independently verified installer SHA-256, then exercises Setup install, NATS configuration/activation/recovery, Master mTLS activation/inspection, readiness and first-admin gating. The latest exact-head failure was in the harness: its `/api/plan` JSON omitted the closing quote for `management_https_listen`; verified SSH and target inspection completed before that request. This increment builds the request with `jq` and asserts Debian 13/apt from live Setup status. Existing fault injection covers wrong fingerprints, NATS start failure, lost activation responses and Master rollback failure with pending-journal recovery. The PKI fixture still provisions the root/intermediate chain, service leaves and initial CRL directly on target; Setup's own certificate issuance is not covered. `/api/pki/ensure-crl` requires a Main Server Maintenance handoff, while fresh-install first-admin creation waits for NATS mTLS readiness. This bootstrap CRL sequencing dependency remains open and must be resolved without weakening existing-deployment audit controls. This is a privileged Debian 13/systemd container, not SELinux-Enforcing full-host qualification. SSH loss during installation, PKI helper termination during activation, and reboot with a pending journal are not yet qualified; existing Setup regressions cover cancellation/SSH closure and durable `needs_inspection`. Target-side installer SHA-256 is verified against the approved plan.
5. Prove the clean install on a disposable full-system supported host with SELinux Enforcing and preserve redacted evidence.

**Do not pause source development for independent review, owner-workstation testing or native-host evidence.** Those are later review, authorization and qualification gates. Do not broaden this increment to remote SQL, separated/multiple NATS, HA, multi-node deployment, Windows or external Agent enrollment.

## Current repository state

- Server PR [#190](https://github.com/gitarman94/Euryphos/pull/190): draft/open; Setup/PQC source work.
- Server PR [#192](https://github.com/gitarman94/Euryphos/pull/192): draft/open; active installer implementation stream, stacked on #190.
- Server PR #192 branch `p0a-installer-serialization` is at source/test head `8645e0e7dfefb285381ba90d25b8dce2f5b49621` (draft/open, stacked on #190). Exact-head Go validation/vet, supply-chain, live pinned-NATS, OpenSSH hybrid/composite interoperability and all seven minimal-image prerequisite jobs passed. The production Debian 13/systemd job failed in the Setup-over-SSH harness at the first `/api/plan` call: the test constructed malformed JSON (missing the closing quote for `management_https_listen`). Before that call, Setup accepted the explicitly approved host fingerprint, negotiated the required hybrid/composite SSH algorithms, and completed target inspection; OS parsing already uses delimiter-inclusive markers and unit tests assert exact `debian` / `13` values. This increment adds a parser-to-classifier regression and a live Setup-status assertion for Debian 13/apt, and constructs plan JSON with `jq` to avoid shell-quoting errors. No Setup-driven install, PKI activation or first-admin result is claimed for this failing head.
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

The next test increment replaces direct CA/leaf fixture seeding with the real Setup API flow for offline-root creation, target-held intermediate CSR, offline signing, chain installation, and NATS server/Master client/NATS auth responder CSR issuance. The helper only seeds the initial CRL because the current Setup CRL endpoint requires a central Maintenance handoff which does not yet exist during first install. This exception remains a known blocker, not accepted production behavior; preserve existing-deployment central audit requirements. Exact-head validation for the new increment is pending.
