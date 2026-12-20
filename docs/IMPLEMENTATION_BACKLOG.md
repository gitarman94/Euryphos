# Euryphos — Pending Work Queue

**Status date:** 2026-12-19

**Purpose:** This document contains only unfinished work. It is not a progress report, implementation inventory or CI diary. Completed tasks are removed from this queue; durable evidence belongs on the owning GitHub issue/PR. The current repository snapshot and the one next action belong in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md).

**Required reading:** [AGENTS.md](../AGENTS.md), [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md), then the owning issue/PR and referenced architecture document. At the beginning of every session, verify GitHub's live branch and PR state before selecting the first pending task.

## Execution rules

Every task must state: **Next action**, **Missing**, **Dependencies/owner**, **Relevant locations**, **Validation**, **Acceptance evidence**, and **Next task**. Do not add completed/implemented lists, historical CI runs, past commit narratives or status tables. Remove a task once its acceptance criteria are met. Do not ask the owner to repeat documented requirements. Do not advance a dependent phase to work around a blocker.

---

# 1. P0-A — Make the installer usable and qualify it

Stay on Server PR #192, stacked on prerequisite PR #190. Do not start Agent enrollment #53 before issue #22 passes.

## 1.1 Independent maintainer review of PR #190 and PR #192

**Next action:** Obtain review by a Server maintainer who is not the PR author. Review #190 at `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, then review #192 at the live PR head shown by GitHub (this handoff snapshot: `d3d0e4510a9c0d06ae71681de00880dcc922bdae`), based on that exact #190 head. The latest fully validated checkpoint is `25c82f061347655bda3810f18e0adc7331d200d7`; the last functional application/source-and-test change remains `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`. Commits after the functional change are documentation-only. Review the full live diff.

**Missing:** No independent submitted review. Both PRs remain draft/open; do not self-approve or infer approval from green CI.

**Review scope:** #190 TLS 1.3/hybrid PQC enforcement, TLS consumer inventory, OpenSSH hybrid KEX/composite host-user signature restrictions and downgrade rejection. #192 installer lock/mutation, package bootstrap, SSH host-key verification, source/installer digest pinning, privileged PKI proof custody/redemption, initial-CRL journal, restart/replay/tamper behavior, bearer framing/tmpfs storage, activation/rollback, active-installer inspection/recovery and clean-source Setup build provenance.

**Dependencies/owner:** Independent Server maintainer with repository access. Owner must arrange review; do not invent a reviewer.

**Validation:** Verify exact SHAs and tests. On `25c82f061347655bda3810f18e0adc7331d200d7`, push Go validation [#50480868400](https://github.com/gitarman94/Euryphos/actions/runs/50480868400) and PR Go validation [#50480872597](https://github.com/gitarman94/Euryphos/actions/runs/50480872597) both passed all 11 jobs; paired live Agent/NATS integration [#50480872562](https://github.com/gitarman94/Euryphos/actions/runs/50480872562) passed. Coverage includes Go tests/vet, supply-chain/SBOM/license/vulnerability checks, hybrid/composite OpenSSH, seven installer-lock images, clean-source Setup provenance, ML-DSA TLS/Chromium trust, Debian 13/systemd first install/readiness, Setup-over-SSH and induced SSH-loss/exact-host reconnect/read-only recovery. Current candidate [17307306960](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307306960) is source-pinned to `25c82f061347655bda3810f18e0adc7331d200d7`; its archive, internal and per-binary checksums, formats and Linux `-h` were independently verified, and CI verifies exact VCS revision with `vcs.modified=false`. Current live PR #192 head `d3d0e45` is documentation-only and has exact-head push Go [#50481852832](https://github.com/gitarman94/Euryphos/actions/runs/50481852832), PR Go [#50481856150](https://github.com/gitarman94/Euryphos/actions/runs/50481856150) and paired live-NATS [#50481856315](https://github.com/gitarman94/Euryphos/actions/runs/50481856315) validation passed. The validated Setup test-candidate artifacts listed below remain bound to the earlier `25c82f0` checkpoint and are not signed releases. These hosted tests do not replace independent review, workstation testing or full-system SELinux-Enforcing VM/bare-metal acceptance. Resolve blockers without weakening security checks.

**Acceptance evidence:** GitHub reviews on #190/#192, blockers resolved, exact reviewed SHAs and explicit approval.

**Next:** Finalize operator runbook against reviewed SHA.

## 1.2 Independent approval of the installer operator runbook

**Next action:** Independent reviewer examines `docs/INSTALLER_OPERATOR_RUNBOOK.md` at the exact PR #192 source/documentation head.

**Missing:** Runbook is DRAFT. Approval must cover workstation trust, destructive-action boundaries, stop conditions, hybrid SSH requirements, recovery, host qualification and fault injection.

**Dependencies/owner:** Task 1.1; independent maintainer, not the PR author.

**Validation:** Check every command/path against exact source; ensure no trust bypass, SELinux relaxation, installer-lock bypass or recovery-journal deletion.

**Acceptance evidence:** Explicit approval recorded on PR #192 and runbook approval register updated with reviewer/date/commit/scope. Keep DRAFT until then.

**Next:** Owner-workstation qualification.

## 1.3 Owner-workstation Setup trust and restart/reconnect

**Next action:** Run Setup trust lifecycle on the actual owner workstation/browser with the source-pinned candidate.

**Missing:** No owner-workstation record exists. Headless Chromium CI does not prove the real browser/OS trust manager, local PEM cleanup, SSH agent or restart behavior.

**Validation:** Import only temporary public Setup root after matching DER SHA-256 fingerprint; verify TLS 1.3 hybrid/ML-DSA; verify loopback-only listener; test PEM cleanup on normal and forced exit; remove trust entry and verify it no longer validates; connect to disposable Debian 13 using approved hybrid/composite SSH and exact host fingerprint; interrupt/restart Setup in initial-CRL journal flow; verify fresh proof rotation, no bearer persistence, same-host/account/fingerprint reconnect, correct reconciliation and no blind install replay.

**Dependencies/owner:** Tasks 1.2–1.3; actual owner workstation/browser and disposable target.

**Acceptance evidence:** Redacted OS/browser versions, Setup binary/source SHA, fingerprints, trust import/removal, restart/reconnect logs and pass/fail record on owning issue.

**Next:** Full-system Server qualification #22.

## 1.4 Full-system Server qualification — issue #22

**Next action:** Execute approved runbook on a disposable **full Debian 13 systemd VM or bare-metal host** with SELinux Enforcing. Containers, Proxmox LXC and isolated systemd fixtures are not substitutes.

**Missing:** No full-system target evidence for installed service accounts/permissions, SELinux labels/AVCs, real listener/network behavior, persistent state across reboot and full transaction recovery.

**Dependencies/owner:** Tasks 1.1–1.3; approved runbook; disposable VM/bare metal with snapshot/console recovery and package/GitHub access. Host executor must inspect SELinux, systemd, firewall, DNS and filesystem state.

**Required tests:**
1. Record image, kernel, architecture, disk/resources, `getenforce`, package versions, systemd and OpenSSH. Require Enforcing; never use permissive mode.
2. Validate TCP4 address assignment, Master HTTPS/NATS WSS ingress, port collisions, DNS A/SAN identity, firewall and outbound routes. Prefer NATS WSS TCP 443. On one IP, use a distinct non-80 Master port.
3. Run Setup over verified hybrid/composite SSH. Install Master + local SQLite + mandatory NATS. Verify source/installer digests, service accounts, protected files/keys, manifest, signed initial CRL #1 and SELinux contexts.
4. Activate NATS/Master mTLS only after exact fingerprint confirmation. Verify real listener TLS 1.3 hybrid group, authorized mTLS/ACL probe, `/api/ready` and `messaging=nats-mtls`. First-admin creation must stay blocked until readiness.
5. Inject unavailable broker, wrong fingerprints, failed mTLS/ACL, service restart failure and transaction interruption. Verify exact prior state restoration, protected pending journals, incomplete-rollback startup block and no early first administrator.
6. Drop actual Setup-to-OpenSSH TCP session during install. Verify durable `needs_inspection`, no blind replay, active-installer inspection refusal, exact-host-key reconnect and read-only inspection before further action.
7. Reboot with valid pending journal and separately malformed/insecure journal; verify recovery/fail-closed behavior. Perform actual reboot after successful install; verify services, NATS/Master readiness, SQLite integrity, certs/CRL, audit and primary admin.
8. Preserve redacted commands/logs, journals, SELinux AVCs, listener/TLS probes, before/after service state, rollback and reboot evidence.

**Acceptance evidence:** #22 records exact host/image/source SHA, completed matrix, SELinux Enforcing, all failure/recovery results and actual reboot/recovery. Independent maintainer reviews evidence. Container CI cannot close #22.

**Next:** Agent NATS enrollment qualification #53.

## 1.5 Agent enrollment and public WSS qualification — issue #53

**Next action:** Only after #22 passes, qualify Agent installation/enrollment on a separate disposable Linux host and verify external WSS ingress.

**Missing:** No full-system Agent installer/package result. Server host acceptance alone does not prove external reachability, public DNS/firewall routing or enrollment.

**Dependencies/owner:** #22 closed with accepted full-system evidence; Agent test host; public WSS DNS A/SAN/network route; Agent installer/operator access.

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

## 2.3 NATS-only transport retirement — Server issue #173 / Agent PR #87

**Next action:** Keep the paired implementation open; obtain independent review in the established order: Server #190, Server #192, then paired Server #194 / Agent #87. Do not merge or close #173 before review and owner/host acceptance.

**Missing:** No independent maintainer review is recorded. The installer operator runbook remains DRAFT/unapproved. Owner-workstation Setup trust import/removal, fingerprint verification and restart/reconnect evidence are pending. Full-system Debian 13/systemd VM or bare-metal qualification with SELinux Enforcing and actual reboot/recovery remains open under #22. External Agent enrollment #53 remains blocked behind #22. Owner decisions on CRL max-age and established-session behavior remain open under #107. Hosted systemd-container/CI success does not close owner-host gates.

**Dependencies/owner:** Preserve Server PR #194 (`6775c2e60a1c3365956059a3b42aa0f0b08c1d7a`) stacked on Server PR #192 (`d3d0e4510a9c0d06ae71681de00880dcc922bdae`), stacked on Server PR #190 (`9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`). Agent PR #87 remains paired at `4e5dbd6a35e71d60ac8c928ad1b9d134d390c26e`. Independent Server maintainer and owner-host/workstation access are external prerequisites; do not invent reviewer approval or host evidence.

**Relevant locations:** Server PR #194 and issue #173; Agent PR #87; Server `cmd/euryphos-server/main.go`, `main_test.go`, `.github/workflows/nats-agent-server-e2e.yml`, `cmd/euryphos-pki/retire_legacy_agent_config.go`, and `deploy/euryphos.service`; Agent `scripts/check-nats-only-transport.sh`, `.github/workflows/go.yml`, NATS enrollment/transport and `scripts/install.sh`; both repository handoffs and READMEs; Server issues #22, #53 and #107.

**Validation:** Server PR #194 exact head `6775c2e`: PR Go/security/installer workflow [#50505719008](https://github.com/gitarman94/Euryphos/actions/runs/50505719008) passed all 11 jobs, including Debian 13/systemd-container first-install/readiness, Setup-over-hybrid/composite-SSH, SSH-loss recovery, distro lock matrix, supply-chain and OpenSSH 10.6p1 hybrid/composite interop. Paired live-NATS Agent/certificate lifecycle [#50505718971](https://github.com/gitarman94/Euryphos/actions/runs/50505718971) passed with Agent PR #87 exact head `4e5dbd6`; Agent #87 PR/push Go runs [#50505021828](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50505021828) and [#50505016676](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50505016676) passed. Exact-source unsigned Setup test candidate [artifact 17316474131](https://github.com/gitarman94/Euryphos/actions/runs/50505719008/artifacts/17316474131) is pinned to `6775c2e`; it is not a signed release or owner-host qualification. Separately execute owner-workstation and full-system host matrices; hosted CI cannot satisfy them.

**Acceptance evidence:** exact paired source SHAs and passing CI; independent maintainer approvals in dependency order; operator-runbook approval; owner-workstation trust/restart/reconnect record; #22 full-system SELinux-Enforcing Debian 13/systemd record with actual reboot and recovery; #53 external enrollment record; and approved #107 CRL/session policy with tests. Keep #173 open until all applicable criteria are met.

**Next:** Complete the review sequence #190 then #192; review #194/#87 only after those prerequisites.

## 2.4 CRL freshness and established-session policy — issue #107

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

## 3.1 Dependency license gate and scanner toolchain — Agent PR #86

**Next action:** Keep Syft/Grant as the authoritative fail-closed gate. Obtain explicit security-owner disposition for the 11 denied scanner-tool dependencies; do not use the diagnostic go-licenses candidate as a replacement.

**Missing:** Product dependencies and scanner-tool dependency inventories still fail DEC-086. The diagnostic `go-licenses/v2@v2.0.1` candidate cannot report a known license result for 22 modules in the complete Go module graph. The authoritative scanner graphs retain 10 MPL-2.0 dependencies and `howett.net/plist@v1.0.1` (BSD-2-Clause-Views) as denied. No license exception or allowlist expansion is approved. Independent maintainer/security-owner review and owner disposition remain pending.

**Dependencies/owner:** Agent PR #86 (`fix/sbom-license-scan-20261215`), DEC-086 policy `.github/sbom-license-policy.yaml`, and Agent supply-chain workflow. Security owner approval is required before any scanner replacement or policy change. This work does not unblock or reorder Server #190 -> #192 -> #194.

**Relevant locations:** Agent `scripts/ci-sbom.sh`, `.github/workflows/go.yml`, `.github/sbom-license-policy.yaml`, `scripts/evaluate-go-licenses.sh`, `scripts/check-go-licenses-coverage.py`, `scripts/test-check-go-licenses-coverage.py`, Agent `LICENSE` (custom first-party EPUL 1.0), Agent `docs/PROJECT_HANDOFF.md`, and PR #86.

**Validation:** Agent source/test head `2b2f849079adfd702b3ca8934202bf7bb93cce40` exact-head push [#50566810459](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50566810459): Go/module/license-evaluator/transport tests, pinned-NATS bootstrap, vet, Linux/Windows/macOS builds, release packaging and Windows process-tree passed; supply-chain failed. The diagnostic scanner reported 22 modules without a package/license result across Linux/Windows/macOS: `github.com/chzyer/readline`, `github.com/google/go-cmp`, `github.com/google/pprof`, `github.com/ianlancetaylor/demangle`, `github.com/kballard/go-shellquote`, `golang.org/x/mod`, `golang.org/x/net`, `golang.org/x/sync`, `golang.org/x/term`, `golang.org/x/text`, `golang.org/x/tools`, `lukechampine.com/uint128`, `modernc.org/cc/v3`, `modernc.org/cc/v4`, `modernc.org/ccgo/v3`, `modernc.org/ccgo/v4`, `modernc.org/fileutil`, `modernc.org/gc/v2`, `modernc.org/opt`, `modernc.org/sortutil`, `modernc.org/strutil`, and `modernc.org/token`. The cache cleanup was corrected to handle read-only directories only within its private temporary tree; this exact run showed no cleanup permission errors. Strict Syft/Grant results: product 47 packages (17 denied, 30 allowed, 16 unlicensed); Syft scanner graph 297 modules (11 denied, 286 allowed); Grant scanner graph 268 modules (11 denied, 257 allowed); govulncheck graph 6/6 allowed. Reports artifact [17341388312](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50566810459/artifacts/17341388312), ZIP SHA-256 `caeb5a7e008a4f58a41fb5014429792528b2ed83206e0fc38f7e05c4ae19870b`. Docs-only Agent head `e16300502e230e5c5fbccac89d786ec492dd1726` has exact-head runs pending; update this record after their completion if it changes the outcome. The diagnostic result is a no-go for replacement, not an approval to narrow the selected module graph or waive any license finding.

**Acceptance evidence:** A DEC-086-compliant authoritative Syft/Grant result with no denied/unknown/unlicensed packages; exact full inventory and provenance; independent security-owner approval of any proposed scanner change or policy disposition. Existing findings remain visible until explicitly resolved.

**Next:** Continue to use the existing authoritative scanner gate; obtain security-owner disposition of the 11 scanner-tool denials and resolve all 17 denied/16 unlicensed product package findings without relaxing policy.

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
