# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-17  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

## Source of truth

- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): approved requirements, dependency order and active work.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact TLS/SSH policy, source inventory and PQC gates.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): detailed host qualification procedure; DRAFT, not authorized for owner or production execution.
- Server PR #192 and its CI runs: implementation and current automated evidence. GitHub issues own their individual acceptance criteria.

## Immediate priority — installer implementation CI passed; independent review and host qualification remain

**Active implementation:** [Server PR #192](https://github.com/gitarman94/Euryphos/pull/192), branch `p0a-installer-serialization`, stacked on Setup/PQC PR #190.
**Validated source/test head:** `6e7b3d5ee88267b94a0012233042f6fafd96b90a`.
**Base:** PR #190 source/test head `d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e`. Git comparison reports PR #192 is not behind this base; GitHub reports the PR mergeable. PRs #190 and #192 remain open/draft and are not merged.

The exact-head Server Go validation / installer workflow passed on both [PR run #50023721352](https://github.com/gitarman94/Euryphos/actions/runs/50023721352) and [push run #50023709784](https://github.com/gitarman94/Euryphos/actions/runs/50023709784); each completed all 11 jobs successfully. Coverage includes Go tests/vet, supply-chain/license/vulnerability checks, all seven Debian/RHEL-family minimal-image lock prerequisites, installer guard and recovery tests, Linux packaging, Server/PKI/Setup builds, ML-DSA browser trust lifecycle, Setup cross-compilation, and OpenSSH 10.6p1 hybrid KEX plus composite host/user signature interoperability.

The privileged Debian 13/systemd container integration passed the actual direct production first-install and readiness gate, the full pinned Setup-over-verified-SSH installation, and a separate live SSH-loss/recovery scenario. It verifies source/installer SHA-256 pinning, plan approval, Master + SQLite + staged mandatory NATS provisioning, offline CA/intermediate/service issuance, signed initial CRL #1 bootstrap with protected inventory/hash readback, fingerprint-confirmed NATS and Master mTLS activation, readiness and first-admin gating, activation failure/helper-interruption/rollback/lost-response recovery, TCP SSH-session loss, durable `needs_inspection`, inspection refusal while the remote installer remains active, exact approved-host-key reconnect and read-only recovery. The retained PR-run artifacts are [direct Debian 13/systemd install logs](https://github.com/gitarman94/Euryphos/actions/runs/50023721352/artifacts/17101206965), [Setup-over-SSH logs](https://github.com/gitarman94/Euryphos/actions/runs/50023721352/artifacts/17101870925), and [SSH-loss recovery logs](https://github.com/gitarman94/Euryphos/actions/runs/50023721352/artifacts/17100907626). The supply-chain result is [artifact 17102230019](https://github.com/gitarman94/Euryphos/actions/runs/50023721352/artifacts/17102230019).

Cross-repository integration is pinned to Agent `main` at `1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec`. Agent's exact-head Go validation [#49932640219](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49932640219) passed. The paired Server [live pinned-NATS integration #50023721477](https://github.com/gitarman94/Euryphos/actions/runs/50023721477) passed both `TestNATSBootstrapEndToEndWithAgentBinary` and `TestNATSDeviceCertificateRotationControlRequestReply` against Agent `1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec` and SHA-pinned NATS Server v2.15.3.

All of the above is hosted CI using a privileged Debian 13/systemd container and runner-based interoperability tests. It is not full-system VM/bare-metal qualification and does not establish SELinux-Enforcing, actual reboot, native distro lifecycle, or owner-workstation browser trust/reconnect behavior.

## Current repository state

- PR #192 remains open/draft and stacked on PR #190; it is not merged or authorized for operator/production execution.
- The previously outstanding source/CI blocker (live SSH transport-loss detection and active-installer recovery guard) passed on current validated source/test head `6e7b3d5`. Both exact-head PR/push workflows completed all 11 jobs successfully; no P0-A implementation blocker is identified by the current automated evidence.
- PR #190 remains a prerequisite for the stack. Its compile blocker is fixed and exact-head push/PR validation is green. PR #192 is synchronized to #190 head `d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e` (zero commits behind); both PRs remain draft pending independent maintainer review. Do not merge the dependent work out of order or treat a mergeable draft as accepted.
- The qualification runbook remains DRAFT. Independent maintainer review and explicit runbook approval are still required before owner-workstation or disposable-host execution.
- Hosted CI results do not establish full-system systemd/SELinux-Enforcing, reboot, native distro lifecycle or owner-workstation trust qualification.

## Remaining acceptance gates

- Full disposable Debian 13 systemd VM/bare-metal qualification with SELinux Enforcing, including failure, rollback, interruption and actual reboot/recovery. Hosted CI and containers are not substitutes.
- Owner-workstation browser trust lifecycle and Setup restart/reconnect.
- Supported Debian/RHEL native installer lifecycle operations and independent runbook review.
- Keep PQC Gate 0 open and Gate 1 blocked until the required evidence is accepted. Keep external Agent #53 behind Server activation/qualification #22.

Do not broaden this increment to remote SQL, separated/multiple NATS, HA, multi-node orchestration, Windows or external Agent enrollment.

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