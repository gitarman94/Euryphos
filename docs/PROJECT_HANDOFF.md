# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-15  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

## Authority and navigation

- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) is the single source of truth for product requirements, owner decisions, deferred scope, milestone status and the active work queue. Do not duplicate its detailed requirements here.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md) is the canonical TLS/SSH algorithm inventory, exception register and PQC Gate 0 checklist.
- [Installer / First-Install Runbook](INSTALLER_OPERATOR_RUNBOOK.md) is a DRAFT procedure. It is not authorized for owner execution.
- GitHub issues hold acceptance criteria and open questions; PRs/commits hold implementation and validation history.

## Current priority: P0-A installer / first-install readiness

**Server PR #190 remains draft/open.** The latest source/test candidate remains `023f0c14a0d2d9d9eb889242f2cdbaa98650470a`; the PR head immediately before this documentation sync was `6b0d65879725e116468cc6d796e5ee0c285d3e44` (runbook-only clarification). That exact head passed push Go validation [#49547107206](https://github.com/gitarman94/Euryphos/actions/runs/49547107206), PR Go validation [#49547118251](https://github.com/gitarman94/Euryphos/actions/runs/49547118251), and paired pinned-NATS lifecycle [#49547118063](https://github.com/gitarman94/Euryphos/actions/runs/49547118063); each workflow's jobs completed successfully. The source/test candidate adds a two-minute whole-exchange deadline and 64 KiB stdout/stderr caps to the read-only first-install artifact/NSS scan. Timeout closes the SSH connection and authentication-resource handle, marks the target disconnected, preserves the original host/account/verified-fingerprint context, and requires a fresh host-key-verified reconnect. Timeout and oversized output fail closed; stalled-session and oversized-output regressions passed. These are hosted CI/fixture results only, not operator-workstation or installed-host qualification.

The exact-head source/test candidate `023f0c14a0d2d9d9eb889242f2cdbaa98650470a` passed the full validation matrix and paired pinned-NATS lifecycle in runs [#49529639404](https://github.com/gitarman94/Euryphos/actions/runs/49529639404), [#49529649977](https://github.com/gitarman94/Euryphos/actions/runs/49529649977), and [#49529649771](https://github.com/gitarman94/Euryphos/actions/runs/49529649771). The latest pre-sync PR-head rerun is recorded above; it completed the Go validation, OpenSSH hybrid/composite interoperability, supply-chain and live pinned-NATS jobs successfully. The validation matrix includes tests/vet, first-install and collector-input guards, isolated systemd recovery, installer/SELinux/RHEL checks, Linux packaging, Server/PKI/Setup builds and cross-compilation, Chrome/NSS ML-DSA trust lifecycle, OpenSSH 10.6p1 hybrid/composite interoperability, and supply-chain scans. Agent PR #84 remains draft/open and documentation-only at latest pre-sync head `4926686f0d416198b71b749f5fd4db722a36cd13`; exact-head Go validation, supply-chain and Windows process-tree workflows passed in [#49547122745](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49547122745) and [#49547139933](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49547139933). No Agent runtime or SSH behavior changed; the Agent remains SSH-free.

The current Setup slice provides:
- Fail-closed clean-target inventory at plan creation, approval and independently in the shell installer; only `getent` status 2 means an identity is absent.
- Durable inspection-only recovery bound to the original SSH host, port, account and verified host-key fingerprint. Consumed plans are not replayed; partial or unverifiable state blocks a new plan.
- CI-qualified bounded first-install artifact/NSS inventory: two-minute whole-exchange deadline, 64 KiB stdout/stderr per-stream caps, fail-closed timeout/oversize handling, SSH disconnect and auth-resource cleanup, preserved verified target identity, and fresh host-key-verified reconnect. Stalled-session and oversized-output regressions passed.
- Protected manifest, release, NATS runtime, service-account, directory, ownership and mode verification before restoring installed state.
- Required first-install order: Master + local SQLite + NATS install; protected NATS configuration; fingerprint-confirmed NATS activation; fingerprint-confirmed Master mTLS activation; readiness checks; then first-administrator creation.
- Setup cleanup on graceful or unexpected server exit, including pending SSH material/session closure and temporary public root-PEM removal with explicit failure reporting.
- Automated headless Chrome/NSS testing of the ephemeral ML-DSA-44 root/leaf trust lifecycle: reject before trust, allow after exact-root import, reject after trust removal, and require a fresh trust root after Setup restart. Playwright 1.66.0 / Chrome for Testing 159.0.8154.59 passed. The browser setup action is pinned to verified signed release commit `48ad923757ca74d66703209fe939badbdf80f2f4`.

**Still blocking operator handoff:**
1. Maintainer review and approval of the DRAFT runbook.
2. Actual owner-workstation/profile test of browser trust import/removal, Setup restart and reconnect. Headless CI does not qualify the operator's trust store or profile.
3. After those gates, one disposable **full Debian 13 systemd VM or bare-metal host with SELinux Enforcing**: clean install, Master/NATS mTLS activation and readiness, first-admin gate, external Agent WSS/TLS TCP 443, invalid bootstrap rejection, retry, rollback, Setup/SSH interruption, restart, reboot and recovery.
4. #22 full-system activation qualification precedes #53 Agent installer/enrollment qualification. Proxmox LXC and Windows are separate qualification classes.

**No owner or production-host execution is authorized.** The runbook must remain DRAFT until maintainer approval; do not use the README's low-level shell example as a completed Ready install.

## Current architecture and security invariants

| Area | Approved / implemented boundary |
|---|---|
| Supported install profile | Master + local SQLite + co-located NATS. NATS is mandatory. Remote SQL, remote broker placement, multi-Master and clustered/distributed topologies are not currently selectable or qualified. |
| Agent management | Outbound per-device NATS over WSS/TLS on TCP 443 only. No Agent HTTPS primary path, compatibility path or fallback. Agent remains SSH-free and receives no SSH credentials or trust material. |
| SSH | Setup-to-remote-Server infrastructure installation/maintenance only. On PR #190, require hybrid KEX `mlkem768x25519-sha256` and composite host/user public-key signatures `ssh-mldsa44-ed25519`; classical-only peers fail closed. OpenSSH 10.6+ is the interop baseline. Actual target key migration/rollback qualification remains open. |
| TLS/PQC | TLS 1.3 and the endpoint-assigned standardized hybrid key-establishment group on every Euryphos TLS leg, including private links. No classical fallback or downgrade. Exact groups and source inventory are in [CRYPTO_TRANSPORT_PROFILE.md](CRYPTO_TRANSPORT_PROFILE.md). |
| Direct ingress | NATS terminates Agent WSS directly on a dedicated ingress IPv4 at TCP 443. Master HTTPS uses an explicit TCP4 management IP:port; in the all-in-one TCP 443 layout these listeners need distinct local IPs. Native NATS TCP remains private/loopback. No default TLS-terminating reverse proxy. One ingress IP per NATS process is implemented; multi-NIC/multi-broker orchestration is not. |
| Identity and keys | Keep private keys on their destination host; offline root signing keys stay outside the Server process. Do not migrate live CA/device/NATS identity formats during Gate 0. Agent device-certificate mTLS is currently Linux-only; Windows DPAPI protection of the local-state key is not Windows device-identity qualification. |
| Execution | Questions, Actions and Tasks are distinct revision-pinned authoring objects but share the device-scoped instruction/Job/NATS lifecycle. Jobs/job_targets remain the execution/status substrate. Policy assignment/snapshot sync is implemented; Policy evaluation/enforcement semantics remain owner-deferred. |
| Data protection | Agent local state uses encrypted SQLite (AES-256-GCM state key). Server SQLite is protected by filesystem permissions/WAL, not SQLCipher/application-level database encryption; at-rest/backup encryption policy remains open. |

## Active work after P0-A

1. **#22 → #53:** disposable full Debian 13 installation, Master/NATS activation and rollback, then Linux NATS-only Agent enrollment/retry/interruption and no-HTTPS-fallback proof.
2. **#183 PQC Gate 0:** remains open; Gate 1 remains blocked. Complete trust/MITM inventory, runtime/provider reconciliation, exact hybrid TLS evidence on installed listeners, external reachability and owner exception dispositions. Do not migrate live identities or claim PQ signatures from hybrid TLS.
3. **#173:** retire remaining Agent `ServerURL`/`AgentAPIURL` and unused HTTP client/config compatibility, then remove Server device-mTLS listener/routes only after confirming shared handler callers have NATS replacements. Complete paired source audit.
4. **#107:** owner decisions for CRL freshness and established-session behavior; complete TLS/NATS consumer inventory and disposable-host CRL lifecycle qualification.
5. **#182 / Recovery Mode:** independent recovery identity, restricted subjects/actions, persistent Agent state, fleet visibility and recovery authorization are not implemented.
6. **P0.4 / P9:** broader typed Question evaluators and Console authoring/results; additional Action payloads only with approved parameter/safety contracts; native Windows and other supported Linux host qualification; measured scale/failure baselines.
7. **#171:** multi-NIC/multi-broker and distributed component placement remain future implementation work; keep unsupported layouts disabled.

## Open owner decisions — do not infer defaults

- CRL maximum age/refresh and treatment of already-established sessions (#107).
- Shared bootstrap credential scope, rotation/overlap and quotas (DEC-071).
- Policy language, evaluation/triggers, execution context, conflicts and rollback.
- Per-operation approval, second-person approval, MFA step-up and waiver policy.
- Granular RBAC/directory federation, user-context execution, logging/retention and group-sync interval.
- At-rest database/backup encryption and formal assurance profile.
- Supported remote database/broker topology, HA and quantified SLO/capacity targets.

The backlog is authoritative for the complete decision list and scope; the items above are only the current blockers most likely to affect implementation order.

## Validation rules

Keep evidence levels separate: (1) unit/API/SQLite tests; (2) CI tests, vet, builds, static and package checks; (3) live pinned-NATS Server/Agent integration; (4) disposable Debian/systemd/SELinux or Proxmox host qualification; (5) native Windows qualification; (6) reproducible load/failure testing. Passing a lower level never implies a higher one. Do not weaken security or supply-chain gates to obtain green CI.

## Repository navigation

- **Server:** `cmd/euryphos-server` (Server/API); `cmd/euryphos-setup` (workstation Setup); `cmd/euryphos-pki` (privileged PKI helper); `internal/nats*` and `internal/natsconfig` (messaging/config); `scripts/install.sh` (target installer).
- **Agent:** `cmd/euryphos-agent` (service/cycle); `internal/agentstate` (encrypted local state); `internal/nats*` (WSS/device transport).
- Check the current tree before relying on a path; this is a navigation aid, not an exhaustive package inventory.

## Continuation discipline

Start from current repository/PR state and documented dependency order. Make one coherent, tested change at a time; preserve unfinished branches; update the owning issue and the backlog when work changes. Keep this handoff short: current state, hard boundaries and next action only. Historical implementation details belong in GitHub commits/issues, not here.
