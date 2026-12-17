# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-17  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

## Source of truth

- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): approved requirements, dependency order and active work.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact TLS/SSH policy, source inventory and PQC gates.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): detailed host qualification procedure; DRAFT, not authorized for owner or production execution.
- Server PR #192 and its CI runs: implementation and current automated evidence. GitHub issues own their individual acceptance criteria.

## Immediate priority — P0-A exact-head qualification

**Active implementation:** [Server PR #192](https://github.com/gitarman94/Euryphos/pull/192), branch `p0a-installer-serialization`, stacked on prerequisite PR #190.  
**Current code head:** `7d1ed989c25378bc1f89a43d172f0a1cf9e27f4d`.  
**Base:** PR #190 head `d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e`. PR #192 remains draft/open and unmerged; do not mark ready or advance dependent phases.

### Initial-CRL audit restart recovery

The exceptional missing-initial-CRL path retains the original operation and audit context in a durable, versioned Setup journal under the user's Euryphos configuration directory. The journal records only operation/deployment identity, SSH target/account/port, approved host-key fingerprint, timestamps and audit events. It has no bearer-token field. POSIX publication uses a protected temporary file, file sync, atomic rename and directory sync. Windows publication uses MoveFileEx with replace-existing and write-through semantics; this is a code-path change, not native Windows runtime qualification.

On process restart, Setup reloads the journal, requires the exact original target and fingerprint, reconnects over verified SSH, and asks the root PKI helper to reissue a fresh proof for that same operation/target/fingerprint. The root helper atomically replaces the digest-only proof and invalidates the previous token. Master rotates the capability digest/expiry while preserving the original creation time and refuses a different operation or binding. Exact receipt replay is idempotent. A replay-only capability may be obtained after first-admin creation only for exact duplicate recorded receipts; it cannot add another phase. The Master validator also handles the legitimate started → unknown result → reconciled success lifecycle.

The CRL UI exposes pending audit recovery rather than silently creating a new operation. Normal first install still creates and verifies CRL #1 through the journaled intermediate-install transaction; this restart path is for the exceptional missing-CRL fallback.

### Current exact-head CI

For head `7d1ed989`:
- Push Go validation [#50107852030](https://github.com/gitarman94/Euryphos/actions/runs/50107852030) and PR Go validation [#50107865777](https://github.com/gitarman94/Euryphos/actions/runs/50107865777) were pending/in progress at the last check.
- Paired live NATS integration [#50107865863](https://github.com/gitarman94/Euryphos/actions/runs/50107865863) was queued at the last check.

The preceding code head `1db82635` passed paired live-NATS integration. Its Go run was superseded after a Master regression assertion was corrected: an old bearer capability presented as a root-helper proof is correctly rejected with HTTP 401. A separate regression test verifies replay-only reauthorization using a fresh root-generated proof. Do not carry that prior NATS pass or earlier Go results forward as exact-head evidence.

The Debian 13/systemd Setup-over-SSH integration now kills the Setup process after Master has accepted the original audit-start receipt but before the CRL helper mutation, then relaunches Setup and checks the journal, proof rotation, same operation and target/fingerprint, one central start/result pair and CRL #1 readback. **This new process-restart integration has not yet passed on the current exact head.** Inspect the retained artifacts and fix every failure before calling it green.

### Current repository state and remaining gates

- PR #192 remains open/draft on the #190 stack. PR #190 and #192 require independent maintainer review; the operator runbook remains DRAFT and needs explicit approval.
- The original local-source-only authorization weakness is fixed: local-interface source matching is defense in depth, not authentication.
- Exact-head Go, OpenSSH hybrid/composite interop, supply-chain, minimal-image, Debian 13/systemd, Setup-over-verified-SSH and process-restart evidence remain pending.
- Owner-workstation browser trust import/removal, fingerprint verification, Setup restart/reconnect and journal behavior remain outstanding.
- Full disposable Debian 13 systemd VM/bare-metal qualification with SELinux Enforcing, failure/rollback/interruption and actual reboot/recovery remains outstanding. Hosted containers are not substitutes.
- Keep Server #22 ahead of Agent enrollment #53. Agent remains SSH-free; no Agent HTTPS fallback or SSH credentials/trust may be added.
- Keep PQC Gate 0 open and Gate 1 blocked. No production-readiness, native Windows, full-system host or SELinux qualification is claimed.

### Dependency order

1. Complete exact-head PR/push CI and the Debian 13 Setup-over-SSH process-restart test; inspect artifacts and address failures.
2. Independent review of PR #190/#192 and approval of the DRAFT operator runbook.
3. Owner-workstation browser trust and Setup restart/reconnect qualification.
4. Server #22 full-system Debian 13/systemd/SELinux-Enforcing activation/recovery qualification, including actual reboot.
5. Agent #53 external NATS-only WSS/TCP 443 enrollment, only after #22 passes.
6. PQC Gate 0 closure and Gate 1 proof remain separate mandatory gates; preserve the no-downgrade/no-classical-fallback requirement.
7. #173 legacy Agent URL/HTTP retirement, #107 CRL policy/host gates and #171 distributed topology remain separate downstream tasks.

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
