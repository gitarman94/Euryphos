# Euryphos — Pending Work Queue

**Status date:** 2026-12-21

**Purpose:** This document contains only unfinished work. It is not a progress report, implementation inventory or CI diary. Completed tasks are removed from this queue; durable evidence belongs on the owning GitHub issue/PR. The current repository snapshot and the one next action belong in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md).

**Required reading:** [AGENTS.md](../AGENTS.md), [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md), then the owning issue/PR and referenced architecture document. At the beginning of every session, verify GitHub's live branch and PR state before selecting the first pending task.

## Execution rules

Every task must state: **Next action**, **Missing**, **Dependencies/owner**, **Relevant locations**, **Validation**, **Acceptance evidence**, and **Next task**. Do not add completed/implemented lists, historical CI runs, past commit narratives or status tables. Remove a task once its acceptance criteria are met. Do not ask the owner to repeat documented requirements. Do not advance a dependent phase to work around a blocker.

---

## Owner-directed sequencing update — 2026-12-21

Server PR #190 is merged to `main` as `b01436660bb398701aef135eeb3dd0265e383f25`; its exact-head Go, supply-chain, OpenSSH hybrid/composite and paired live NATS checks passed. P0-A PR #192 is merged to `main` as `ac9dc419aca4eb577fabba177a8d456b46a95dcc`; its source branch head was `cab0e433726fbc6137106346d9d468f0af6cba42`, with application/source checkpoint `fb829a5a1760c7d841981454899b30e2b79f3f39`. The immediately preceding code/test head `73932674dfb5f70c837529e7b79eaa6008f439a7` passed push Go [#50878086767](https://github.com/gitarman94/Euryphos/actions/runs/50878086767), PR Go [#50878094315](https://github.com/gitarman94/Euryphos/actions/runs/50878094315), paired live NATS [#50878094063](https://github.com/gitarman94/Euryphos/actions/runs/50878094063), supply chain, OpenSSH hybrid/composite and Debian 13/systemd Setup-over-SSH. The final commit `cab0e433` was documentation-only. Its exact tree was merged unchanged as `ac9dc419`; exact-head push/PR workflows #50887950269 and #50887958188 passed all jobs, including OpenSSH and Debian 13/systemd Setup-over-SSH. Post-merge validate, supply-chain, seven image jobs and NATS passed in #50888924750/#50888924722; OpenSSH and Setup jobs were cancelled by the following docs-only push, not reported as failures. The current docs-only main snapshot `6aed9fe9` passed NATS #50889258069; other duplicate jobs were cancelled.

**Next action:** owner-run the disposable P0-A alpha against merged `main`. First complete the actual workstation trust/restart/reconnect profile in Task 1.3, then the full-system Server install/activation/SELinux/reboot qualification in #22. Do not require these post-merge deployment tests as pre-merge conditions. This merged development increment is an alpha candidate, not production approval.

Only after #22 is accepted, exercise external DNS/firewall/routing and one, then five, separate Agents against that same co-located NATS service under #53. Gate 0 remains open and Gate 1 blocked. Independent source review and runbook approval are after alpha and required before release/production.

---

# 1. P0-A — Make the installer usable and qualify it

PRs #190 and #192 are merged. The remaining immediate work is the owner-controlled P0-A alpha in dependency order: actual workstation trust/restart, one disposable full Debian 13 systemd/SELinux-Enforcing Server under #22, then external Agent qualification under #53. Do not start #53 before #22 passes. The merged source implements direct NATS WSS ingress; #53 qualifies the real DNS/SAN, firewall/routing and separate-host Agent path. Issue #171 remains the broader cloud/distributed/HA profile workstream.

## 1.1 Independent maintainer review of PR #190 and PR #192

**Next action:** Deferred until after the first alpha feedback cycle. Independently review the merged #190 security/transport changes and the merged #192 installer/PKI/recovery changes at their exact merge/source SHAs before any release or production use. This review is not a prerequisite for merging the CI-green development candidate or running the owner-authorized disposable alpha.

**Missing:** No independent review is recorded. This does not block integration merge or owner-directed alpha. Complete it before release/production approval; do not self-approve or infer approval from green CI.

**Review scope:** #190 TLS 1.3/hybrid PQC enforcement, TLS consumer inventory, OpenSSH hybrid KEX/composite host-user signature restrictions and downgrade rejection, plus direct NATS WSS ingress identity/bind validation and numeric Master/NATS IP:port collision checks. #192 installer lock/mutation, package bootstrap, SSH host-key verification, source/installer digest pinning, privileged PKI proof custody/redemption, initial-CRL journal, restart/replay/tamper behavior, bearer framing/tmpfs storage, activation/rollback, active-installer inspection/recovery and clean-source Setup build provenance.

**Dependencies/owner:** Independent Server maintainer with repository access; owner must arrange review before release/production use. Do not invent a reviewer.

**Validation:** Installer/source-and-test head `fb829a5a1760c7d841981454899b30e2b79f3f39` passed push Go [#50835896804](https://github.com/gitarman94/Euryphos/actions/runs/50835896804), PR Go [#50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829), and paired live Agent/NATS lifecycle [#50835907796](https://github.com/gitarman94/Euryphos/actions/runs/50835907796). PR validation included tests/vet, builds, clean-source Setup, supply chain, hybrid/composite SSH, seven minimal-image lock prerequisites, Debian 13/systemd container install/readiness, Setup-over-SSH and SSH-loss/recovery. These are hosted CI/container results, not owner-workstation or full-system VM/bare-metal qualification.

The exact-source Setup candidate is [artifact 17453811376](https://github.com/gitarman94/Euryphos/actions/runs/50835907829/artifacts/17453811376), from PR run [#50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829). Source pin: `fb829a5a1760c7d841981454899b30e2b79f3f39`; GitHub archive digest `sha256:b8b8d9e61b302f22e84f5f0b6c2dd093bd7cce6bd540f145c5d42cb2066582cc`. Verify individual binaries using the embedded `SHA256SUMS`. The candidate is unsigned and alpha-test only; Linux amd64 is native, Windows/macOS are cross-compiled.

**Acceptance evidence:** Independent GitHub reviews of the merged #190/#192 source SHAs, resolution of review findings, explicit release/production approval, and retained exact-head validation/candidate provenance.

**Next:** Resume independent review of the merged #190/#192 source after the first alpha test report; complete before release/production.

## 1.2 Independent approval of the installer operator runbook

**Next action:** Deferred until after alpha. The runbook is now explicitly scoped for disposable alpha use; independent review and approval remain required before production operation.

**Missing:** Independent runbook review/approval is still outstanding for production use. Alpha testing is limited by the disposable-host scope and stop conditions in docs/ALPHA_TEST_PLAN.md.

**Dependencies/owner:** Independent maintainer and owner approval register, before release/production use. This review does not block integration merge or the documented disposable alpha.

**Validation:** Check every command/path against exact source; ensure no trust bypass, SELinux relaxation, installer-lock bypass or recovery-journal deletion.

**Acceptance evidence:** Before production, explicit approval must be recorded on PR #192 and the runbook approval register updated with reviewer/date/commit/scope. Do not call this alpha candidate production-approved.

**Next:** Owner-run workstation trust/restart alpha, followed by full-system Server qualification #22.

## 1.3 Owner-workstation Setup trust and restart/reconnect

**Next action:** Run Setup trust lifecycle on the actual owner workstation/browser with the source-pinned candidate.

**Missing:** No owner-workstation record exists. Headless Chromium CI does not prove the real browser/OS trust manager, local PEM cleanup, SSH agent or restart behavior.

**Validation:** Import only temporary public Setup root after matching DER SHA-256 fingerprint; verify TLS 1.3 hybrid/ML-DSA; verify loopback-only listener; test PEM cleanup on normal and forced exit; remove trust entry and verify it no longer validates; connect to disposable Debian 13 using approved hybrid/composite SSH and exact host fingerprint; interrupt/restart Setup in initial-CRL journal flow; verify fresh proof rotation, no bearer persistence, same-host/account/fingerprint reconnect, correct reconciliation and no blind install replay.

**Dependencies/owner:** Merged PR #192 and exact-source Setup candidate; actual owner workstation/browser; disposable target for the restart/reconnect portion. Independent review and production runbook approval are not alpha prerequisites.

**Acceptance evidence:** Redacted OS/browser versions, Setup binary/source SHA, fingerprints, trust import/removal, restart/reconnect logs and pass/fail record on owning issue.

**Next:** Full-system Server qualification #22.

## 1.4 Full-system Server qualification — issue #22

**Next action:** Execute the approved server-only runbook on one disposable **full Debian 13 systemd VM or bare-metal host** with SELinux Enforcing. This is the first owner test target: Master + local SQLite + mandatory co-located NATS, without a separate Agent. Containers, Proxmox LXC and isolated systemd fixtures are not substitutes.

**Missing:** No full-system target evidence for installed service accounts/permissions, SELinux labels/AVCs, real listener/network behavior, persistent state across reboot and full transaction recovery.

**Dependencies/owner:** Owner-workstation alpha acceptance in Task 1.3; current owner-authorized runbook; disposable VM/bare metal with snapshot/console recovery and package/GitHub access. Independent review and production runbook approval remain release/production gates, not prerequisites to this alpha. Host executor must inspect SELinux, systemd, firewall, DNS and filesystem state.

**Required tests:**
1. Record image, kernel, architecture, disk/resources, `getenforce`, package versions, systemd and OpenSSH. Require Enforcing; never use permissive mode.
2. Validate TCP4 host addressing, Master HTTPS, local native NATS connectivity on loopback:4222, direct NATS WSS binding to the selected local ingress IPv4:443, and Master/NATS IP:port separation. This #22 stage proves the Server's install/activation path; separate-host Agent reachability, DNS/firewall and NATS-only enrollment are qualified next under #53. The direct WSS binding code is already implemented in PR #192; do not add another broker server or expose native TCP 4222.
3. Run Setup over verified hybrid/composite SSH. Install Master + local SQLite + mandatory NATS. Verify source/installer digests, service accounts, protected files/keys, manifest, signed initial CRL #1 and SELinux contexts.
4. Activate NATS/Master mTLS only after exact fingerprint confirmation. Verify real listener TLS 1.3 hybrid group, authorized mTLS/ACL probe, `/api/ready` and `messaging=nats-mtls`. First-admin creation must stay blocked until readiness.
5. Inject unavailable broker, wrong fingerprints, failed mTLS/ACL, service restart failure and transaction interruption. Verify exact prior state restoration, protected pending journals, incomplete-rollback startup block and no early first administrator.
6. Drop actual Setup-to-OpenSSH TCP session during install. Verify durable `needs_inspection`, no blind replay, active-installer inspection refusal, exact-host-key reconnect and read-only inspection before further action.
7. Reboot with valid pending journal and separately malformed/insecure journal; verify recovery/fail-closed behavior. Perform actual reboot after successful install; verify services, NATS/Master readiness, SQLite integrity, certs/CRL, audit and primary admin.
8. Preserve redacted commands/logs, journals, SELinux AVCs, listener/TLS probes, before/after service state, rollback and reboot evidence.

**Acceptance evidence:** #22 records exact host/image/source SHA, completed matrix, SELinux Enforcing, all failure/recovery results and actual reboot/recovery. Independent maintainer reviews evidence. Container CI cannot close #22.

**Next:** After #22 host acceptance, qualify the direct NATS WSS listener already implemented in PR #192 from a separate Agent host under #53. Use one Server with co-located Master/SQLite/NATS; validate one Agent, then five Agents against that same broker. Full distributed/HA work in #171 is not a prerequisite.

## 1.5 Agent enrollment and public WSS qualification — issue #53

**Next action:** After #22's Server activation/host gate passes, install one Agent on a separate disposable Linux host and prove direct outbound WSS to the NATS listener configured by the merged Setup implementation. Then expand the same Server/NATS deployment to five separate Agents.

**Implemented:** The merged Setup source provides direct WSS configuration: Setup supplies one NATS DNS SAN and loopback plus selected ingress IP SANs; the helper validates the ingress IP is assigned locally and that Master HTTPS does not claim the same IP:443; NATS binds WSS directly to that ingress IPv4:443 while native NATS TLS remains loopback-only. This is a single broker on the Server host, not a remote NATS node.

**Missing:** Real full-system Server install/activation, external DNS/firewall/routing and separate-host Agent package/enrollment qualification. Existing live Server/Agent CI uses a loopback WSS fixture and does not prove the production interface path.

**Dependencies/owner:** #22 accepted full-system Server evidence; direct WSS code from PR #192; DNS A record and firewall/routing; separate Agent test host(s); Agent installer/operator access.

**Validation:** Standard install with restricted one-time credential; Agent creates private key locally; Server assigns UUID/cert; outbound per-device NATS WSS/TLS TCP 443; per-device ACL; wrong/copied credential rejection; retry/duplicate/disconnect/restart/renewal/revocation recovery; no Agent SSH; no HTTPS enrollment route/client/fallback. Proxmox LXC and AWS/Azure Debian VM results are separate target classes.

**Acceptance evidence:** #53 includes package/host identity, exact Server/Agent SHAs, WSS/TLS negotiation, enrollment/audit records, negative/retry/recovery outcomes and connectivity from outside Server host.

---

# 2. Security and transport work

## 2.1 PQC Gate 0 — Server issue #183

**Next action:** Complete cross-repository trust/TLS/SSH consumer inventory and resolve source-level gaps before installed-host Gate 0.

**Missing:** Reviewed inventory of TLS consumers/termination points, trust stores/system roots, MITM behavior, providers/runtimes, classical dependencies and approved exceptions.

**Dependencies/owner:** P0-A reviewed install candidate and host path; security/cryptographic reviewer; [CRYPTO_TRANSPORT_PROFILE.md](CRYPTO_TRANSPORT_PROFILE.md); Server #183 and Agent repository.

**Work:** Inventory Server UI/API, Setup local browser TLS, Master-to-NATS, Agent-to-NATS WSS, private server links, Setup SSH, package/update signing, PKI/CRL/recovery. Define direct-connection trust so unapproved enterprise roots/proxies cannot impersonate Server/NATS. Add wrong-SAN, unknown/substituted/expired/revoked and unapproved-termination tests. Verify TLS 1.3 approved hybrid group on every Euryphos TLS leg, including private links; reject TLS 1.2/classical-only/downgrade/fallback. Verify SSH KEX `mlkem768x25519-sha256` and composite `ssh-mldsa44-ed25519` signatures on supported endpoints. Record classical identity/signature dependencies; no live CA/device/NKEY/JWT/XKey migration without reviewed interoperability/rollback. Keep optional enterprise inspection disabled unless two-leg hybrid TLS, upstream identity, device-mTLS binding, scope/revocation/audit are approved.

**Acceptance evidence:** Reviewed inventory, negative source tests, runtime/provider results, workstation/host evidence and named/time-limited exception register. No FIPS/NIST/FedRAMP/CNSA 2.0 claims without separate validation/authorization.

**Next:** Gate 1 installed NATS WSS proof.

## 2.2 PQC Gate 1 — installed NATS WSS hybrid proof

**Next action:** Capture negotiated hybrid TLS 1.3 from installed Agent to installed NATS WSS/TCP 443.

**Missing:** Installed-host negotiation/downgrade, reconnect, restart, rotation/renewal/CRL and Windows/Linux performance evidence.

**Dependencies:** Gate 0, #22 and #53; pinned NATS and supported Agent builds.

**Validation:** Capture TLS version/group/peer/SAN/chain/auth; reject classical-only/TLS1.2; test reconnect, service restart, staged rotation, CRL update/revocation and reconnect-storm performance.

**Acceptance evidence:** Reproducible records from exact installed binaries/platforms, with no downgrade or alternate HTTP transport.

## 2.3 NATS-only transport cleanup — Server issue #173

**Next action:** Audit remaining Agent HTTP URL/client/config and every Server device-mTLS handler caller; remove only code proven unused.

**Missing:** Legacy Agent `ServerURL`/`AgentAPIURL`, HTTP request/client compatibility, installer/config remnants; Server device-mTLS listener/routes pending shared-handler caller audit.

**Dependencies:** Paired Server+Agent source audit; NATS WSS remains sole Agent management transport.

**Validation:** Search callers both repos; add route-absence/config-migration/no-HTTP-attempt/reconnect regressions; Go tests/vet, cross-builds, live pinned-NATS integration.

**Acceptance evidence:** Paired PRs, caller audit, route/compatibility absence tests and live integration.

## 2.4 CRL freshness and established-session policy — issue #107

### Dependency-ready consumer regressions — #181 / Agent #78

**Next action:** Validate and independently review the isolated current-main
`fix/crl-consumer-regressions-20261222` pair before transporting its tests into
#194 / Agent #87; do not wholesale-merge the stale CRL PRs.

**Missing:** Exact-head native Linux repeated consumer tests, both full suites/vet,
paired pinned-NATS results and independent review of the small Master extraction.

**Dependencies/owner:** Hosted native Linux executor; independent Server/Agent
maintainer. Owner freshness/session decisions and actual qualification hosts are
separate gates, not prerequisites for these existing-policy negatives.

**Relevant locations:** `internal/natsclient/crl_test.go`, Server
`cmd/euryphos-server/nats_crl_test.go`, `nats_pki_test.go`, `nats_auth.go`; Agent
`cmd/euryphos-agent/nats_crl_test.go`; paired regression PRs and #107.

**Validation:** `GOFLAGS=-mod=readonly go test ./internal/natsclient -count=10`;
both command packages `go test ... -run 'Test.*(NATS|CRL)' -count=1 -timeout=5m`;
new CRL regressions x10; both `go test ./... -count=1 -timeout=5m` and `go vet ./...`;
native Linux NATS 2.15.3 paired lifecycle tests with exact Agent source/binary.

**Acceptance evidence:** Exact Server/Agent SHAs, retained logs/exits/skips and
pinned-broker results on owning PRs/#107, plus independent review. A compile-only
Windows check is not execution of Linux identity tests or host qualification.

**Following task:** Reconcile separate serialization/runtime/heartbeat candidates;
preserve coverage during downstream #194/#87 cleanup. Policy/host gates below stay open.

### Owner policy and installed-host qualification

**Next action:** Obtain explicit owner decisions for maximum CRL age/refresh and how established sessions respond to revocation/CRL changes.

**Missing:** Exact policy not approved. Do not invent a 24-hour cutoff or equate retrieval failure with revocation.

**Dependencies:** Owner/security review; TLS/NATS consumer inventory from #183.

**Validation after decision:** Injected-clock boundary tests; fresh/stale/expired/unavailable/malformed/new CRL cases; active-session termination/reconnect; restart/reboot/recovery.

**Acceptance evidence:** Owner decision, cross-repository tests, live NATS tests and disposable-host results.

## 2.5 Certificate Recovery Safe Mode — issue #182

**Next action:** Complete protocol/threat-model design before implementing the recovery channel.

**Missing decisions:** Independent recovery credential; OS/hardware protection/fallback; rotation/revocation/emergency recovery; fixed permitted recovery actions; disabled/quarantined behavior; stale-CRL reporting; server freshness/session behavior coordinated with #107.

**Dependencies/owner:** Owner decisions and security review. Behavior is approved; mechanism is not.

**Validation after decision:** Separate recovery authentication; persistent Normal → Safe Mode → Recovery Pending → certificate installed/proved → Normal; no ordinary jobs/policies in Safe Mode; replay/duplicate/race/restart/offline-week tests; Linux root/Windows SYSTEM storage.

**Acceptance evidence:** Reviewed protocol/threat model, adversarial cross-repository tests and native platform qualification. No remote shell or policy/job bypass.

---

# 3. Agent and product work

## 3.1 Agent software supply-chain license gate — Agent PR #86

**Next action:** Find a compliant scanner/toolchain for Agent PR #86 or obtain explicit owner disposition; do not modify Agent DEC-086 without authorization.

**Missing:** Agent PR #86 remains open/draft. The tested source/CI code commit is `3478556eec382e9722ab0dccf3e2f8979a485291`; subsequent documentation-only merge commit `852931a3f451cf1f1ec614057eacd3604c43265e` synchronizes the Agent main handoff into the feature branch. Exact-head workflow [#50646176156](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50646176156) passes Agent validation and Windows process-tree checks but fails the authoritative Syft/Grant license-policy step. The diagnostic go-licenses candidate also fails its full-module-graph coverage requirement: 22 module paths have no package/license result. It cannot replace the current scanner gate.

The scanner-output isolation defect was fixed in the current PR head: the candidate binary/reports now live outside the Agent repository, preventing `syft dir:.` from misclassifying scanner dependencies as product dependencies. The new path-isolation regression passes. The current Agent product graph is **29/29 allowed** and govulncheck is **6/6 allowed**. The Syft scanner graph is **297 packages / 286 allowed / 11 denied**; Grant is **268 / 257 allowed / the same 11 denied**. The denied set remains ten MPL-2.0 dependencies and `howett.net/plist@v1.0.1` with BSD-2-Clause-Views. No new license allowance, package ignore or policy exception is approved. Exact reports: supply-chain artifact [17373793612](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50646176156/artifacts/17373793612), candidate artifact [17374012908](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50646176156/artifacts/17374012908).

**Dependencies/owner:** Agent PR #86; owner license disposition or an independently validated, checksum/provenance-verified compliant scanner/toolchain. This item does not supersede P0-A or unblock Agent enrollment #53.

**Validation:** Preserve exact Agent and per-scanner module/version parity; enforce DEC-086 with unknown/unlicensed/denied packages failing closed; verify scanner checksums/provenance, vulnerability scans, builds and zero-package/incomplete-inventory rejection on the exact candidate head. Do not use incomplete package scans or count `continue-on-error` diagnostic candidate execution as policy acceptance.

**Acceptance evidence:** Clean compliant scan of the Agent product and selected scanner-tool dependencies, exact Agent SHA and retained SBOM/license/vulnerability reports; or explicit owner disposition recorded with scope and rationale. Do not add package ignores or copy Server license allowances.

**Next:** Agent encrypted operational database work, subject to its documented schema/key and policy dependencies.

## 3.2 Agent encrypted operational database

**Next action:** Specify schema/persistence for operational data that must survive disconnect/restart, then implement a bounded slice.

**Missing:** Normalized policy/evaluation tables, Question/query answers, command/task output, inventory changes, acknowledgements, pending transmissions and durable results in Agent encrypted local SQLite. Install XML config is separate; XML schema/migration from JSON remains undecided.

**Dependencies/owner:** Encryption/key design, schema migration and approved policy semantics. Do not choose a policy runtime here.

**Validation:** Atomic/crash-safe writes, corruption, restart/reboot, migration, key rotation/recovery, disk bounds, Linux/Windows key protection and no duplicate result delivery.

**Acceptance evidence:** Cross-platform tests and disposable-host evidence; document root/SYSTEM trust boundary.

## 3.3 Inventory and logical check-in

**Next action:** Define default device-information payload and change-notification contract, then implement next NATS event/consumer slice.

**Missing:** Broad OS-specific facts, core-field change events, certificate renewal status, queued-result reconciliation, event sources and durable result persistence.

**Dependencies/owner:** Approved field/freshness definitions and Agent NATS contract. Keep installed software/performance outside core device row.

**Validation:** Schema/privacy, bounded payloads, event dedupe/replay, reconnect delivery, Linux/Windows fact-source tests.

**Acceptance evidence:** Real records and freshness/change timestamps; not mock-only.

## 3.4 Policy language, evaluator and execution context

**Next action:** Obtain owner decisions before implementing code execution or policy enforcement.

**Missing decisions:** Language/runtime, signer/publisher trust, trigger catalogue, service-start skip, event scheduling, service vs logged-in-user context, no-user/multiple-session behavior, conflict/precedence, validate-only vs remediate, rollback/withdrawal and resource limits.

**Dependencies/owner:** Explicit owner approval and security review. Snapshots may be stored/synchronized but must not be executed.

**Acceptance evidence:** Approved versioned policy contract/threat model and Linux/Windows tests for signing, authorization, execution context, resources, restart, conflicts and rollback.

## 3.5 Job/action safety and patch lifecycle

**Next action:** Define per-operation idempotency/retry classes and first approved patch workflow.

**Missing:** Uncertain side-effect handling, staged rings, maintenance windows, approval, pause/stop, platform verification and rollback.

**Dependencies:** Per-action approval/RBAC; package source/signature policy; platform matrix.

**Validation:** Duplicate delivery, stale claim, crash/restart, reconnect, cancellation, rate/concurrency, maintenance windows and per-device outcomes.

**Acceptance evidence:** Live NATS workflows and supported Linux/Windows host runs.

---

# 4. Deployment, persistence and scale

## 4.1 Linux distribution and Windows qualification

**Next action:** Qualify each declared platform/release/architecture as its own install, update, repair, rollback, uninstall and recovery target.

**Missing:** Full Debian 13 first; RHEL 9 SELinux Enforcing; then RHEL 10, Rocky 9/10, AlmaLinux 9/10. Agent Windows 10+/Server 2016+ native service, key protection, WSS and update lifecycle. Arch/Fedora families require declared release matrix.

**Dependencies:** #22 primary Server result; platform machines and support decisions.

**Validation:** Install, silent deployment, boot, upgrade, interrupted update, rollback, uninstall, AVC review, cert/NATS health and data preservation. LXC/cloud runs are separate classes.

**Acceptance evidence:** Per-image report with OS, architecture, policy, SHA, commands, logs and results.

## 4.2 Backup, restore and retention

**Next action:** Implement WAL-safe SQLite backup/verified restore and a documented restore drill.

**Missing:** Config/certificate references, encryption/key custody, schedule/retention/destination and restore evidence.

**Dependencies/owner:** Server at-rest/backup policy; Maintenance API/UI.

**Validation:** Restore known deployment; validate schema, admins, devices, jobs, certs, CRL references and audit; interrupted restore/rollback; preserve current state under historical retention.

**Acceptance evidence:** Repeatable restore report on disposable Debian 13.

## 4.3 Database maintenance and archival

**Next action:** Decide retention categories and implement bounded SQLite maintenance.

**Missing:** Retention exceptions/default, archive format/checksum/verification, integrity/WAL monitoring, maintenance ownership and audit.

**Dependencies/owner:** Retention/archive decisions; DB safety design.

**Validation:** Bounded batches, disconnected device retention, active jobs, restart, integrity and disk pressure.

**Acceptance evidence:** Deterministic tests and restore-verified archive samples.

## 4.4 JetStream and package content

**Next action:** Design migration from transient Core NATS notifications to approved durable messaging.

**Missing:** JetStream business streams/consumers for durable instruction/ack/result, and Object Store/chunking for immutable packages.

**Dependencies/owner:** Stream/retention/replication decisions; preserve SQL transaction authority and encrypted Agent journal.

**Validation:** Lost ack, duplicate, expiry, restart, redelivery, consumer reconfiguration, broker loss, storage limit and package integrity.

**Acceptance evidence:** Live Server+Agent+JetStream integration and recovery/resource measurements.

## 4.5 Remote component placement and HA — issue #171

**Next action:** Design one independently deployable role at a time; do not expose unimplemented topology in Setup.

**Missing:** Remote SQL backend/dialect layer; separated/multiple NATS; topology-aware installer; multi-Master shared state/leases; cluster/routing; load balancer/failure domains and distributed recovery.

**Dependencies/owner:** Backend/topology decisions; identity/health/upgrade/rollback/recovery per role.

**Validation:** Placement matrix, DNS/SAN/port, TLS trust, partial failure, upgrade ordering, node loss, split brain and recovery.

**Acceptance evidence:** End-to-end install/upgrade/rollback per selectable topology. Current selectable profile remains one host with SQLite+NATS until then.

## 4.6 Performance and capacity

**Next action:** Define repeatable baseline workload and SLOs before tuning.

**Missing:** Endpoint targets beyond >1M objective, host sizing, event/telemetry rates, latency/availability goals, NATS/storage model and measurements.

**Dependencies/owner:** SLO/platform/topology decisions; supported profile and observability.

**Validation:** Stepwise 10k, 50k, 100k, 300k, 500k and 1M+ loads where possible; measure CPU, memory, FDs, TLS/WSS, throughput, reconnect storms, p50/p95/p99, DB contention, NATS queues and recovery.

**Acceptance evidence:** Reproducible manifests/raw data/bottleneck analysis and rerun regression. >1M is not a capacity claim.

---

# 5. Owner decisions required before dependent implementation

These are decisions to obtain, not engineering assumptions to invent:

| Decision | Required resolution | Blocks |
|---|---|---|
| CRL freshness/session policy | Max accepted CRL age/refresh; established-session response to revocation/CRL change | #107, PQC Gate 0, Safe Mode |
| Recovery identity | Independent credential, OS/hardware protection, rotation/revocation, emergency recovery and fixed actions | #182 |
| Policy engine | Language/runtime, signing, triggers, execution identity, conflicts, validation/remediation and rollback | Policy evaluation/execution |
| Instruction signing | Key custody, issuance approval, rotation/recovery and offline verification | Signed instruction/update lifecycle |
| Bootstrap credential | Reuse/scope, rotation/overlap, rate limits, abuse controls and quotas | Enrollment hardening |
| Action approval/RBAC/identity | Per-capability permissions, second-person approval, MFA step-up, waiver, SSO/directory integration | Privileged action/admin |
| Data at rest | Server SQLite/backup encryption, key custody, volume/database encryption and restore | Sensitive deployment |
| Configuration format | Agent XML schema/versioning/migration from JSON | Installer/config compatibility |
| External database | Vendor/version, driver/license, dialect/schema/transaction/backup | Remote SQL/#171 |
| Group reconciliation | Default refresh, retry, stale/unknown semantics | Group refresh |
| Location/GPS | Default collection, consent/privacy and local-vs-remote precedence | Location feature |
| Assurance/SLOs | Formal assurance profile, module validation, numeric availability/performance SLOs | Release assurance/capacity |

Do not turn an unresolved row into a default without owner approval.

---

# 6. Non-negotiable constraints

- Current selectable Server profile is one host: Master + local SQLite + mandatory NATS. Unsupported separated roles, multi-NATS, multi-Master, clustering and HA stay disabled in Setup.
- Agent management is outbound per-device NATS WSS/TLS on TCP 443. No Agent HTTPS enrollment/management fallback. Agents never use SSH.
- SSH is only workstation Setup → Server infrastructure installation/maintenance. Require hybrid ML-KEM/X25519 KEX and composite ML-DSA/Ed25519 host/user signatures; reject classical-only fallback.
- Require TLS 1.3 with approved standardized hybrid key establishment on every Euryphos TLS leg, including private/inter-server links. No downgrade, silent fallback or unapproved termination.
- TCP4 preferred. NATS WSS uses dedicated ingress IPv4/TCP 443. Master and NATS share TCP 443 only on distinct local IPs; one-NIC layouts use distinct IP aliases or a distinct Master port.
- Private keys stay on destination hosts. Never copy private keys between workstations/server nodes.
- No live CA/device/NKEY/JWT/XKey identity migration without reviewed interoperability and rollback.
- Agent Linux service identity is root; Windows is SYSTEM. Agent operational data is encrypted locally; encryption does not protect against a privileged local administrator.
- Do not execute Policy definitions until policy semantics and execution security are approved.
- No general remote shell, arbitrary relay/proxy or broad software distribution without explicit approval.
- No FIPS, FedRAMP, NIST, CNSA 2.0, zero-downtime or endpoint-capacity claim without the corresponding independent evidence.
- macOS Agent support remains deferred.

## Supporting records

- [Project Handoff](PROJECT_HANDOFF.md): exact live branch/PR snapshot and one next action.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact TLS/SSH algorithms, trust inventory and PQC closure criteria.
- [Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md): workstation/host procedure; DRAFT until independently approved.
- Server issues: [#22](https://github.com/gitarman94/Euryphos/issues/22), [#53](https://github.com/gitarman94/Euryphos/issues/53), [#107](https://github.com/gitarman94/Euryphos/issues/107), [#108](https://github.com/gitarman94/Euryphos/issues/108), [#171](https://github.com/gitarman94/Euryphos/issues/171), [#173](https://github.com/gitarman94/Euryphos/issues/173), [#182](https://github.com/gitarman94/Euryphos/issues/182), [#183](https://github.com/gitarman94/Euryphos/issues/183).
- Agent repository: [Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent), including PR #86 for its scanner-license gate.
