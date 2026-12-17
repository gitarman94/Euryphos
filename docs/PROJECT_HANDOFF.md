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
**Current PR source/test head:** `884422e9e1f25491f915e3d0d7bf50afbf546115`.  
**Base:** PR #190 source/test head `d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e`. PR #192 is mergeable but draft/open; neither PR is merged.

The pre-admin initial-CRL authorization chain is implemented on PR #192 but remains under qualification. Setup obtains a short-lived proof from the root PKI helper over its verified SSH connection and passes it to Master over the SSH-tunneled, CA-verified HTTPS channel. The root-owned runtime directory is `root:euryphos` mode `0710`; proof files are digest-only, `root:euryphos` mode `0640`, single-link regular files. The unprivileged Master verifies a known proof path through an `O_PATH` directory handle and read-only file descriptor; it does not list, rewrite or unlink the root-owned directory. Redemption is recorded by the deployment-scoped SQLite capability row, so the exact same-token retry is idempotent. A later privileged helper invocation may remove an expired proof only for the same operation/target/fingerprint. The capability remains limited to initial CRL initialization and cannot authorize refresh or revocation.

The Setup-over-SSH Debian 13 integration exercises the exceptional missing-CRL path only inside its explicitly marked disposable container. On the last completed exact-head run (`32bfabe9`), ordinary install and first CRL #1 creation passed, but the simulated missing-CRL path failed because Setup's strict response decoder did not model Master's explicit `duplicate` boolean. The current head adds that field and a strict-decoder regression test. The proof remains on disk until its bounded expiry; CI now checks its owner/group/mode, digest binding, target/fingerprint and expiry rather than expecting the service to unlink it.

**Current exact-head CI (head `884422e9`):**
- Push Go validation [#50098037809](https://github.com/gitarman94/Euryphos/actions/runs/50098037809), PR Go validation [#50098055845](https://github.com/gitarman94/Euryphos/actions/runs/50098055845), and paired live NATS integration [#50098055858](https://github.com/gitarman94/Euryphos/actions/runs/50098055858) were in progress at the last status check. Several minimal-image prerequisite jobs had passed; no final exact-head result was available.
- The prior exact-head runs on `32bfabe9` failed at the separate Setup missing-CRL fallback. Retained logs proved ordinary first install and initial CRL #1 passed, then the fallback returned HTTP 503 because the strict Setup response decoder rejected Master's documented `duplicate:false` field. That cause is now fixed in the capability response struct and covered by a strict-decoding regression test; the new head still requires CI confirmation.
- Agent main was cross-checked at `d412aaa16c0123561d8dee73339cfd4109adf1f6`; no Agent runtime/code change is required for this Server-only path. Agent remains SSH-free.

**Current response-contract fix:** Setup's capability response type now explicitly includes Master's `duplicate` field while retaining `DisallowUnknownFields()`. The regression test decodes both `duplicate:false` and `duplicate:true`, validates the operation/deployment binding and confirms unrelated unknown fields remain rejected. Do not claim the exceptional fallback works until exact-head Debian 13 Setup-over-SSH CI proves the start/result receipts and current CRL readback.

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



## Current installer implementation status — 2026-12-17

PR #192 remains draft/open, stacked on PR #190 at base `d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e`; neither PR is merged. Current branch head is `884422e9e1f25491f915e3d0d7bf50afbf546115`.

The verified-SSH initial-CRL proof no longer relies on service-side unlink/consume. The root helper creates a digest-only root-owned proof; Master performs read-only verification and redeems it through a SQLite capability transaction. The previous exact-head live integration confirmed the normal first-install path but failed the exceptional missing-CRL path on the strict JSON `duplicate` response-field mismatch. The response type and regression test are fixed on the current head; the exact-head PR/push CI runs above are still required to confirm the fix.

Outstanding blockers: (1) exact-head PR/push Go, OpenSSH, supply-chain, minimal-image and Debian 13 Setup-over-SSH checks; (2) durable same-operation reauthorization/reconciliation after Setup process restart, without persisting raw bearer tokens; (3) independent review and DRAFT runbook approval; (4) owner workstation trust/reconnect checks; and (5) full Debian 13/systemd/SELinux-Enforcing VM or bare-metal qualification including actual reboot/recovery. Keep #22 open, #53 blocked, PQC Gate 0 open and Gate 1 blocked.
