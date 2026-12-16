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
4. Keep automated production-path coverage honest: CI runs the production `install` transaction on a disposable Debian 13/systemd container and then exercises the production PKI helper's NATS/Master activation commands with disposable identities. This is not the full Setup-over-verified-SSH orchestration or full-system host acceptance. Next, drive Setup's actual ordered orchestration over the verified SSH channel and add activation failure, interruption and rollback fault injection. The Setup remote-install context now closes the SSH connection on cancellation across transfer, command execution, health checks and manifest verification; a stalled-upload regression verifies fail-closed journal and target state. Setup now also validates the staged target-side installer SHA-256 before execution, with an altered-transfer regression.
5. Prove the clean install on a disposable full-system supported host with SELinux Enforcing and preserve redacted evidence.

**Do not pause source development for independent review, owner-workstation testing or native-host evidence.** Those are later review, authorization and qualification gates. Do not broaden this increment to remote SQL, separated/multiple NATS, HA, multi-node deployment, Windows or external Agent enrollment.

## Current repository state

- Server PR [#190](https://github.com/gitarman94/Euryphos/pull/190): draft/open; Setup/PQC source work.
- Server PR [#192](https://github.com/gitarman94/Euryphos/pull/192): draft/open; active installer implementation stream, stacked on #190.
- Current PR #192 source/test head: `acb551c262c119f2139837678c4533c2181de381`; exact-head PR validation [#49776442289](https://github.com/gitarman94/Euryphos/actions/runs/49776442289) passed all jobs, and live pinned-NATS Server/Agent integration [#49776442364](https://github.com/gitarman94/Euryphos/actions/runs/49776442364) passed. The PR workflow passed Go tests/vet, installer and platform regressions, Linux release packaging/builds, Setup browser-trust qualification, supply-chain checks, OpenSSH hybrid/composite interoperability, seven Debian/RHEL-family minimal-image prerequisite tests, and the production Debian 13/systemd container install/activation test. Push validation [#49776427787](https://github.com/gitarman94/Euryphos/actions/runs/49776427787) was completing its final build when this checkpoint was recorded. PR #192 remains draft/open and stacked on #190.
- Installer completion output now identifies the Master HTTPS endpoint as the Management Console only, identifies Agent transport as NATS WSS/TLS, limits a self-signed Master certificate to administrator-browser trust, and clearly states the clean install is not Ready before NATS/Master mTLS activation. `scripts/test-first-install-guard.sh` exercises the actual production output function and rejects HTTPS Agent/Setup labels or Master-certificate Agent trust guidance.
- Production-path Debian 13/systemd container integration passed on `dd33368`: the pinned-source `install` provisioned Master + SQLite + staged NATS; production PKI fixture setup, NATS configuration, wrong/right server fingerprint checks, actual broker systemd start and authorized mTLS publish/subscribe, Master activation with both exact fingerprints, HTTPS readiness transition, clean activation inspection and first-admin gating all passed. The integration log reports all four `[ci] PASS` assertions. This is a privileged systemd container, not full-VM/bare-metal/SELinux-Enforcing host acceptance.
- The activation implementation includes journal-bound, expiring, one-use `/run` permits for intentional NATS/Master systemd starts; Master permits also bind the exact protected enabled environment. The systemd pre-start hooks consume permits once; after reboot/interruption the volatile permit is absent and recovery restores or blocks the prior safe state. A short-lived `nats-auth` responder is used only for Setup health probes before the normal Master responder is active; its NATS JWT grants only the health-probe subject, checks the exact installed Master leaf/current CRL, and its signing/XKey material is wiped when it closes. The permanent Master responder retains its existing operational ACL. At `acb551c`, exact-head PR CI and live NATS integration passed, including NATS lost-receipt retry and Master activation replay rejection. Additional Setup regressions now bound the complete remote install transaction to its 45-minute context, close SSH on cancellation, journal uncertain work as `needs_inspection`, and verify the target-side installer SHA-256 against the approved plan before execution. The production Debian 13/systemd container artifact passed the base installer and production-helper activation/readiness/first-admin path; it does not drive the full Setup SSH orchestration. Full Debian 13 VM/bare-metal SELinux-Enforcing qualification, actual Setup-over-SSH end-to-end/failure-recovery matrix, owner-workstation trust/reconnect and independent runbook review remain open; PRs remain draft.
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

