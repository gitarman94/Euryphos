# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-17 22:52 UTC (repository evidence checked against live GitHub state)  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

## Source of truth

- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): approved requirements, active to-do list and dependency order.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): endpoint inventory, TLS/SSH policy, PQC gates and exception register.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): disposable-host procedure; DRAFT and not authorized for owner or production execution.
- GitHub issues own acceptance criteria. PR/CI/artifact links below are evidence, not substitutes for those criteria.

## Exact repository state

- Server main: fe0c8fa7780825d388dce4709ad147bd80c99f69 (last main commit observed).
- Server PR #190: open, draft, unmerged; head d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e.
- Server PR #192: open, draft, unmerged; branch p0a-installer-serialization; source/test head bd02c3e719213ed69a6fe1c5615c7a5058247678; base is exactly PR #190 head d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e. GitHub reports mergeable. No submitted independent review is recorded for either PR.
- PR #190 exact-head validation is green: push #49931609398, PR #49931618533 and paired NATS #49931618517.
- PR #192 exact source/test head bd02c3e is green: push Go validation #50176016005, PR Go validation #50176024305 (23/23 check runs successful), and paired Server/Agent/NATS integration #50176022914.
- Agent main: 85d62384a7e7c5d45b1cef7b16937199c82d4690. It is six commits ahead of the Agent SHA pinned by the Server NATS workflow (1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec); comparison shows the intervening change is Agent handoff documentation only, with no Agent source-code delta. Agent main validation #50157917876 passed its three checks. The current Server paired run used the pinned commit 1b9df1d and NATS Server v2.15.3.

## P0-A implementation and exact-head CI evidence

PR #192 implements the approved single-node increment only: one Linux host running Master, embedded local SQLite and mandatory co-located NATS. Setup is a workstation application and manages the Server through verified SSH. Agents remain SSH-free. This increment does not claim separated/multiple NATS, HA, multi-node placement or external Agent enrollment.

The current head adds a final hardening to scoped Master HTTPS bearer handling over the verified SSH maintenance channel:
- The bearer is sent over SSH stdin, not interpolated into the remote command or curl process arguments.
- Before use, the remote helper verifies /dev/shm is a real non-symlink directory on tmpfs, root-owned, and has valid safe permissions (a group/world-writable directory is accepted only with sticky protection). Unsafe or unverifiable state fails closed.
- The one-operation curl authorization file is created under /dev/shm, set to mode 0600, and removed by the shared cleanup trap. The bearer is removed from the shell variable after the config is written.
- Security implementation commits: 807b649f (root-owned tmpfs enforcement), 5c671a86 (verified tmpfs storage tests), cdeddbcf (unsafe shared tmpfs permissions rejected); current test head bd02c3e asserts ordering and permission policy.

Current-head CI:
- Push Go workflow #50176016005: success; validates Go tests/vet, packaging/builds, supply-chain checks, OpenSSH hybrid/composite interoperability, installer checks and seven minimal-image prerequisite jobs.
- PR Go workflow #50176024305: success, 23/23 check runs; includes production installer integration on privileged Debian 13/systemd container.
- Paired live Agent/NATS workflow #50176022914: success, using pinned NATS Server v2.15.3 and the Agent source pin above.

Retained current-head PR artifacts:
- [Direct Debian 13/systemd installer](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17173190364): Master + SQLite + pinned NATS provisioning; protected identities/files; deployment manifest, current CRL, NATS fingerprint activation and authorized Master mTLS readiness.
- [Setup over verified SSH](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17172962391): OpenSSH 10.6p1 hybrid KEX mlkem768x25519-sha256 and composite host/user signatures ssh-mldsa44-ed25519; Setup-driven CA/intermediate and signed CRL #1 bootstrap; Setup kill/relaunch after CRL mutation but before result receipt; exact-peer reconnect, read-only installed-state verification, fresh same-operation root-helper proof and audit reconciliation; activation interruption/recovery; exactly one first administrator only after NATS and Master mTLS readiness.
- [SSH transport-loss recovery](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17173321076): actual SSH transport loss during remote install, durable retry quarantine, reconnect only to the exact approved host key and successful read-only inspection with disposition=clean. The production active-installer guard refuses inspection while the bootstrap process remains active; the bounded wait/retry path is covered by the retained artifact.
- The artifacts were inspected directly. They are hosted privileged Debian 13/systemd **container** evidence, not full-system VM/bare-metal, SELinux-Enforcing or actual reboot evidence.

## Remaining P0-A acceptance gates — not satisfied

1. Independent maintainer review of PRs #190 and #192, including installer lock/destructive-mode behavior, SSH/PKI proof boundaries, bearer storage, journal integrity/replay and operator recovery.
2. Explicit independent approval of the DRAFT installer operator runbook. It remains not authorized for owner or production execution.
3. Owner-workstation qualification: actual browser trust import/removal, exact fingerprint verification, Setup restart/reconnect, PEM cleanup and durable workstation journal recovery.
4. Server issue #22 full-system disposable Debian 13/systemd VM or bare-metal qualification with SELinux Enforcing, real services/accounts/protected paths, failure/rollback/interruption tests and an actual reboot/recovery cycle. Container CI, isolated systemd fixtures and an LXC do not replace this requirement.
5. Only after #22 passes may Agent enrollment #53 proceed. Agent remains SSH-free and has no HTTPS enrollment fallback.

PRs #190/#192 remain draft/open/unmerged. No operator execution, deployment approval, production readiness or full-host qualification is claimed.

## Architecture and security invariants

| Area | Requirement / current boundary |
|---|---|
| Supported Server profile | Master + local SQLite + mandatory co-located NATS. |
| Agent control plane | Outbound per-device NATS WSS/TLS on TCP 443; no Agent HTTPS fallback. |
| Setup SSH | Workstation-to-Server infrastructure installation/maintenance only. Hybrid KEX mlkem768x25519-sha256 and composite host/user signatures ssh-mldsa44-ed25519 only; classical-only peers fail closed. |
| TLS | TLS 1.3 and the endpoint-assigned standardized hybrid group on every Euryphos TLS leg, including private links; no downgrade/classical fallback. |
| Network | TCP4 preferred. Direct NATS WSS ingress on dedicated IPv4/TCP 443. Master HTTPS and NATS may share TCP 443 only on distinct local IPv4 addresses. No default TLS-terminating reverse proxy. |
| Identity | No live CA/device/NKEY/JWT/XKey/persisted-key migration during Gate 0. Private keys stay on their destination host. |
| Data | Agent local state is encrypted. Server SQLite currently relies on filesystem/host protection; DB and backup encryption policy remains an owner decision. |
| Scope | Multi-NIC/multiple NATS placement, multi-Master, HA and distributed topology remain future work under #171. |

## Dependency order

1. Resolve independent review of PRs #190/#192 and explicit runbook approval.
2. Complete owner-workstation browser trust and Setup restart/reconnect qualification.
3. Complete Server #22 full-system Debian 13/systemd/SELinux-Enforcing activation, failure/rollback/interruption and actual reboot/recovery.
4. Only then start Agent #53 external NATS-only WSS/TCP 443 enrollment qualification.
5. Keep PQC Gate 0 open and Gate 1 blocked until its separate source/runtime/provider inventory, owner dispositions, browser/workstation, target SSH and installed-host TLS criteria pass.
6. Keep #173 legacy Agent HTTP compatibility retirement, #107 CRL policy/host gates and #171 distributed topology separate.

## Continuation discipline

Start from the live branch/PR state and this handoff. The backlog is the only active to-do list. Do not repeat completed CI work unless a code change invalidates it. Do not proceed to a dependent phase while a gate above remains open. Preserve evidence levels: unit/API tests, CI/static/package/build checks, live broker integration, disposable full-system host qualification and native workstation qualification are distinct.