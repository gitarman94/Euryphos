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

**Server PR #190 remains draft/open.**

**Cross-repository Gate 0 supply-chain blocker — Agent PR #86:** Agent workflow [#49616282704](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49616282704) appeared green, but its retained `module-license-report.txt` stated **0 packages scanned** and its SPDX report contained only one directory placeholder. That run is invalid evidence of Agent dependency-license enforcement; therefore the earlier PR #84 shorthand claiming a successful supply-chain validation is withdrawn. The first PR #86 nested-staging correction correctly failed closed (`expected 356 module packages, found 1`) [#49619012629](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49619012629). Current draft Agent PR #86 head `175ef0d1e92773a35fdae3390f9e3e8e345c4ece` scans the real project Go graph and separate checksum-verified scanner-release graphs, compares exact module/version sets, and preserves the strict Agent DEC-086 policy. Exact-head push [#49621282133](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49621282133) and PR [#49621297717](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49621297717) checks are running. This remains open until generated artifacts prove complete inventories and Grant passes. Agent runtime remains SSH-free and unchanged; no Gate 0 or Gate 1 acceptance is inferred.

**Validation checkpoint:** Latest Server PR #190 head `558db63800189df6db68287bf98e88694d1cc004` passed exact-head push [#49617579433](https://github.com/gitarman94/Euryphos/actions/runs/49617579433), PR [#49617592563](https://github.com/gitarman94/Euryphos/actions/runs/49617592563) and paired pinned-NATS [#49617592540](https://github.com/gitarman94/Euryphos/actions/runs/49617592540). The runbook pins the strict first-install artifact/NSS source/test candidate `8b15d3f5356bdd3829635dd82291d62f1dfc860e`; it remains DRAFT and operator execution is not authorized. Hosted CI/fixtures do not satisfy workstation/installed-host qualification.

The earlier bounded-recovery source/test candidate `a3611e6841634459ef1aaa963c6b3b0202a4673a` was CI-qualified. Earlier strict live-inspection parser source/test candidate: `549c2049a3877c35a28095c79ceb0a5a83d7e72c`. It passed exact-head push and PR validation [push #49576377605](https://github.com/gitarman94/Euryphos/actions/runs/49576377605), [PR #49576391397](https://github.com/gitarman94/Euryphos/actions/runs/49576391397): Go tests/vet, installer/systemd/SELinux/package checks, Linux packaging, Server/PKI/Setup builds, Chrome/NSS ML-DSA trust lifecycle, Setup cross-compilation, OpenSSH 10.6p1 hybrid/composite interoperability and SBOM/license/vulnerability scanning. The final source/test candidate includes the complete strict parser and truncation regression. The previously validated docs-only Server PR head `727586119cd6be4f506819c2676281324240b608` also passed exact-head push/PR validation and paired NATS lifecycle [#49577726604](https://github.com/gitarman94/Euryphos/actions/runs/49577726604), [#49577745037](https://github.com/gitarman94/Euryphos/actions/runs/49577745037), [#49577745029](https://github.com/gitarman94/Euryphos/actions/runs/49577745029). The subsequent status-only documentation revision `97778fcfa438aa5e5965ac7267b1e9b6f5035446` also passed exact-head push/PR/NATS validation [#49579197830](https://github.com/gitarman94/Euryphos/actions/runs/49579197830), [#49579218629](https://github.com/gitarman94/Euryphos/actions/runs/49579218629), [#49579218599](https://github.com/gitarman94/Euryphos/actions/runs/49579218599). It closes a bounded-recovery gap after the initial artifact/NSS scan: the protected deployment-manifest read now has a two-minute whole-SSH-exchange deadline and a per-stream output cap of 1 MiB + 4096 bytes; live Master/SQLite inspection has a 60-second whole-exchange deadline and a 16 KiB per-stream cap. Both use the strict deadline covering SSH channel creation, exec acknowledgement and command execution. On timeout, Setup closes the SSH connection, marks the exact target disconnected, closes/clears its authentication-resource handle and retains the verified host/port/account/fingerprint for a fresh host-key-verified reconnect. Oversized or timed-out responses remain unverified and cannot restore installed state, release recovery quarantine, authorize a plan or permit mutation. The first-install artifact/NSS scan retains its two-minute whole-exchange deadline and 64 KiB stdout/stderr caps.

**2026-12-15 first-install protocol hardening:** Review of the clean-target artifact/NSS response parser found that it trimmed the complete SSH stdout and ignored blank lines. It now accepts only one exact `__EURYPHOS_INITIAL_INSTALL_ARTIFACTS__=` record followed by one final newline; unexpected/blank/diagnostic records, truncation, CRLF, whitespace padding, unknown/duplicate artifacts and trailing output fail closed. The regression suite covers these malformed responses, and the isolated real clean-target scanner output is parsed by the production parser. Implementation commit `a5ffce0e4a92a83d61d971e62cf910016c78b6ec`, parser tests `ca4b66befba838e7022c7d089dca4be8be4a6306`, and scanner integration regression `8b15d3f5356bdd3829635dd82291d62f1dfc860e` are included in Server PR #190. Exact-head push validation [#49583309332](https://github.com/gitarman94/Euryphos/actions/runs/49583309332), PR validation [#49583329540](https://github.com/gitarman94/Euryphos/actions/runs/49583329540), and paired pinned-NATS lifecycle [#49583329482](https://github.com/gitarman94/Euryphos/actions/runs/49583329482) all passed. Both push and PR Go validation, OpenSSH 10.6p1 hybrid/composite interoperability and supply-chain checks passed; Go tests/vet, package/SELinux checks, Setup ML-DSA/Chromium trust lifecycle and Setup cross-compilation passed. These are hosted CI/fixture results only. The runbook remains DRAFT; they do not authorize owner execution or replace workstation/host qualification.

The earlier bounded-recovery source candidate `a3611e6841634459ef1aaa963c6b3b0202a4673a` passed push/PR Go validation, OpenSSH hybrid/composite interoperability, supply-chain checks and paired pinned-NATS lifecycle [#49556259555](https://github.com/gitarman94/Euryphos/actions/runs/49556259555), [#49556271831](https://github.com/gitarman94/Euryphos/actions/runs/49556271831), [#49556272468](https://github.com/gitarman94/Euryphos/actions/runs/49556272468). The current strict-parser candidate is qualified by the separate exact-head run #49576377605 above; the paired pinned-NATS lifecycle passed on the same PR candidate in [#49576391359](https://github.com/gitarman94/Euryphos/actions/runs/49576391359). Added regressions reject duplicate, missing, unknown, malformed, blank, diagnostic, extra trailing and unterminated live-inspection records, in addition to existing path/checksum and missing-marker cases. These are hosted CI/fixture results only, not owner-workstation or installed-host qualification.

Agent PR #84 is merged as `465558c92e5340d3d55bdccaa354099d5261fd6b`; its final documentation-only head `646f6857188840b0769d11eea9f742db03ff871b` passed exact-head push [#49585035096](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49585035096) and PR [#49585055600](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49585055600) Go, supply-chain and Windows process-tree validation. No Agent runtime, identity, transport, installer or SSH behavior changed; Agent remains SSH-free.

The current Setup slice provides:
- Fail-closed clean-target inventory at plan creation, approval and independently in the shell installer; only `getent` status 2 means an identity is absent.
- Durable inspection-only recovery bound to the original SSH host, port, account and verified host-key fingerprint. Consumed plans are not replayed; partial or unverifiable state blocks a new plan.
- Strict live-inspection response parsing requires exactly one of the 15 shell-emitted markers and exactly one final newline; duplicate, missing, unknown, malformed, blank, diagnostic, extra trailing and truncated/unterminated responses are rejected before recovery state is accepted.
- CI-qualified bounded first-install artifact/NSS inventory: two-minute whole-exchange deadline, 64 KiB stdout/stderr per-stream caps, fail-closed timeout/oversize handling, SSH disconnect and auth-resource cleanup, preserved verified target identity, and fresh host-key-verified reconnect. Follow-on read-only recovery is now bounded too: protected manifest read uses a two-minute whole-exchange deadline and 1 MiB + 4096-byte per-stream cap; live Master/SQLite inspection uses 60 seconds and a 16 KiB per-stream cap. These strict probes cover SSH channel creation, exec acknowledgement and command execution; timeout closes SSH, clears auth resources and marks the target disconnected without losing the verified host identity. Regressions include `TestInspectRemoteDeploymentManifestRejectsOversizedSSHOutput`, `TestInitialInstallRecoveryRejectsOversizedManifestOutput`, `TestMarkTargetDisconnectedOnTimeoutRetainsVerifiedIdentity` and `TestMarkTargetDisconnectedOnTimeoutDoesNotMutateReplacedTarget`.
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
