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

**Cross-repository Gate 0 supply-chain blocker — Agent PR #86:** The previously green Agent main-branch workflow [#49616282704](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49616282704) was a false green: Grant reported 0 packages scanned and its SPDX inventory contained one directory placeholder. The first PR #86 nested-module staging attempt correctly failed closed (expected 356 module packages, found 1) [#49619012629](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49619012629). Current Agent PR #86 head 316b2827bb50b92cde566f1b3ac536e8767cfe98 passed exact-head Go validation (including inventory regression tests) and Windows process-tree checks on push [#49623210758](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49623210758) and PR [#49623221429](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49623221429); both strict supply-chain jobs completed exact project/scanner module-version inventory checks and retained all reports, but correctly failed Agent DEC-086 license policy. Current artifact [16919452333](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49623210758/artifacts/16919452333) shows: Agent product dependencies 29/29 allowed; Syft scanner 297 total, 286 allowed, 11 denied; Grant scanner 268 total, 257 allowed, 11 denied; govulncheck binary dependencies 6/6 allowed. Both scanner reports deny the same ten MPL-2.0 packages (github.com/anchore/go-version, github.com/cyphar/filepath-securejoin, github.com/hashicorp/aws-sdk-go-base/v2, github.com/hashicorp/errwrap, github.com/hashicorp/go-cleanhttp, github.com/hashicorp/go-getter, github.com/hashicorp/go-multierror, github.com/hashicorp/go-version, github.com/hashicorp/golang-lru/v2, github.com/hashicorp/hcl/v2) and howett.net/plist under BSD-2-Clause-Views. Those expressions are absent from the strict Agent DEC-086 allow-list; no approved scanner-tool exception exists. Do not add allow-list entries or package ignores. PR #86 remains draft/open; the original zero-package scan is corrected, but the Agent scanner-tool license gate remains failed pending explicit owner disposition or a compliant scanner/toolchain. Agent runtime remains SSH-free and unchanged.

**Validation checkpoint:** Current Server PR #190 docs-only head `d2c5a9ce48d2b10e032882db1a24406ae3fe108e`: push [#49623513779](https://github.com/gitarman94/Euryphos/actions/runs/49623513779) passed all three jobs (Go validation, supply-chain, OpenSSH 10.6p1 interop); paired pinned-NATS [#49623536039](https://github.com/gitarman94/Euryphos/actions/runs/49623536039) passed. PR workflow [#49623536281](https://github.com/gitarman94/Euryphos/actions/runs/49623536281) has passed supply-chain and OpenSSH interop; Go/Chromium trust-lifecycle validation is still running. The runbook pins source/test candidate `8b15d3f5356bdd3829635dd82291d62f1dfc860e` and remains DRAFT. Hosted CI/fixtures do not satisfy workstation/installed-host qualification.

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


## 2026-12-15 continuation — P0-A installer serialization

A new implementation branch, `p0a-installer-serialization`, is based on the active P0-A PR head. The installer uses the non-blocking mutex `/run/euryphos-installer.lock` after root validation and the bounded native package-manager prerequisite step. Debian 13's sticky/world-writable `/run/lock` (1777) is not used. Install, reinstall, upgrade, restore, reset-password, and uninstall invocations share the lock. Symlinked, special and hard-linked lock paths fail closed; the regular lock file is owner-owned, single-link and mode 0600.

The first-install regression executes the production lock routine and now covers FIFO non-blocking rejection, hard-link rejection before chmod, actual `/run` placement, contention/release and mutex retention after the owner shell receives SIGTERM while a child operation continues. The main installer shell retains FD 9; audited synchronous children inherit the locked open-file description. Exact-head PR workflow #49640601812 passed for code/test head `273d75b2a3d000049ed4202f594f50c544b0b199`; push run #49640596401 was still in progress at this handoff update. This is CI only. P0-A remains open pending native supported-host qualification and runbook approval; Gate 0 and the Agent DEC-086 supply-chain blocker remain open.

Validation status at handoff: source changes and test additions committed to this branch; runtime execution on target Linux distributions and full integration/security suites remain pending CI/host execution.


## 2026-12-15 continuation — installer lock-path hardening

Server PR [#192](https://github.com/gitarman94/Euryphos/pull/192) remains draft/open and stacked on Server PR [#190](https://github.com/gitarman94/Euryphos/pull/190). The lock implementation now uses the root-owned `/run` parent (not Debian 13's world-writable `/run/lock`), rejects symlink/special/hard-linked paths before unsafe operations, verifies owner/type/single-link and mode 0600, and uses non-blocking acquisition. The regression exercises FIFO rejection, hard-link protection, actual `/run` placement and lock retention across owner-shell SIGTERM until a live child exits. P0-A remains open. Keep Gate 0 and Agent PR #86's strict DEC-086 supply-chain blocker open; no Agent runtime change or SSH behavior change is included.


## 2026-12-15 continuation — minimal-image installer lock prerequisites

Server PR #192 adds an automated seven-image CI matrix for the prerequisites required before the installer takes its mutex: Debian 13 slim, RHEL UBI 9/10 minimal, Rocky Linux 9/10 minimal and AlmaLinux 9/10 minimal. Each image must provide `flock` and `stat`, and demonstrate root-owned mode-0600 lock creation plus exclusive non-blocking contention behavior. The matrix is a guard against a bootstrap deadlock caused by depending on `flock` before package installation; it is not native Debian/RHEL host qualification. The latest exact-head run must pass all seven images before marking that CI criterion complete. P0-A remains open pending actual supported-host installer matrix and runbook review.


## 2026-12-15 continuation — minimal-image matrix test correction

The seven-image lock-prerequisite matrix's first run exposed a test-harness issue: the competing `flock` process inherited FD 9 from the owner shell, so its result was not a reliable independent-lock contention test. Debian 13 slim and Rocky Linux 9/10 reported success; four RHEL UBI/AlmaLinux entries reported a false-positive contender. The workflow was corrected to close FD 9 in a separate shell before probing the same lock. Corrected exact-head push/PR runs [#49632543154](https://github.com/gitarman94/Euryphos/actions/runs/49632543154) and [#49632557419](https://github.com/gitarman94/Euryphos/actions/runs/49632557419) are pending. Do not mark the matrix complete based on the first run; real Debian/RHEL host qualification remains separate.


## 2026-12-15 continuation — minimal-image lock dependency bootstrap

The first actionable image checks established that the default AlmaLinux 9/10 minimal and RHEL UBI minimal images omit `flock`, and minimal RHEL-compatible images provide `microdnf` rather than full `dnf`. The installer now has a narrowly scoped pre-lock dependency bootstrap: Debian may use APT to install only missing `util-linux`/`coreutils`; RHEL/Rocky/Alma with DNF uses the DNF transaction lock; RHEL/Alma minimal with microdnf installs `util-linux` and the DNF frontend required by the existing package adapter. All Euryphos release/config/data/identity/service mutations remain after acquisition of the shared, permission-checked, symlink-rejecting flock mutex. This pre-lock package-manager transaction is bounded to prerequisites and relies on the package manager's own transaction lock and repository signature verification; any failure aborts before Euryphos state mutation. The installer revision is `2026-12-15.3`. The test suite now executes the production helper with a mocked microdnf transaction; the seven-image CI matrix exercises real minimal-image package bootstrap and lock behavior. Latest exact-head validation is pending; this does not close the native Debian/RHEL host matrix or runbook review.


## 2026-12-15 continuation — Rocky minimal DNF prerequisite

Rocky Linux 9/10 minimal images already include `flock` but do not include the full `dnf` frontend used by the existing RHEL package adapter. The production prerequisite helper detects this separately and invokes `microdnf install dnf`; for minimal RHEL/Alma images lacking both it installs `util-linux` and `dnf`. The first-install regression now exercises both mocked production-helper paths, and the image matrix checks all required tools before validating the lock. The matrix test no longer skips DNF installation merely because `flock` is present. Exact-head CI is pending; no host qualification is claimed.


## 2026-12-15 continuation — seven-image prerequisite CI passed

All seven installer lock-prerequisite image jobs passed on the source/workflow head `c11f1ec8024c8dc31badf30d6110f0c018dfdf08` in PR workflow [#49634741771](https://github.com/gitarman94/Euryphos/actions/runs/49634741771): Debian 13 slim, RHEL UBI 9/10 minimal, Rocky Linux 9/10 minimal and AlmaLinux 9/10 minimal. The result covers availability after the pre-lock package bootstrap, DNF frontend provisioning where required, root-owned mode-0600 lock creation, and independent non-blocking lock contention. The workflow's Go validation and OpenSSH jobs were cancelled during later branch updates, so a new exact-head full validation run is required. This image result is not a native-host install/upgrade/recovery qualification. P0-A remains open pending full exact-head CI, actual supported Debian/RHEL host tests and runbook review.


## 2026-12-15 current checkpoint — installer lock prerequisites

The production installer has a bounded pre-lock prerequisite step for missing `flock`, `stat`, or RHEL-family `dnf`: Debian uses APT; RHEL/Rocky/Alma uses DNF when present or microdnf on minimal images. The only packages eligible for this transaction are util-linux, coreutils, and the DNF frontend. Package-manager transaction locking and repository signature verification remain enabled; all Euryphos release/configuration/database/identity/service/systemd changes remain behind the hardened Euryphos mutex. The runbook documents this boundary.

All seven minimal-image prerequisite jobs passed on PR workflow [#49635020958](https://github.com/gitarman94/Euryphos/actions/runs/49635020958), head `eebbd669a83ff8f548b961447cd548d2620f1b60`. Its full first-install regression job failed only in the newly added Rocky mock because the mock lacked its exported chmod path; the Alma/RHEL minimal bootstrap regression passed. That test fixture was corrected in commit `bad039ed92d5e54806150d70c33f3ae483202837`; a new exact-head full workflow is pending. Do not mark the suite green until that run completes. No native Debian/RHEL host qualification is claimed; P0-A remains open.


## 2026-12-15 authoritative checkpoint — Server PR #192 exact-head validation

Server PR [#192](https://github.com/gitarman94/Euryphos/pull/192), stacked on PR [#190](https://github.com/gitarman94/Euryphos/pull/190), is draft/open. The candidate implementation commit `7d4bef5d8d9a221251b5b731b4cbfd9447837772` passed complete exact-head GitHub Actions workflow [#49635655863](https://github.com/gitarman94/Euryphos/actions/runs/49635655863): all validate steps (Go tests/vet, first-install production-helper regression, Linux packaging, real pinned NATS mTLS/authorization integration, systemd recovery, DNF/APT/SELinux adapters, Server/PKI/Setup builds, Chromium/NSS ML-DSA trust lifecycle and Setup cross-compilation), checksum-pinned OpenSSH 10.6p1 hybrid KEX/composite-signature interoperability, supply-chain/SBOM/license/vulnerability scanning, and all seven Debian 13/RHEL UBI 9/10/Rocky 9/10/AlmaLinux 9/10 minimal-image prerequisite jobs.

The installer mutex implementation has the bounded pre-lock native package-manager exception for only missing `util-linux`/`flock`, `coreutils`/`stat`, and the full `dnf` frontend where `microdnf` minimal images require it. After prerequisites, the permission-checked, symlink-rejecting, non-blocking host-wide lock covers Euryphos mutations. The main installer shell retains FD 9 while synchronous child commands inherit the lock's open-file description; the new SIGTERM regression proves a surviving child keeps the lock until its operation ends. The first-install regression executes the production helpers for both microdnf cases plus lock contention, release, path and descriptor hardening.

The runbook `docs/INSTALLER_OPERATOR_RUNBOOK.md` now pins this exact candidate and remains DRAFT. This is hosted CI/container evidence only; no owner-workstation trust-store/restart qualification or actual disposable Debian 13/systemd/SELinux-Enforcing host run has occurred. P0-A remains open for supported-host installer-mode matrix, full clean-install/readiness/retry/recovery/reboot acceptance and runbook maintainer approval. #22 must pass before #53. Gate 0 remains open and Gate 1 blocked. Agent PR #86's strict DEC-086 scanner-tool license blocker remains separately open; do not weaken its allow-list or advance the cross-repository Gate 0 acceptance.


## 2026-12-15 authoritative continuation — Server PR #192 mutex security

Current Server branch state: PR #192 is draft/open, stacked on draft/open PR #190; source/test head `273d75b2a3d000049ed4202f594f50c544b0b199`. Its PR-triggered exact-head workflow [#49640601812](https://github.com/gitarman94/Euryphos/actions/runs/49640601812) passed Go tests/vet, first-install regression, Linux packaging, systemd recovery fixtures, package/SELinux checks, pinned NATS mTLS integration, Server/PKI/Setup builds, Chromium/NSS ML-DSA trust lifecycle, Setup cross-compilation, OpenSSH 10.6p1 hybrid/composite interoperability, supply-chain scanning and all seven minimal-image jobs. Push workflow [#49640596401](https://github.com/gitarman94/Euryphos/actions/runs/49640596401) was still running at this checkpoint; it must not be marked complete based on PR success.

The current mutex path is `/run/euryphos-installer.lock`; Debian 13's `/run/lock` is sticky/world-writable mode 1777 and is intentionally not used. Existing FIFOs/special paths are rejected before open, hard links are rejected before chmod and checked again after open, and the lock is owner-owned, single-link, regular and mode 0600. The main installer shell keeps FD 9 open; synchronous child operations inherit the locked open-file description so a surviving child retains the mutex after owner-shell SIGTERM. No detached/background operation was found in the installer or its sourced host helpers. Regression coverage directly tests that lifetime.

P0-A remains first. Native Debian 13/RHEL installer-mode and SELinux-Enforcing qualification, owner-workstation browser trust/restart qualification, and runbook maintainer approval remain outstanding. The runbook remains DRAFT; no owner/production execution is authorized. #22 must pass before #53. PQC Gate 0 remains open, Gate 1 blocked, and Agent PR #86's DEC-086 scanner-tool license blocker is unchanged. Do not weaken the allow-list or advance Agent/Gate1 work.
