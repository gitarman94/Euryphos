# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-17  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

## Source of truth

- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): approved requirements, dependency order and active work.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact TLS/SSH policy, source inventory and PQC gates.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): detailed host qualification procedure; DRAFT, not authorized for owner or production execution.
- Server PR #192 and its CI runs: implementation and current automated evidence. GitHub issues own their individual acceptance criteria.

## Immediate priority — P0-A installer proof/qualification

**Active implementation:** [Server PR #192](https://github.com/gitarman94/Euryphos/pull/192), branch `p0a-installer-serialization`, stacked on Setup/PQC PR #190.  
**Current PR source/test head:** `f096ac797161c6616beb95a5e03afa47a74cfd89`.  
**Base:** PR #190 source/test head `d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e`. PR #192 is mergeable but draft/open; neither PR is merged.

The pre-admin initial-CRL authorization chain is now present on PR #192. Setup obtains a short-lived, operation/host/SSH-fingerprint-bound proof from the root PKI helper over the verified SSH connection. Setup passes that proof to Master over the SSH-tunneled, CA-verified HTTPS channel; Master consumes it before issuing a narrowly scoped initial-CRL audit capability. The capability is limited to initial CRL initialization and does not authorize refresh or revocation. Proof storage keeps only the token digest, uses protected no-follow filesystem operations, refuses to replace an active proof, permits same-binding replacement after expiry, and serializes create/reissue/consume with an exclusive directory lock.

The Setup-over-SSH Debian 13 integration has been extended to simulate a missing CRL only inside the explicitly marked disposable container. It invokes the real Setup recovery path and checks CRL #1, central start/result receipts, capability completion and cleanup of the consumed proof file.

**Current exact-head CI:**
- PR Go validation [#50048800729](https://github.com/gitarman94/Euryphos/actions/runs/50048800729) and push Go validation [#50048791196](https://github.com/gitarman94/Euryphos/actions/runs/50048791196) are running on the current head. Supply-chain is green; Go tests, vet, packaging, OpenSSH and privileged Debian 13 Setup qualification are in progress.
- Paired live NATS Server/Agent certificate lifecycle integration [#50048800590](https://github.com/gitarman94/Euryphos/actions/runs/50048800590) passed against current Agent main. Agent source/runtime is unchanged and remains SSH-free.
- The previous full 11-job PR/push pass on head `6f43029772417b679976e5c1...` predates the latest proof retry/locking and end-to-end fallback test changes. Treat it as historical evidence, not validation of current head.

**Current diagnostic fix:** the prior Setup-over-SSH test returned a generic HTTP 503 when Master rejected the initial-CRL start receipt. The Setup client now reads the HTTP status and only a strictly whitelisted, bounded Master `error` identifier; it does not log/copy the response body or bearer token. The current exact-head integration is running to identify the remaining Master-side rejection. Do not infer success from the earlier NATS or source-validation jobs.

**Recovery limitation still open:** the exceptional initial-CRL audit state and bearer capability are currently held in Setup process memory. If Setup exits after Master accepts the audit start but before the result/reconciliation receipt, a restarted Setup cannot yet recover that token/state. Master refuses a new capability for a different operation once receipts exist, so the state remains fail-closed but its audit may remain pending. Normal first install creates CRL #1 in the journaled intermediate-install transaction and does not use this fallback. Implement same-operation restart re-authorization/reconciliation with a fresh root-helper proof before claiming process-interruption recovery for this exceptional path.

## Current repository state

- PR #192 remains open/draft on the #190 stack. Do not merge, mark ready, or treat a mergeable draft as accepted.
- The original local-source-only authorization weakness is fixed in this branch: local-interface source matching is defense in depth, not authentication.
- Current exact-head validation is pending. Do not carry successful results from earlier commits to this head.
- PR #190 remains a prerequisite and both PRs require independent maintainer review. The qualification runbook remains DRAFT and requires explicit approval.
- The special initial-CRL fallback still needs a restart-safe recovery design and regression coverage.
- Agent stays SSH-free; no Agent HTTPS fallback or SSH credentials/trust may be added.

## Remaining acceptance gates

- Finish exact-head PR/push Go workflows, OpenSSH hybrid/composite interoperability, all minimal-image prerequisites, privileged Debian 13/systemd direct install, actual Setup-over-verified-SSH flow, SSH-loss recovery and paired live NATS evidence.
- Resolve Setup-process-restart re-authorization/reconciliation for a pending initial-CRL audit.
- Independent maintainer review of #190/#192 and explicit runbook approval.
- Owner-workstation browser trust import/removal and Setup restart/reconnect.
- Full disposable Debian 13 systemd VM/bare-metal qualification with SELinux Enforcing, including failure, rollback, interruption and actual reboot/recovery. Hosted CI and containers are not substitutes.
- Keep PQC Gate 0 open and Gate 1 blocked. Keep external Agent #53 and public WSS/TCP 443 acceptance downstream of Server #22.

## Dependency order

1. Finish Server PR #192 exact-head implementation tests and the exceptional initial-CRL restart-recovery design.
2. Independent review of #190/#192 and approval of the DRAFT operator runbook.
3. Owner-workstation browser trust and Setup restart/reconnect validation.
4. Server #22 full-system Debian 13/systemd/SELinux-Enforcing activation/recovery qualification.
5. Agent #53 external NATS-only WSS/TCP 443 enrollment, only after #22 passes.
6. PQC Gate 0 closure and Gate 1 proof remain separate mandatory gates; preserve the no-downgrade/no-classical-fallback requirement.
7. #173 legacy Agent URL/HTTP compatibility retirement, #107 CRL policy/host gates, and #171 distributed topology remain separate downstream tasks.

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



## Installer implementation status — 2026-12-17

P0-A's current source/test head `6e7b3d5ee88267b94a0012233042f6fafd96b90a` passed exact-head PR workflow [#50023721352](https://github.com/gitarman94/Euryphos/actions/runs/50023721352) and push workflow [#50023709784](https://github.com/gitarman94/Euryphos/actions/runs/50023709784), each with all 11 jobs green. The privileged Debian 13/systemd CI completed the actual Setup-over-hybrid/composite-SSH install, initial CRL #1 bootstrap, NATS/Master mTLS activation/readiness/admin gate, activation failure and interruption recovery, live SSH TCP-loss quarantine, exact-host reconnect and read-only inspection. Paired pinned-NATS integration [#50023721477](https://github.com/gitarman94/Euryphos/actions/runs/50023721477) passed against current Agent main `1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec`.

PR #192 is synchronized on #190 head `d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e`, remains draft/open and is not merged. The installer implementation/hosted CI gate is complete; the following acceptance gates remain open: independent maintainer review, explicit DRAFT runbook approval, owner-workstation trust import/removal and Setup restart/reconnect, full-system Debian 13/systemd VM or bare-metal qualification with SELinux Enforcing and actual reboot/recovery, and native supported-distro lifecycle testing. Keep issue #22 open and Agent issue #53 blocked behind it.