# Euryphos — Implementation Backlog

**Purpose:** Consolidated inventory of work required to deliver Euryphos. This backlog is both the long-range work inventory and the source of truth for selecting the next dependency-ready milestone. Execution follows the milestone operating model below.

**Status date:** 2026-12-02  
**Server repository:** `gitarman94/Euryphos`  
**Agent repository:** `gitarman94/Euryphos-Agent`

## Owner approval and decision-status rules

This document set distinguishes project-owner decisions from observed code and assistant proposals. Use these labels consistently:

- **OWNER-APPROVED** — explicitly directed or confirmed by the project owner. Preserve the wording and scope; do not silently widen it.
- **CURRENT IMPLEMENTATION — NOT PRODUCT APPROVAL** — factual description of code/configuration that exists today. Its existence does not mean the owner approved it as the final design or policy.
- **PROPOSED — NOT APPROVED** — an assistant recommendation or design option. It must not be implemented as a product decision until the owner approves it.
- **OPEN OWNER DECISION** — a material choice that requires an answer from the owner before implementation or rollout.
- **SUPERSEDED** — a previous assumption or implementation choice that no longer represents the agreed direction.

No assistant-created default, security policy, architecture choice, protocol, port, retention period, platform support claim, licensing interpretation, or customer-visible behavior becomes approved merely because it was coded, merged, documented, or passed CI. Existing implementation is evidence of current behavior, not evidence of owner approval. Ask before crossing a material decision boundary. Do not infer approval from silence or from a request to continue with unrelated work.

For every material decision, record: a short ID; status; the owner's answer (or the proposal and why it is proposed); affected server/Agent components; resulting defaults and permitted overrides; security/operational consequences; and the milestone that implements and qualifies it. If the decision is open, keep the implementation or production rollout blocked at that boundary while continuing unrelated dependency-ready work.

## How to use this document

- This file records **what remains to be implemented**, not claims that it already exists.
- The [Project Handoff](PROJECT_HANDOFF.md) is the authority for detailed architecture decisions, current source paths, API contracts, constraints and validation history.
- Work in small, outcome-based milestones. Each milestone should deliver one independently verifiable behavior or one qualification gate, with its own scope, dependencies, acceptance criteria, tests and safety boundaries. Group only changes necessary to deliver that same outcome.
- Continue through all safe, dependency-ready subtasks in the approved milestone without waiting for approval after each small task. Stop only at a milestone boundary, a material product decision, a missing external prerequisite, or a safety/validation blocker.
- Mark an item implemented only when code, tests and required documentation are present. Track CI validation and real-target qualification separately; neither substitutes for the other.
- Keep the README concise. Do not create another roadmap/status document that duplicates this backlog.

## Operator experience and workflow simplification

**OWNER-DIRECTED PRODUCT REQUIREMENT:** The system must be straightforward to install, secure, connect, operate and maintain. Internal complexity may exist in the implementation, but routine administrators should not have to understand or configure it.

The primary operator journey is:

1. **Install:** Setup installs the server and verifies host prerequisites.
2. **Secure:** Setup accepts a trusted HTTPS certificate or generates a self-signed server certificate. It establishes the initial server identity and provides clear trust instructions.
3. **Connect:** Install Agents using the server's HTTPS address; approve pending devices in the Server Console.
4. **Manage:** Use the Server Console for devices, inventory, groups and supported endpoint actions.
5. **Maintain:** Use Server Maintenance for accounts, settings, certificate status/replacement, server health and backups. Use Setup for installation, repair and deployment-level upgrades.

### Documentation and UI acceptance criteria

- README files explain the product and the normal five-step journey; they do not duplicate engineering history.
- The lifecycle document starts with a plain-language operator overview and one simple end-to-end diagram. Detailed internal diagrams follow as an engineering reference.
- The certificate guide clearly separates the server HTTPS certificate from per-device identity certificates.
- Setup presents a guided path with sensible defaults and validates prerequisites before making changes.
- Do not expose unimplemented or unapproved infrastructure choices as selectable options. In particular, do not imply that clustering, remote database engines or persistent Agent NATS transport are available.
- Keep internal services, queues, database tables, API routes and certificate-signing internals out of routine operator workflows.
- Every error shown to an operator should state what failed, whether the system remains safe/available, and the next corrective action.
- Destructive or security-sensitive changes must show their impact, require explicit approval, be audited and provide a tested recovery path.
- Routine server certificate replacement must be possible without reinstalling the server.
- Keep the implementation backlog as the authoritative work list. Do not create duplicate roadmaps or status documents.

### Implementation work created by this requirement

- [ ] Map the current installer, Setup, Main Console and Maintenance UI to the five workflows; remove duplicate or confusing paths.
- [ ] Enforce HTTPS-only from first launch and remove TCP 80 and all HTTP exceptions, including loopback health checks and Setup handoffs.
- [ ] Implement guided initial certificate import or self-signed generation, explicit trust establishment and clear failure messages.
- [ ] Implement safe routine server-certificate replacement with validation, staging, activation, verification, audit and rollback.
- [ ] Align Agent installer prompts and trust provisioning with the same HTTPS-only workflow.
- [ ] Validate the complete journey on the Debian 13 reference deployment and at least one real endpoint before calling it qualified.

## Milestone operating model

The delivery unit is a **small, independently verifiable milestone**. The goal is to increase completed, reviewable outcomes without creating oversized PRs or fragmenting work into trivial edits.

1. **One primary outcome per milestone.** Deliver one behavior, one platform-specific gate, or one tightly bounded operational result. Do not combine multiple operating systems, install plus upgrade plus restore, or code implementation plus unrelated live-host qualification.
2. **Keep necessary work together.** Include production code, focused success/failure tests, required CI/static guards, and documentation needed for the same outcome. Do not create separate PRs for individual test files or documentation edits that belong with the implementation.
3. **Use one focused branch and PR per milestone.** A PR may touch several files when required, but must remain reviewable as one coherent change. Split when a separate platform, lifecycle phase, external prerequisite, failure boundary or operator approval is involved. Avoid unrelated refactoring.
4. **Separate implementation from qualification.** CI and reproducible automated tests validate code. Disposable-host qualification validates actual OS/service behavior. Track these separately; do not hold completed CI work open because a separately gated VM is unavailable.
5. **Keep external prerequisites out of the critical path where possible.** Record missing VM access, release approval, credentials or console access explicitly. Continue dependency-ready code/tests that do not require the missing prerequisite; do not substitute mocks for real-host evidence or claim qualification.
6. **Validate at the PR boundary.** Run focused checks while developing, then the required complete CI workflow on the final PR head. Fix failures before merging. Do not rerun expensive suites for unrelated documentation-only edits unless the workflow requires it.
7. **Close with evidence and move on.** Update this backlog and the Project Handoff with the result, merge commit, CI links, remaining gates and next small milestone. Keep README updates concise. Once a milestone passes its acceptance criteria and is merged, select the next dependency-ready milestone without waiting for another instruction.
8. **Report maturity accurately.** Keep implemented, tests passed, CI passed, disposable-target qualified and production-ready as separate states. Never infer one state from another.
9. **Preserve project constraints.** Go-first implementation, SQLite direction, Debian 13 reference deployment, separate agent repository, no required Docker Compose, no broad host OS/package upgrades, no unapproved live/destructive changes, and explicit rollback/recovery remain mandatory.

Split a milestone when its acceptance criteria require a different OS image, lifecycle operation, approval, or external environment. Do not split a coherent implementation merely to reduce its file count. Select the next milestone by dependency and risk, not by the largest unchecked section.

## Current execution checkpoint — 2026-12-02

- **P1.7.2.4a.1 merged:** PR #42 (`c56d06572ba34c2d9bdaab84e12067a6ded24a83`) adds prepublication SLSA verification for all four Linux release artifacts and `SHA256SUMS`; PR-head validation runs #46873007453 and #46872981409 passed, and post-merge `main` run #46873868708 passed. Remaining release work is split into 4a.2 (approved published release verification) and 4a.3 (disposable RPM artifact-consumption smoke).
- **Milestone model updated:** PR #43 merged at `66fdd70c41abddc1cc740ed1b089f686ae05f6e0`; smaller qualification gates and the one-outcome-per-milestone rules are now canonical. PR validation #46874230639 and post-merge `main` validation #46875156557 passed.
- **Agent P5.1.1 merged in companion repository:** Euryphos-Agent PR #1 merged at `9d57a668bead19e21d12d4258489d2140430d1aa`; HTTPS is the agent runtime default, HTTP requires a persisted local exception, and API redirects are not followed. Agent PR validation #46876173692 and post-merge `main` run #46876430949 passed. This is scheme/downgrade hardening, not device mTLS or real endpoint qualification.
- **Agent P5.1.2 merged:** Euryphos-Agent PR #2 merged at `f2ca1b4305909c38a98584e38a8d5a6f95e3fada`; optional customer CA trust bundle support is bounded, validates CA signing certificates and file safety, appends to system roots, and retains certificate-chain and hostname verification. TLS integration tests and tests/vet/Linux/Windows/macOS builds passed; post-merge `main` run #46877805329 passed.
- **Agent P5.1.2a merged:** Euryphos-Agent PR #3 merged at `68e806165104b099b844cbe93f4087f84772eb7c`; Linux first enrollment now accepts `--server-ca-file` or `EURYPHOS_SERVER_CA_FILE` and writes the path before credentials are sent. It preserves existing CA configuration for incomplete enrollment and rejects misuse during upgrade/repair. Latest PR-head push/PR validation runs #46878627957 and #46878639629 passed; post-merge `main` run #46878835211 passed.
- **Agent P5.1.3a merged:** Euryphos-Agent PR #4 at `7f9888e962fa2525ef210cf5fb685056e2ec2fbd` creates and protects the Linux endpoint P-256 key and exact device-URI CSR. Final push/PR runs #46880842609/#46880847732 passed; post-merge `main` run #46881117069 passed.
- **P5.1.3b merged across both repositories:** Euryphos server PR #46 merged at `12c3cbb9920abe5e03c92166652e0c416560c65a`; Agent PR #5 merged at `5f66946de4eedbe9a1ee8bee42a5f8208946795d`. The approved device submits its CSR using its existing bearer credential over HTTPS; the server validates against the server-assigned device ID and protected issuing intermediate, stores public certificate/metadata, and returns the same certificate for exact retries. The agent validates the issued leaf/intermediate against its local P-256 key and stores the public chain separately. Server push/PR workflows #46885323497/#46885337755 passed; Agent push/PR workflows #46884539366/#46884798020 and post-merge `main` #46885041518 passed. Server post-merge run #46885718604 passed.
- **Server P5.1.3c1 merged:** PR #49 at `f37a7fb06c1db2c87e4ada01b589ca8d4b870565`; the opt-in dedicated Agent API mTLS listener uses `:8443`, a protected `agent` service identity, verified client certificates, exact URI/device/certificate DB binding and current CRL enforcement. The implementation branch passed 31/31 push CI steps (#46890065233). The listener remains disabled by default.
- **Agent P5.1.3c2 merged:** Euryphos-Agent PR #9 at `eef93ede1b3841c04cf8e1486b0012b161ecab8d`; dedicated mTLS routing, certificate/key validation at each handshake, no bearer header and no bearer fallback when configured. Agent CI #46899659093 and #46899659223 passed tests, vet and Linux/Windows/macOS builds.
- **P5.1.3c3 integration harness CI-passed:** server `TestDeviceMTLSListenerPerformsRealTLSClientAuthentication` passed as part of server CI #46901226560. Agent live qualification harness merged in PR #10 at `eccb391b522f113f23d393b476156eea73bb6c0`; Agent CI #46900877581 and #46900879304 passed. Actual disposable Debian 13 CT execution remains pending.
- **Server P5.1.3d1 merged:** PR #50 at `122f19d3e1a8adc99c41c81f04d727eaa5f1192d`; adds schema version 16 staged rotation records and an mTLS-authenticated renewal route. An approved device may renew within 30 days of expiry; exact CSR retries are idempotent, competing staged CSRs are rejected, and the active identity remains unchanged. The replacement must outlive the active certificate's recorded expiry. Push/PR CI #46951053165/#46951070650 passed on head `f077df5f725418267abc5edbf965362cba0d72d5`.
- **Remaining P5.1.3c3:** execute the valid, bearer-only, missing, wrong-device, pending, merged, expired and CRL-revoked cases on a disposable Debian 13 CT; verify browser HTTPS and Setup remain unaffected. Keep the listener disabled for live fleets until this passes.
- **Agent P5.1.3d1a staging:** open Euryphos-Agent PR #11; current head `d6c72695d9b7b030e5dff4365db6002b441ccbc3`. Push CI #46953380527 and PR CI #46953396745/#46953396824 passed tests/vet and Linux/Windows/macOS builds. The PR is not merged yet.
- **Next P5.1.3d work:** implement proof-of-possession activation with overlap and rollback; then old-certificate revocation and scheduled CRL publication. Add fleet certificate-expiry alerts, administrator recovery for expired/lost credentials, staged-rotation status/reconciliation, and native Windows/macOS key storage. See [certificate renewal flow and gap audit](CERTIFICATE_RENEWAL_FLOW.md).
- **Cross-repository enterprise-readiness audit:** server inventory, groups, job queue/claims, audit, Setup, SQLite and PKI/SELinux foundations are present. The companion agent remains early-stage: only inventory refresh and service control have actual executors; patch/software/configuration/reboot/update actions are not implemented. No real Linux/Windows end-to-end qualification or production release exists. **CURRENT IMPLEMENTATION ON MAIN — SECURITY GAP against DEC-052:** browser HTTPS is opt-in and the separate compatibility API listener (default port 80) remains plaintext. The remediation is being developed in P1.6.5.1 on a separate branch and is not part of main until reviewed and merged. Device traffic uses unique device mTLS certificates when the dedicated `agent_api_url` is configured; legacy bearer transport remains the default until the end-to-end rollout gate is complete. Do not deploy this listener configuration; remove plaintext ingress before production. See the cross-repository audit in the Project Handoff.


- **P1.6.5.1 mandatory HTTPS ingress — implementation branch, not merged:** `feature/p1-6-5-1-mandatory-https-ingress`. The server now has a single mandatory HTTPS listener for the browser console, enrollment and normal Agent API routes; the legacy HTTP API/UI listeners and browser downgrade code are removed on the branch. The installer migrates old environment settings, preserves complete pre-existing PKI, creates a fail-closed first-run bootstrap identity only when the Master key/certificate/trust slots are all empty, and verifies `/api/health` and `/login` with CA-verified HTTPS. Setup's local workstation UI is also loopback-only HTTPS using an ephemeral in-memory certificate. Setup preflight now checks TCP 443. Tests were added for bootstrap CA/leaf separation, idempotence, partial-state rejection, server TLS loading, mandatory TLS configuration, browser no-downgrade behavior, Setup TLS and port-443 preflight. CI and disposable Debian 13 target qualification are not yet complete; `main` remains unchanged. The separate bootstrap-CA/server-leaf design and local Setup browser-warning UX are being presented for owner review before merge.

### Production-readiness audit checkpoint — 2026-12-02

- Reviewed the server and companion agent repository structure, CI/release/install contracts, key authentication/configuration/deployment paths, service units, platform support claims and current limitations.
- Corrected `scripts/install.sh` Git executable mode to `100755` and merged it in PR #38. The prior CI failure was caused by this mode mismatch; the signed-provenance checks remain required and were not weakened.
- Corrected the server README's stale P1.6.4.8 status and clarified that the server's optional NATS infrastructure is not yet the agent's persistent transport.
- Tightened Go dependency hygiene: CI and release validation now require `go mod tidy -diff`; this exposed stale `go.mod` ordering/unused dependency metadata and stale `go.sum` entries. The module files were normalized. The final PR-head validation run #46779282583 passed the tidy check, tests, vet, platform fixtures, packaging, NATS integration, provenance checks and all builds.
- Agent CI baseline passed tests/vet and Linux/Windows/macOS cross-builds. Companion Agent PR #1 (P5.1.1) subsequently merged and passed PR-head validation #46876173692/#46876127709 plus post-merge main run #46876430949. The agent remains early development: Linux service runs as root, Windows service installer/lifecycle and macOS native support are absent, device mTLS/custom CA trust and signed updater remain incomplete, and no real endpoint E2E qualification has passed.
- Server production blockers remain real end-to-end server/agent validation, tagged RPM release/installation verification, Red Hat-family runtime certification (including SELinux AVC and install/upgrade/rollback/recovery drills), Debian 13 disposable-target regression, security review and scale/failover qualification. Dedicated SELinux process confinement is implemented and CI-validated in merged PR #41; actual-host qualification is still open.
- P1.7.1 merged in PR #38 at `44276436f1d4cd06abc1219e007395e434e0eab8`; final PR-head validation run #46779282583 passed. Post-merge `main` validation passed in run #46779713596.
- P1.7.2.1 merged in PR #39 at `09aaa9fb42c2d3abf104f1490a3ca69491f1c7f7`; PR-head CI run #46784143875 passed. It adds DNF dependency operations, GitHub CLI RPM repository key verification, early SELinux state checks and persistent baseline file contexts, Setup DNF repository preflight, and platform-aware deployment manifest metadata. At that milestone, tagged RPM publication, dedicated process confinement and real RHEL-family target testing remained outstanding; process confinement was implemented next in merged P1.7.2.3/PR #41.


- **Completed milestone — P1.7.1 distribution identification and fail-closed support gate:** merged in PR #38, commit `44276436f1d4cd06abc1219e007395e434e0eab8`. Adds a read-only `/etc/os-release` classifier and fixture coverage for Debian 13/12, RHEL 9/10 and 8, Rocky, AlmaLinux, Oracle Linux, CentOS Stream, Fedora, Ubuntu, unknown IDs and missing metadata. Debian 13 remains the only installable target. RHEL-family 9/10 is recognized as a DNF family but explicitly rejected before any package/service/data mutation until the DNF/RPM/SELinux adapter exists. Full PR CI passed in run #46779282583. No RHEL support is claimed by this milestone. No host OS upgrade, package upgrade or live deployment change.
- **Current main head:** P1.6.4.8 central Maintenance audit for Setup PKI operations merged as PR #37 (`7a8761891ebca2a4414821d1c4e9289779998478`); P1.6.4.7 operator-reviewed internal certificate revocation merged as PR #34 (`58934798b15288b33bcd368d6ae2127d061b5181`); Setup CRL inspection and explicit initialization/expiry refresh merged in PR #35 (`05b187687bf8bd0d5252ddf0215c8a5ca0195b62`). P1.6.4.6 protected CRL storage/NATS enforcement merged as PR #30 (`3e25cafcd39df93117f2e568ada936a69fae3467`), Maintenance CRL status merged as PR #31 (`20c1183d9128b31e0ed6b6bcd3e3793f122ef886`), and browser HTTPS CRL enforcement merged as PR #32 (`505ecb6fab494723ca10d5acee22d3259370526c`). Full CI passed for PR #30 ([run #46769305930](https://github.com/gitarman94/Euryphos/actions/runs/46769305930)), PR #31 ([run #46769782798](https://github.com/gitarman94/Euryphos/actions/runs/46769782798)) and PR #32 ([run #46771105052](https://github.com/gitarman94/Euryphos/actions/runs/46771105052)). PR #25 adds bounded strict journal decoding and corruption/preservation tests; CI run [#46766803794](https://github.com/gitarman94/Euryphos/actions/runs/46766803794) passed. The milestone delivery model is now documented in this backlog, README and Project Handoff. P1.6.4.5 CRL primitives merged as PR #27 at `9e0b2a93dd34e42efdd9fce3553531427e3900aa`; CI run [#46767560420](https://github.com/gitarman94/Euryphos/actions/runs/46767560420) passed. The PR adds `scripts/qualify-master-nats-systemd.sh`, which exercises the real Master NATS pre-start recovery helper through an isolated systemd unit and verifies the restored environment is loaded before the service process starts. CI run [#46766266562](https://github.com/gitarman94/Euryphos/actions/runs/46766266562) passed. Actual execution on a disposable Debian 13/systemd target remains outstanding. The root-only NATS activation transaction requires the exact installed NATS server leaf fingerprint, validates both role identities/trust/config/binary/unit, journals the previous disabled/stopped state, starts the broker, proves the Master mTLS and authorized probe, enables only after success, and rolls back or leaves a recovery journal guarded by systemd. Setup exposes explicit configure, activate and recover actions. The installer still never enables or starts NATS.
- **Important runtime boundary:** broker activation does not set `EURYPHOS_NATS_ENABLED` or restart the Master. The Master NATS client is independently opt-in and remains disabled by default. No business-message subjects or agent broker transport are enabled.
- **Merged implementation:** P1.6.4.4g — Setup-controlled Master NATS client activation/recovery ([issue #22](https://github.com/gitarman94/Euryphos/issues/22), [PR #23](https://github.com/gitarman94/Euryphos/pull/23), merge commit `47b3be9d7ae5a7a5af47f094fc768830b97fcc3a`). Adds a dual-fingerprint-bound root helper transaction, protected environment-file replacement, durable root-only prior-state journal, Master restart and API/mTLS probe verification, read-only inspect and explicit recovery operations, Setup API/UI controls, and a systemd pre-start recovery guard. GitHub Actions run [#46765330861](https://github.com/gitarman94/Euryphos/actions/runs/46765330861) passed Go tests/vet, Linux packaging, NATS mTLS integration, static guards, server/PKI/Setup builds and Windows/macOS Setup cross-compilation. Do not widen NATS ACLs, enable business messaging, modify the host OS, or start/enable NATS from the installer.
- **Qualification gate:** CI cannot prove target ownership, systemd restart/rollback or reboot recovery. A disposable Debian 13/systemd target is still required for P1.6.4.3 and P1.6.4.4a–4g qualification. No production deployment or host OS update is authorized by this phase.
- **Completed code milestone — P1.6.4.4g recovery hardening (PR #25):** strict bounded journal decoding now rejects empty, oversized, malformed, unknown-field, trailing-data and invalid-prior-state payloads. Tests confirm exact prior environment byte preservation, including CRLF and comments. This is unit/CI validation only; it does not replace target qualification.
- **Completed code milestone — P1.6.4.5 internal CA CRL foundation ([issue #26](https://github.com/gitarman94/Euryphos/issues/26), [PR #27](https://github.com/gitarman94/Euryphos/pull/27)):** added bounded CRL creation using the online intermediate and explicit fail-closed validation of leaf revocation against a supplied current CRL. Tests cover revoked/non-revoked leaves, stale/future lists, malformed/trailing/oversized data, wrong issuer/key and duplicate serials. Existing runtime certificate validation is intentionally unchanged; this is a primitive, not live revocation enforcement.
- **P1.6.4.6 complete in code:** protected fixed-path CRL storage and NATS enforcement merged in PR #30; Maintenance CRL status merged in PR #31. Storage uses bounded no-follow reads, atomic replacement, fsync, strict issuer/signature/time/entry validation and monotonic numbering. Root-only helper operations initialize, inspect, append revocations without removing prior serials, and refresh expired but signature-valid CRLs with a higher number while preserving every prior entry. NATS configuration and Master NATS activation require a current CRL and reject revoked identities. Main Server → Maintenance → Certificates reports current/stale/not-initialized/invalid/unavailable CRL state, issuer, number, thisUpdate/nextUpdate and revoked count without exposing CRL contents or private keys. PR #32 completes browser HTTPS startup enforcement: only leaves directly issued by the exact installed Euryphos intermediate require a current CRL; missing, stale, invalid or revoked internal CRLs fail startup. Customer-PKI chains with a different direct issuer retain their existing explicit trust/identity validation path.
- **P1.6.4.6 closed (issue #28):** PRs #30–#32 complete protected CRL storage, monotonic update/recovery, NATS and browser HTTPS enforcement, and Maintenance visibility. Full CI passed for all three PRs. Runtime validation remains strict-current; stale CRLs can only be inspected and refreshed by root-only recovery operations that preserve all revoked serials. Customer-PKI chains are unaffected unless directly issued by the exact installed Euryphos intermediate. Disposable Debian 13/systemd qualification remains a separate open gate.
- **P1.6.4.7 operator-reviewed internal certificate revocation — merged PRs #34–#35:** fixed-slot public inventory, target/host-key/certificate/serial/fingerprint/CRL-number-bound expiring review, private workstation journal, exact typed approval, pre-execution rechecks, root-only append-only revocation and post-operation verification are merged. Setup also exposes authenticated CRL preflight and explicit initialization/expired-but-signature-valid refresh. Interrupted or uncertain outcomes require explicit inspection; no automatic replay. PR #34 CI run #46773507726 and PR #35 run #46774072384 passed. This is CI validation, not disposable Debian 13/systemd qualification.

- **Completed milestone — P1.6.4.8 central Maintenance audit for Setup PKI operations (issue #33 closed):** merged in [PR #37](https://github.com/gitarman94/Euryphos/pull/37), merge commit `7a8761891ebca2a4414821d1c4e9289779998478`. The Main Server issues a separate eight-hour audit-only capability when the existing five-minute Setup handoff is redeemed; only its hash is stored, bound to the administrator/handoff/deployment/Master node. A loopback-only endpoint accepts strict public metadata for certificate.revocation, crl.initialization and crl.refresh, using deterministic event IDs and started/result/reconciled phases. The server derives actor/deployment from the scoped capability and verifies the current manifest; terminal receipts correlate to the original start actor/deployment/Master, exact duplicate retries are idempotent, and altered replays are rejected. Receipt and regular audit_log rows commit atomically. Maintenance's existing audit scope includes the receipts. Setup blocks mutation unless the central start receipt is accepted; revocation preserves pending result/reconciliation state in its workstation journal without replaying remote mutation. If a CRL final receipt cannot be delivered, the central started event remains unresolved and Setup reports the incomplete audit. No private keys, PEM/CRL contents, passwords, audit capability or SSH command output are recorded. PR-head full validation passed in [run #46776992942](https://github.com/gitarman94/Euryphos/actions/runs/46776992942) and [run #46776984264](https://github.com/gitarman94/Euryphos/actions/runs/46776984264), including Go tests/vet, packaging, NATS integration, static checks, server/PKI/Setup builds and Windows/macOS Setup cross-compilation. Post-merge main workflow [#46777169645](https://github.com/gitarman94/Euryphos/actions/runs/46777169645) passed; disposable Debian 13/systemd target qualification is still outstanding.
- **P1.6.4.4g remaining validation:** CI passed. A disposable-host harness now exists at `scripts/qualify-master-nats-systemd.sh`; it exercises the real `recover-master-nats --pre-start` helper as a temporary systemd unit, verifies that the service process receives the restored disabled setting, compares the exact restored environment bytes, and checks journal cleanup without restarting `euryphos.service`. Run only on a disposable Debian 13/systemd CT using `sudo bash scripts/qualify-master-nats-systemd.sh`. The actual systemd result is still outstanding. Full failure-injection for missing broker, failed post-restart health/probe, service restart failure, SSH/Setup interruption, corrupt journal and reboot recovery remains incomplete. No live deployment is to be used.

- The supported single-node P1.5 Setup flow now includes signed-release approval, fresh execution preflight, private archive staging, four-file payload preparation, inactive release publication, activation-baseline capture, service quiescence, private rollback-input capture, a final stopped-service SQLite snapshot and off-host snapshot verification.
- The Setup journal remains schema v4 (migrates v1/v2/v3). An `existing_operation` binds the saved review/digest, verified SSH target/host key/principal, Master manifest/live-state, exact signed release provenance, same-host/off-host recovery evidence, typed approvals and operation-step receipts.
- **Final recovery snapshot:** created only while `euryphos.service` is already inactive (PID 0). The snapshot is root-owned mode 0640 and fsynced; it passes SQLite quick_check, foreign_key_check, required Euryphos table checks, active-administrator and exactly-one-primary-administrator checks. The operator separately reselects the off-host file; Setup streams and matches its exact filename, size and SHA-256. The destination label remains an operator attestation, not independently verified physical separation.
- **Guarded activation:** `POST /api/execute-existing-deployment-activation` requires the exact phrase `ACTIVATE EURYPHOS RELEASE <tag> FOR OPERATION <id>`. Immediately before mutation it rechecks the target/host key/principal, manifest and embedded-SQLite profile, staged archive, prepared payload, published release, unit/config rollback inputs, final target/off-host snapshot and signed release provenance. A digest-bound execution preflight is journaled before the one-shot transaction.
- **Remote transaction and rollback:** the target-side script takes a root-owned per-operation `flock`, atomically switches `/opt/euryphos/current`, installs the candidate systemd unit and preserves original enabled/active state. Active services must pass process identity, API/UI health and SQLite data invariants; originally inactive services remain inactive. Failure attempts rollback of release link, unit, environment and final SQLite snapshot. All remote arguments are individually shell-quoted. Outcomes are journaled as `activated_running`, `activated_inactive`, `rolled_back`, `not_activated` or `rollback_failed`.
- **Interrupted-operation recovery:** `POST /api/inspect-existing-deployment-activation-transaction` performs read-only inspection of the current release/binary, systemd unit/config, service state, API/UI health and SQLite invariants. `POST /api/reconcile-existing-deployment-activation` can record only a freshly reverified candidate-active, candidate-inactive or previous-release-restored state after the operator types `RECONCILE EURYPHOS OPERATION <id> AS <classification>` and reselects the exact off-host snapshot. Reconciliation changes only the workstation journal; it never issues remote activation, rollback, service or database commands. Mixed/unknown states remain interrupted and blocked. No transaction is automatically replayed.
- **Regression coverage:** Bash syntax checks cover the activation and inspection scripts. Go tests cover argument expansion and shell quoting, preflight/recovery gates, journal states, terminal receipt validation, interrupted-state classification and journal-only reconciliation receipt construction.
- Full GitHub Actions validation passed at commit `8ebf2f4362d0a4d48d42008d4cf65e4590cd3a77`: [run 46550629857](https://github.com/gitarman94/Euryphos/actions/runs/46550629857). It includes `go test ./...`, `go vet ./...`, embedded Bash syntax and approval-order checks, Linux release packaging/provenance guards, server and Setup builds, and Windows/macOS Setup cross-compilation.
- **Maintenance-to-Setup handoff implemented (2026-12-01):** Maintenance → Deployment issues a cryptographically random 256-bit code valid for five minutes. Only the hash is stored in SQLite; issuing a new code for the same administrator invalidates their previous unused code. Redemption is accepted only from a loopback request, reached by the workstation Setup app through the already-verified SSH connection to the Master API at `127.0.0.1:80`. Redemption is atomic, single-use and audited. Setup checks that the deployment and Master node IDs returned by the API match the manifest read over the same SSH session. The operator starts Setup locally; the server never launches a workstation process, and the code carries no SSH credential or reusable access token.
- **Qualification boundary:** CI contract tests do not prove real-host Euryphos product update/rollback behavior. No disposable host has yet run a destructive end-to-end Euryphos application update/failure-injection drill. The updater changes Euryphos application files only; host OS upgrades and OS package updates are explicitly out of scope. No public GitHub product release has been published; exercising the release workflow against a published Euryphos artifact is a later packaging/release check, not a prerequisite for continued implementation.
- **P1.6.1 certificate identity foundation implemented (2026-12-01):** role-specific X.509 validation for browser HTTPS, internal service server/client and endpoint identities; mandatory explicit trust roots; SAN/EKU/validity/chain checks; key-pair matching and minimum key-strength enforcement; telemetry encryption kept separate. Full CI passed after merge to `main` at `9bab64a90d2fb55c1094f023a00c29cd0ee3160f` ([main run 46632608084](https://github.com/gitarman94/Euryphos/actions/runs/46632608084)). No CA/key provisioning, live HTTPS or mTLS is enabled yet.
- **P1.5 and P1.6.1 merged:** PR #3 (single-node product update and Maintenance-to-Setup handoff) and PR #4 (purpose-bound X.509 validation) are merged into `main`. The merge commits passed main-branch CI: [P1.5 run 46632526375](https://github.com/gitarman94/Euryphos/actions/runs/46632526375), [P1.6.1 run 46632608084](https://github.com/gitarman94/Euryphos/actions/runs/46632608084).
- **P1.6.2 merged (PR #6):** the initial CA/key-storage implementation is integrated into `main` at merge commit `4d59beb54608ef889342de1caa6d956101e4aa66`. It includes P-256 offline-root/online-intermediate issuance primitives, age v1.2.1 encrypted offline-root export/import, Linux fixed-path protected storage, the constrained PKI helper, release/source-build packaging and crypto/storage/helper tests. Full validation passed on the branch and documentation heads ([run 46644496328](https://github.com/gitarman94/Euryphos/actions/runs/46644496328), [run 46646821058](https://github.com/gitarman94/Euryphos/actions/runs/46646821058)). The installer sets `/etc/euryphos` to `root:euryphos 0750`; `euryphos.env` remains `root:root 0600`. This is an initial implementation slice, not full qualification: age CLI interoperability, storage failure injection and actual target owner/mode/SELinux qualification remain open. No listener/runtime trust is activated.
- **P1.6.3 merged (PR #7):** the Setup certificate workflows are integrated into `main` at merge commit `1d841a039eb7173ea0c090bd804a0f207d32ca6e`, on top of P1.6.2. It adds the Master browser customer-PKI/internal-CA CSR/import/issuance path and isolated internal service slots for Master-to-NATS client, NATS server and future cluster-client identities. The implementation is CI-validated; certificates remain inactive and NATS itself is not integrated. Full post-merge main CI passed ([run 46662634102](https://github.com/gitarman94/Euryphos/actions/runs/46662634102)); the documentation/status follow-up also passed ([run 46663102427](https://github.com/gitarman94/Euryphos/actions/runs/46663102427)). Remaining P1.6.3 qualification includes rotation/rollback, revocation semantics, offline-root/intermediate recovery, filesystem failure injection, target owner/mode/SELinux checks and future dedicated service-account groups.
- **P1.6.4a browser HTTPS runtime merged (PR #8):** integrated into `main` at merge commit `b4ab456a1b9a2b0c6c6f2d17ca06e24af09692e1`. The opt-in TLS listener serves the browser console and same-origin browser API from the protected Master browser identity. It validates key correspondence, certificate chain, browser-server EKU, validity and configured DNS/IP SAN at startup; requires TLS 1.2 or later; emits HSTS; forces secure session cookies; and fails startup rather than falling back to cleartext if HTTPS is enabled with missing/invalid material. The old browser UI listener is not opened in HTTPS mode. The current agent/Setup HTTP API remains unchanged and must be restricted to trusted networks. HTTPS is disabled by default and no live server/certificate was activated. Branch validation passed all steps ([run 46668881388](https://github.com/gitarman94/Euryphos/actions/runs/46668881388)); separate post-merge `main` validation is tracked by [run 46671274002](https://github.com/gitarman94/Euryphos/actions/runs/46671274002). Focused tests cover configuration parsing, invalid SAN/trust/expiry, protected-store reads, browser/API routing, custom HTTPS ports and HSTS. This increment does not add agent mTLS, NATS TLS, rotation/revocation or Maintenance certificate lifecycle.
- **P1.6.4b read-only Maintenance leaf-certificate inventory (merged PR #9; merge commit `3760a3581850b547c23745d8e8ef72bffdedaf82`):** adds `GET /api/v1/maintenance/certificates` and a Certificates view under Main Server → Maintenance. The Linux service reads the fixed Master browser, Master-to-NATS client, NATS server and NATS cluster-client certificate slots from protected storage. It reconstructs the typed identity from certificate SANs and validates key correspondence, purpose/EKU, validity and chain trust; returns subject, issuer, DNS/IP/URI SANs, serial, SHA-256 fingerprint, chain length, not-before/not-after, days remaining, validation state and activation state. Private keys are used only transiently for matching and chain validation; no key bytes are returned to API/UI. Internal-service leaves are explicitly marked inactive because their runtimes are not integrated. Missing, malformed, expired, not-yet-valid, untrusted, key-unavailable, configured-name mismatch and expiry-band states are represented. Tests cover all four leaf slots, metadata non-disclosure, inactive-runtime boundaries, configured-name mismatch and expiry thresholds. Final branch push and pull-request validation passed ([run 46675403075](https://github.com/gitarman94/Euryphos/actions/runs/46675403075), [run 46675419510](https://github.com/gitarman94/Euryphos/actions/runs/46675419510)). This is read-only leaf-certificate inventory only; CA root/intermediate lifecycle, issuance, renewal/replacement/rotation/revocation and agent/service mTLS remain open.
- **P1.6.4c read-only CA trust hierarchy inventory (merged PR #10; merge commit `11fb03fba2191c505d58b2f2427e63f33c9eda82`):** extends the existing Maintenance certificate API/view with metadata for every trusted root in the protected trust bundle and the online issuing intermediate from the protected CA chain. It reports public subject, issuer, serial, SHA-256 fingerprint, validity dates, days remaining, chain length and validation/expiry state. The online intermediate chain is verified against the protected trusted-root pool. CA signing keys, offline-root private-key backups and intermediate private-key files are never read. The CA count excludes missing/empty slots. Tests cover root/intermediate metadata, trust chain, expiry bands, missing-store states and key non-disclosure. Final branch push and pull-request validation passed ([run 46678133065](https://github.com/gitarman94/Euryphos/actions/runs/46678133065), [run 46678191756](https://github.com/gitarman94/Euryphos/actions/runs/46678191756)); this remains read-only and does not add CA rotation, recovery, issuance or renewal.
- **P1.6.4d Maintenance certificate attention summary (merged PR #11; merge commit `af17cfca490c44a0f83c6a0832a9fb6aa3d317b1`):** adds an `expiry_summary` object to the existing certificate inventory response and aggregate attention counts to the Maintenance landing page. It counts installed, expired, expiring within 30 days, expiring within 90 days, invalid/untrusted, and missing CA entries. Expected unprovisioned internal-service leaf slots do not inflate the alert count. This is a read-only attention summary only; it does not send notifications, create audit records, renew certificates, access private keys or change runtime state. Unit tests cover each count and ensure absent leaf slots are not treated as a fault.
### P1.6.4.1 — staged leaf-renewal foundation (merged PR #12)

PR #12 is merged into `main` at `14d25c7c0fc3732260c8e9dd8ad1707ea38e4d15`. Branch and PR validation passed ([runs 46684276484](https://github.com/gitarman94/Euryphos/actions/runs/46684276484), [46684295358](https://github.com/gitarman94/Euryphos/actions/runs/46684295358)); post-merge `main` validation passed ([run 46684623799](https://github.com/gitarman94/Euryphos/actions/runs/46684623799)). The implementation branch was `feature/p1.6.4.1-staged-leaf-renewal`.

- The verified-SSH Setup API can request a renewal CSR for an existing Master browser or provisioned internal-service identity. The new P-256 private key and CSR are generated on the target; only the CSR, operation ID and prior public certificate metadata return to the workstation.
- Pending material is stored below the fixed `/etc/euryphos/pki/pending/<operation-id>/` hierarchy. The pending root and operation directories are root-owned `0700`; pending key, CSR, record and candidate-chain files are root-owned `0600`. The unprivileged Main Server service account cannot traverse this location.
- The operation record binds a 128-bit lowercase hexadecimal operation ID to the typed service identity and SHA-256 fingerprint of the active certificate. Retries return the existing CSR for the same operation. Existing operation directories and candidate chains are never overwritten.
- For Euryphos-managed PKI, the root-only helper validates the pending key/CSR, rechecks that the active certificate is unchanged, uses the root-only online intermediate key, validates the resulting chain and stages the candidate.
- For customer PKI, Setup can relay a customer-signed chain. The target validates it against the currently installed trust roots and pending key. Trust-root replacement is explicitly excluded from this operation.
- Both staging paths require the same exact identity and a candidate fingerprint different from the active certificate; the candidate must remain valid at staging time and expire later than the active leaf. The active key, CSR and certificate slots are read-only throughout the operation.

**Not included in 1.6.4.1:** Maintenance UI, durable workstation approval/journal integration, pending-operation inspection/cleanup, automatic renewal scheduling, expired-leaf recovery, activation, reload/restart, health verification, rollback, revocation or CA rotation. A staged candidate is inert and is not consumed by the browser HTTPS listener or any internal runtime. Do not treat successful staging as deployment success.

The active leaf must still be valid when this first workflow starts; expired-leaf recovery is a separate procedure. No database/schema changes, live deployment changes, listener changes or certificate activation are made by this increment.
 
### P1.6.4.2 — durable renewal approval and inspection/recovery (merged PR #13)

PR #13 is merged into `main` at `44943d0c3b37b104ac4463b55e4e91c37bd54888`. Branch and PR validation passed all Go tests, vet, Linux packaging checks, server/helper/Setup builds and Windows/macOS Setup cross-compilation ([runs 46725165311](https://github.com/gitarman94/Euryphos/actions/runs/46725165311), [46725203360](https://github.com/gitarman94/Euryphos/actions/runs/46725203360)); post-merge `main` validation passed ([run 46725444388](https://github.com/gitarman94/Euryphos/actions/runs/46725444388)). The implementation branch was `feature/p1.6.4.2-renewal-approval-recovery`.

- The workstation Setup app has a separate durable `pki-renewals.json` journal under its private Setup directory. It stores operation IDs, typed identities, verified SSH target binding, public certificate metadata, candidate fingerprint, local approval intent and reconciliation outcome. Journal files are mode `0600`; directories are mode `0700`; writes use a synced temporary file and atomic rename. No private key or passphrase is journaled.
- Setup persists a fresh operation ID and exact SSH target binding before it asks the target to generate a renewal key/CSR. If the first SSH response is lost, the operator can reconnect to the same verified target and inspect the pending operation; the target returns the public CSR and prior-certificate metadata without generating a second key.
- The root-only helper provides `inspect-renewal` and `approve-renewal`. Inspection revalidates the active certificate, staged candidate, exact identity, current trust and any stored target receipt. It reports stale, invalid or mismatched state rather than authorizing continuation.
- The target stores a write-once root-only approval receipt bound to operation ID, typed identity, previous and candidate SHA-256 fingerprints, candidate serial/expiry, approval time and a deterministic domain-separated digest. It is public metadata only; pending private keys remain inaccessible to Setup and the Main Server process.
- Setup writes a durable local approval intent before sending the approval request to the target. If SSH is interrupted, later inspection reconciles the target receipt only when the local intent, operation, identity and exact candidate fingerprint match. An unexplained target receipt or a missing/mismatched receipt becomes `needs_inspection`; it is never silently replayed.
- Setup exposes a renewal review panel with saved-operation inspection and an explicit operator confirmation displaying the exact candidate fingerprint. This approval records intent/receipt only; it does not consume or activate the candidate.

**Not included:** certificate/key activation or swapping, service reload/restart, listener health verification, automatic rollback, revocation, CA rotation, automatic scheduling, pending-slot cleanup or expired-leaf recovery. No live deployment, active certificate, listener, SQLite schema or server configuration is changed. The next increment must design activation/rollback as a separate transaction, retaining the prior identity until a health-checked switch succeeds.

- The disposable Euryphos application-update/recovery drill remains a separate qualification task; it does not block certificate implementation. Keep multi-node mutation disabled until its prerequisites are implemented and qualified. No live deployment was modified.

### P1.6.4.3 — approval-bound Master leaf activation and rollback (implementation branch; CI passed; target validation pending)

Branch: feature/p1.6.4.3-approved-leaf-activation (not merged).

- Consumes the P1.6.4.2 target approval receipt and deterministic digest; activation requires a separate Setup confirmation of the exact candidate fingerprint.
- Prepares a complete Master HTTPS identity directory and retains the previous key/certificate/CSR directory. A Linux renameat2(RENAME_EXCHANGE) operation switches the key and certificate together; no per-file partial swap is permitted.
- Persists a root-only activation journal before mutation. The journal binds operation ID, typed identity, old and candidate fingerprints, and approval digest; state transitions are monotonic and reject changed bindings.
- The Setup workflow records activation intent before SSH mutation and reconciles the target receipt after an interrupted/lost response. The UI differentiates pending, active, rolled-back and unresolved rollback states.
- The Master service restart is guarded by a root-only systemd pre-start recovery command. An interrupted/unconfirmed switch is restored to the prior certificate before service start. Ambiguous fingerprints or an unresolved rollback block startup.
- Activation preflight requires opt-in HTTPS, an exact configured server-name SAN, a local health-checkable listener and valid trust/candidate material. The health check requires HTTP 200 and the exact approved TLS leaf fingerprint. Candidate failure triggers previous-identity restore, restart and previous-fingerprint health verification.
- Scope is only the Master browser HTTPS identity. Internal-service/NATS leaf activation is explicitly refused until dedicated runtime and health checks are implemented. No key is sent to Setup. Old identities remain retained; no automated cleanup is included.

**Automated coverage added:** successful activation and retained previous identity; automatic rollback after candidate health failure; boot recovery after an interrupted directory exchange; refusal to activate internal-service certificates; HTTPS environment/probe validation; Setup journal binding and target-state reconciliation.

**CI passed:** Go validation run #1942 completed successfully, including tests, vet, shell/approval-order checks, release packaging and provenance checks, Linux builds, Setup build, and Windows/macOS Setup cross-compilation (https://github.com/gitarman94/Euryphos/actions/runs/46749982394).

**Still required before production qualification:** isolated Debian 13/systemd integration with actual root/service accounts and filesystem permissions; interruption and failed-start exercises; operator verification that the existing HTTPS service configuration is enabled and the server-name SAN/listener satisfy activation preflight. CI passing does not substitute for those target checks. Do not deploy to a production Master until they are recorded.

**Follow-on:** separate NATS/internal-service activation work must implement runtime-specific reload/start, trust/mTLS handshake checks and rollback. Revocation, CA rotation/recovery, retained-identity cleanup, expired-certificate recovery and RHEL-family SELinux qualification remain separate increments.


### P1.6.4.3 — Master browser HTTPS activation (source implementation merged; target qualification open)

PR #14 is merged into main at 834360412bbf4a86c9624a783e359160693fc6fe. Final PR-head Go validation run #1946 passed: https://github.com/gitarman94/Euryphos/actions/runs/46750321893. The implementation includes the approval-bound activation journal, atomic Master identity directory exchange, retained previous identity, Setup confirmation, systemd pre-start recovery, exact-fingerprint HTTPS health check and compensating rollback.

**Outstanding qualification:** no isolated Debian 13/systemd target has been exercised from this chat. Before production use, run the disposable-host test procedure in PROJECT_HANDOFF.md, including ownership/mode inspection, normal activation, failed candidate health, interrupted directory exchange, interrupted post-exchange recovery and service-start blocking on ambiguous state. Keep P1.6.4.3 target qualification open until evidence is recorded. Do not deploy this feature to a production Master before that gate passes.

### P1.6.4.4 — NATS/internal-service runtime and certificate activation (in progress)

#### P1.6.4.4a — Role-specific PKI ownership (merged PR #15)

The first source increment is merged in [PR #15](https://github.com/gitarman94/Euryphos/pull/15) at `f269a350f1870840445729f3841b7b3f77561192`; final GitHub Actions validation passed ([run #2009](https://github.com/gitarman94/Euryphos/actions/runs/46755468235)). It provisions a dedicated non-login NATS account/group; assigns Master internal identity private keys to the euryphos group and NATS server/cluster-client private keys to the nats group; keeps NATS public CSR/certificate metadata readable to Maintenance without exposing its private key; and adds a root-only `euryphos-pki ensure-layout` operation to the approved installer transaction. It migrates only the known P1.6.3 root:euryphos 0750 directory state and legacy NATS 0640 files, with restart-safe retry for partially applied group/mode changes. Unknown ownership, symlinks and permission drift remain fail-closed. Maintenance distinguishes a deliberately isolated NATS key from a missing/unreadable key.

This PR does not install or start NATS. Isolated Debian 13 permission/migration qualification remains a pre-production gate. No NATS TLS listener, mTLS probe, subject authorization, or certificate activation is included yet.

#### P1.6.4.4b — Pinned NATS runtime and service packaging (implementation branch)

The implementation is in branch `feature/p1.6.4.4b-nats-runtime` and is being validated in PR review. It pins the upstream NATS Server v2.15.3 stable release (Apache-2.0) and installs the official Linux tarball for amd64 or arm64. The installer verifies the exact SHA-256 digest published in the upstream GitHub release API before extraction, checks the archive paths and required binary/license members, verifies the extracted binary reports the pinned version, and records version, digest, upstream URL and license under the root-owned component directory. Unsupported architectures fail closed. Official release: https://github.com/nats-io/nats-server/releases/tag/v2.15.3.

A dedicated non-login `nats` user/group is provisioned and checked for separation from the `euryphos` account. The release package and source-build package include `euryphos-nats.service`. The unit runs as `nats:nats`, is sandboxed with a read-only system and configuration/PKI paths, and may write only `/var/lib/nats`. Startup requires the NATS server leaf key/certificate and trusted-root bundle to exist. The installer installs the unit and runtime but deliberately does not enable or start NATS; no placeholder plaintext configuration is generated. Existing NATS service state is not activated or changed by this increment.

CI now checks both Linux release archives contain the NATS unit and checks the pinned release digests, service identity, required TLS files and systemd hardening contract. Full CI is pending for this branch. The installer/source changes have not yet been qualified on a disposable Debian 13 systemd target.

**Still not implemented:** protected Nats configuration generation; NATS TLS server/client settings and explicit trust roots; mTLS verification; NATS authentication and subject-level authorization; Master-to-NATS client connection; actual mTLS request/response health probes; role-specific activation, restart/reload, rollback and interrupted-operation recovery. Cluster route certificates remain inactive. Agent/device mTLS and enrollment remain out of scope until endpoint identity provisioning and agent transport exist.

1. Build the protected NATS configuration from validated deployment identity, SANs, listener and authorization settings. Never write a plaintext listener or unauthenticated account.
2. Implement separate Master-client and NATS-server TLS paths with exact SAN/EKU/trust validation and explicit mTLS peer verification.
3. Implement NATS authentication plus subject-level publish/subscribe authorization; a trusted certificate alone must not grant broker permissions.
4. Add independent activation transactions. Master-client rotation must prove a real mTLS connection and authorized request/response. NATS server-leaf rotation must use supported NATS reload/restart semantics and prove a fresh mTLS handshake and exact server identity. Retain the previous identity and roll back on failed health checks.
5. Keep cluster route activation inactive until cluster configuration/routing exists.

Acceptance requires isolated Debian 13 tests with actual service users, systemd and NATS process/configuration; success and failure mTLS probes; interrupted activation recovery; least-privilege file access; and full CI. No live NATS service or certificate is configured by this increment.


#### P1.6.4.4c — NATS client identity and least-privilege authorization contract (merged PR #17)

Merged in [PR #17](https://github.com/gitarman94/Euryphos/pull/17) at `904c96239a5579ae6f90531973bac6698adacf47`; final branch CI passed ([run #46757957956](https://github.com/gitarman94/Euryphos/actions/runs/46757957956)). The `internal/natsconfig` package defines a single-node, loopback-only NATS configuration. It maps the Master-to-NATS client certificate's SPIFFE URI SAN (`spiffe://euryphos/{deployment}/{node}/master`) to a NATS user through `verify_and_map: true`. The server uses its dedicated server leaf and the installed trust roots. The mapped user receives separate publish and subscribe permissions for exactly `euryphos.v1.health.probe`; no wildcard subjects, password/token, plaintext listener, cluster route or external listener are rendered.

The renderer requires prior validation of both role-specific leaf chains, key pairs, exact EKUs/SANs and trust roots. It requires the NATS server certificate to contain exactly the loopback IP SAN `127.0.0.1`. This contract does not yet connect the Master process or provide business messaging; the health-probe subject is reserved for a real mTLS/authorization probe. Do not widen ACLs until specific producers/consumers exist.

#### P1.6.4.4d — protected NATS configuration provisioning (merged PR #18)

Merged in [PR #18](https://github.com/gitarman94/Euryphos/pull/18), commit `1e580ba4f440cdca8abc7eefb6e947271c45152e`. The root-only `euryphos-pki configure-nats` helper validates the NATS server and Master client leaf chains, key pairs, EKUs, exact SANs and trust roots; requires the NATS server leaf to contain exactly the loopback IP SAN `127.0.0.1`; and validates the rendered configuration with pinned NATS Server v2.15.3 `-t -c` mode. It installs `/etc/euryphos/nats/nats.conf` as root:nats 0640 via same-directory temporary file, fsync and no-replace atomic rename. Identical config is idempotent; different existing config, unsafe ownership/mode, symlinks and validation failures are rejected. Setup exposes local-token-protected `POST /api/pki/configure-nats` over the verified SSH helper path.

This writes configuration only. It does not enable or start NATS and is not a certificate/config rotation transaction. CI passed in [run #46759151538](https://github.com/gitarman94/Euryphos/actions/runs/46759151538). Debian 13 target qualification remains outstanding.

#### P1.6.4.4e — Master NATS mTLS client and authorized probe (merged PR #19)

Merged in [PR #19](https://github.com/gitarman94/Euryphos/pull/19), commit `d2ef0f2ca298fd97477e713804056ccfe0e30b0a`. The Master-side `internal/natsclient` uses pinned `nats.go v1.48.0`, accepts only `tls://127.0.0.1:<port>`, validates the Master client identity against explicit trust roots and exact server name `127.0.0.1`, and performs a bounded random-nonce publish/subscribe round trip on only `euryphos.v1.health.probe`. The server reads the Master identity from the protected role-specific PKI store and connects only when `EURYPHOS_NATS_ENABLED=true` (also accepts `1` or `yes`); it is disabled by default. Invalid values or a failed identity/probe fail startup. The integration test runs pinned NATS Server 2.15.3 and proves permitted mTLS messaging, denied unauthorized publish/subscribe and rejection of clients without certificates. Final validation passed in [run #46760736986](https://github.com/gitarman94/Euryphos/actions/runs/46760736986).

#### P1.6.4.4f — explicit NATS service activation and interrupted-activation recovery (implementation branch)

Branch: `feature/p1.6.4.4f-nats-service-activation`.

Setup now has distinct configure, activate and recover operations. Activation requires the operator to confirm the exact 64-character SHA-256 fingerprint of the installed NATS server leaf. The root-only helper revalidates the server and Master client identities, trust roots, exact rendered configuration, pinned NATS binary, and installed systemd unit (including the pending-journal startup guard). It accepts only the prior `disabled/inactive` state, writes a root:nats 0640 durable pending journal using fsync and no-replace atomic rename, starts NATS, and waits for the real mTLS/authorized health probe. Only after the probe passes does it enable the unit. It verifies the final `enabled/active` state before removing the journal.

On failure it stops and disables NATS and removes the journal only when rollback succeeds. If rollback is incomplete, the journal is retained; the systemd unit's `ExecStartPre` guard prevents unattended start while that journal exists. Setup exposes an explicit recovery action which securely reads and validates the journal, restores disabled/stopped state, and removes the journal only after recovery succeeds. The Setup UI includes configure, fingerprint-confirmed activate, and recover controls. This phase does not modify /etc/euryphos/euryphos.env or set EURYPHOS_NATS_ENABLED; the long-running Master application client remains opt-in and disconnected by default until a separate enable/restart workflow is implemented. Installer behavior remains unchanged: it installs the unit but never enables or starts NATS.

Go tests/vet, build and cross-compile checks, packaging checks and the pinned NATS integration test passed on [run #46762469194](https://github.com/gitarman94/Euryphos/actions/runs/46762469194). The branch CI run is finishing its cleanup phase. Disposable Debian 13/systemd target qualification remains outstanding.

Not included: automatic activation, cluster routing, NATS business subjects/producers/consumers, certificate/config rotation and rollback, agent/device mTLS, secure enrollment, or production qualification. Next: finish review and merge this transaction, then perform isolated Debian 13/systemd qualification before considering broader runtime use.


### P1.6.5.1 — Mandatory HTTPS-only ingress and first-run TLS (implementation branch)

**Branch:** `feature/p1-6-5-1-mandatory-https-ingress`  
**Status:** Implementation in progress; CI and disposable-target qualification pending; not merged to `main`.

**Scope implemented on the branch**
- The Go server requires the Master HTTPS server name and protected browser identity before startup. Browser console, same-origin browser API, enrollment and normal Agent API routes share one TLS listener (default `:443`). The separate Agent mTLS listener remains explicitly gated; mandatory HTTPS does not implicitly enable mTLS.
- The plaintext compatibility API listener and standalone HTTP UI listener are removed from server startup. Legacy `EURYPHOS_LISTEN`, `EURYPHOS_API_LISTEN` and `EURYPHOS_HTTPS_ENABLED` settings are removed by installer migration. An explicit legacy `EURYPHOS_HTTPS_ENABLED=false` blocks startup rather than disabling TLS.
- The browser scripts use the current HTTPS origin and no longer rewrite API requests to port 80.
- The installer provisions the Master browser identity before the service starts, removes legacy listener configuration, rejects port 80 as a TLS bind port, and verifies API and browser health with CA-verified HTTPS requests. Existing complete customer-issued PKI material is preserved. A partial PKI state fails closed and requires explicit Setup repair.
- First-run fallback uses a temporary P-256 bootstrap CA to sign a non-CA Master HTTPS leaf. The CA signing key is discarded; the protected store receives the Master leaf key, leaf-plus-CA certificate chain and CA-only trust bundle. The Master TLS leaf cannot sign endpoint/service certificates. Provisioning is create-once and idempotent.
- The workstation Setup UI now binds only to loopback and serves HTTPS with an ephemeral in-memory certificate whose SANs cover localhost and the selected loopback address. Its key is not persisted or reused for the remote Master.
- Setup target preflight checks TCP 443. The distinct Setup, browser-authentication, Agent API, SQLite, NATS and PKI lifecycles remain separate in `SYSTEM_LIFECYCLE_FLOWS.md`.

**Tests added/updated**
- Bootstrap certificate generation and validation verifies a non-CA server leaf, a separate path-length-zero CA root, exact DNS/IP SANs, key usage, EKU and trust chain.
- PKI helper tests verify create-once/idempotent provisioning and refusal to mutate partial state.
- Server tests verify required HTTPS configuration, browser API no-downgrade behavior and protected-store TLS loading.
- Setup tests verify the ephemeral loopback certificate and TCP 443 preflight.

**Remaining gates**
1. CI must pass on the final branch head, including `go test ./...`, `go vet ./...`, shell syntax, release build and cross-platform Setup builds.
2. Run a clean install and upgrade against disposable Debian 13 targets; verify bound listeners, certificate trust, browser access, Agent HTTPS requests, health checks, systemd restart and recovery from invalid/partial PKI state.
3. Owner review is required for the separate bootstrap-CA/server-leaf design (the approved requirement says self-signed HTTPS fallback, but the leaf-vs-local-CA topology was previously an open design choice) and the local Setup browser warning experience.
4. The routine certificate replacement lifecycle remains separately governed by P1.6.4; this milestone does not replace or declare it production-qualified.

**Acceptance:** no Euryphos application endpoint or Setup local listener serves plaintext HTTP; missing/invalid TLS material blocks service startup; no certificate or key is overwritten automatically; the verified HTTPS install/upgrade flows pass on the supported target. Do not merge or claim production readiness until CI, owner review and target qualification pass.


## Product boundaries

| Experience | Responsibility | Lifetime |
| --- | --- | --- |
| **Setup** | Install, reinstall/repair, expand, reconfigure and upgrade the Euryphos server deployment and its managed components. | Invoked on demand for a lifecycle operation; exits afterward. |
| **Main Server → Maintenance** | Ongoing server administration: accounts/recovery, certificates, service health/controls, database operations, backups, settings, audit and launching Setup. | Persistent part of the always-running Main Server. |
| **Main Console** | Endpoint/fleet inventory, groups, policies, jobs, status, performance and reporting. | Persistent part of the Main Server. |

Setup is not a permanent maintenance daemon. Maintenance is not a second installer. Fleet pages must not contain server-management functions.

## Current implementation baseline

The following is the baseline to preserve and verify against source before each implementation phase:

- Go server with SQLite only; schema creation and additive compatibility updates are in Go code.
- Debian 13 systemd server installer with install/upgrade/uninstall/reinstall/reset-password actions.
- SQLite-backed authentication, enrollment, device inventory/history, groups, job queue/claims/results, audit, initial alert handling and browser console.
- A central server configuration service and initial persisted settings defaults.
- Separate Go endpoint-agent repository; current agent uses HTTP heartbeat and 30-second job polling, 15-minute inventory refresh and a pending-job journal.
- The Master now owns a version-1 deployment manifest at `/var/lib/euryphos/deployment/manifest.json`; the authenticated manifest API reads it. The Debian installer creates/preserves it on first install/upgrades.
- `cmd/euryphos-setup` is a workstation-driven Setup app: local loopback browser UI, SSH password/private-key/agent authentication, first-use host-key verification and a Debian 13/root preflight. The Basic first-install flow handles Master + SQLite installation, health check and first primary-admin bootstrap. It measures cgroup-aware CPU/RAM, `/var/lib` disk capacity and TCP 80/8080; occupied ports and unreachable GitHub access block installation. Plan generation checks the exact pinned GitHub source-archive endpoint (HTTPS where target `curl` is available; otherwise TCP-only reachability is explicitly reported) and checks configured Debian APT repositories by downloading signed indexes into temporary state/cache directories with APT update hooks disabled. The review screen displays a SHA-256-bound plan (target, actions, source commit and installer checksum); approval rechecks remote blockers and executes the exact installer bytes held in memory. Plans expire after 15 minutes and are consumed once. A durable bounded workstation journal records Basic initial-install plan metadata and step outcomes, separate non-executable existing-deployment review records, and a schema-v4 approval-bound operation workflow. Journal schema v4 migrates schemas v1/v2/v3; private directories/files, atomic writes, a 40-operation cap and bounded event history are enforced. Existing read-only reviews retain the verified SSH host-key fingerprint, manifest SHA-256, plan digest, target identity, readiness and bounded step summaries; they contain no credentials, raw remote output, selected artifact, installer checksum or approval. On restart, unfinished initial-install operations require remote inspection and are never replayed automatically; read-only review records remain completed review snapshots. Existing Euryphos installations are never overwritten by the clean-install path. For an existing installation, Setup reads and validates the Master-held schema-v1 manifest over verified SSH, then generates SHA-256-bound Master upgrade/repair reviews. Those reviews include bounded read-only live inspection of systemd service state, active release VERSION and executable checksum, running process executable, storage capacity, local Master health and (only for the manifest-declared embedded SQLite profile) SQLite quick_check/foreign_key_check. Unsupported database backends are not probed with SQLite commands; unknown checks are never represented as passes. Existing-deployment readiness reviews remain read-only. A separate protected Setup workflow verifies the selected Euryphos release and records explicit typed approval against a saved review. Before its one-shot transaction, Setup rechecks target/live/recovery/release evidence and stores a digest-bound execution preflight. Staged artifact transfer, inactive release publication, final stopped-service SQLite snapshot, off-host-copy verification, activation, compensating rollback, interruption inspection and typed journal-only reconciliation are implemented for the supported single-node Euryphos application update. Automatic replay is prohibited. Custom topology, repair/reinstall, arbitrary reconfiguration, node changes and multi-node mutation remain disabled.
- `scripts/cluster-update.sh` remains an interim HTTPS-based helper for an existing one-Master deployment; it is not the fresh-install path and requires a trusted HTTPS certificate.
- Main Server has a separate Maintenance area. Local account creation, role changes, enable/disable, administrator-driven password resets, authenticated self-service password changes, SQLite health/integrity/foreign-key checks, optimize/passive checkpoint, verified manual backups, host-installer restore with pre-restore rollback, runtime-connected settings, read-only deployment manifest/status and filtered Maintenance audit are implemented for the single-Master + SQLite profile. Self-service password changes require the current password, enforce the 15-character minimum, revoke all active sessions and are audited; failed current-password attempts are audited. The primary administrator cannot be disabled or demoted. Read-only leaf-certificate inventory is implemented in merged PR #9; CA hierarchy metadata is implemented in merged PR #10; aggregate expiry/trust counts are implemented in merged PR #11; certificate issuance/renewal/replacement/rotation/revocation, CA lifecycle and privileged systemd controls remain gated by their prerequisite implementations. The one-time Maintenance-to-Setup workstation handoff is implemented.
- NATS runtime, the external database backend, certificate issuance/renewal/rotation/revocation, CA root/intermediate lifecycle, agent/service mTLS, Custom/multi-node Setup, distributed existing-deployment mutation/rollback, scheduled database maintenance/retention/archive, the telemetry pipeline and full fleet-management actions are not implemented. **CURRENT IMPLEMENTATION — SECURITY GAP against DEC-052:** browser HTTPS is opt-in. Read-only leaf-certificate inventory is integrated through merged PR #9. The secure one-time Maintenance-to-Setup handoff is implemented, but the operator must start Setup locally; remote process launch and browser-to-local arbitrary execution are intentionally not provided. The bounded single-node Debian 13 + SQLite Euryphos application-update transaction and recovery workflow is implemented in workstation Setup; real-host product-update qualification remains outstanding.

Re-check source and latest CI before relying on this list. Do not treat an earlier successful CI run as evidence for code changed afterward.

---

## P0 — Define and lock the lifecycle/security contracts

These are prerequisites for implementation because they define safe boundaries across the installer, server, UI and operating system.

### P0.1 Deployment manifest and lifecycle state

**Implemented foundations:** a version-1 Master-held manifest is created/preserved by the Debian installer; protected host configuration keeps connection secrets outside the manifest/application settings; the schema-v4 workstation journal durably records Basic initial-install operations and non-executable existing-deployment review snapshots, plus a separate approval-bound operation-record foundation (including manifest, plan, release-evidence and recovery-copy bindings); and Setup can inspect the manifest, capture live read-only facts and render digest-bound preview plans without changing the live server.

**Still required:**
- Extend the manifest and schema-compatibility contract as additional roles, endpoints, trust roots and component versions become supported.
- Define durable existing-deployment lifecycle records that include the exact approved operation, initiating principal, manifest/live-state fingerprint, selected artifact, approval, verified backup reference, per-step outcomes, errors and rollback/resume state.
- Make every future remote step idempotent or explicitly detect whether it already ran; uncertain remote outcomes must require fresh inspection.
- Define and test application/database schema compatibility rules and supported upgrade/repair version transitions.

Acceptance: Setup can inspect and render a read-only deployment plan from the Master manifest without changing the live deployment; an approved operation is not enabled until its durable state, backup and rollback contracts pass their own tests.

### P0.2 Privilege and trust boundaries

**Implemented foundations:** Setup serves its browser UI only on workstation loopback, protects local API calls with a per-session token, uses first-use SSH host-key verification and a fixed set of remote operations, and does not expose an arbitrary shell/SQL command field. The Main Server runs as the unprivileged `euryphos` service account; host recovery/restore actions run through the root installer.

**Still required:**
- Define the complete process/privilege diagram and the narrow allowlist for each privileged host operation.
- Add a constrained host-level helper for operations that cannot be safely delegated to the application account; the browser-facing Setup and Main Server processes must not run as root.
- Define authorization for local console, SSH tunnel, Maintenance-launched Setup and break-glass operations.
- Threat-model CSRF, session theft, local privilege escalation, malicious upload paths, symlinks, file replacement, command injection, replay and workstation journal disclosure.
- Complete security review of privilege escalation and every privileged operation's authorization and audit requirements.

## P1 — Separate Setup, Maintenance and fleet management

### P1.2 Additional topology and deployment-profile support
- Keep the currently executable profile limited to one Master with embedded SQLite; do not claim local NATS is present until the P3.1 broker/runtime integration is implemented.
- Keep Custom and all unimplemented component-placement choices disabled. Enable a choice only after its installer, runtime integration, certificate/trust handling, health checks, update path and rollback behavior are implemented and tested together.
- After NATS and the external database adapter exist, add supported colocated and remote component placement with explicit host identity, SSH authorization, port, TLS identity and health-check configuration.
- Complete multi-node validation for DNS, package-repository and inter-node connectivity, resource capacity, certificate trust and component/version compatibility before any host is mutated.
- Do not silently SSH to remote hosts, copy their private keys or provision them without a separately approved remote-host workflow.
- Acceptance: every selectable deployment profile and component placement has an end-to-end installation, verification and rollback test; unsupported combinations remain disabled or are rejected before mutation.

### P1.4 Main Server → Maintenance (implemented for the current Master + SQLite profile; dependency-gated scope remains)

Implemented in the current increment:
- Persistent Maintenance navigation and a Maintenance landing page are served by the always-running Main Server, separate from fleet navigation.
- Account administration is in Maintenance → Accounts: list/create accounts, set administrator or enrollment-only role, enable/disable accounts and reset another user's password. A signed-in administrator can also change their own password from Maintenance using the current password.
- The primary administrator cannot be disabled or demoted. Active administrator-count checks protect the last active administrator.
- Role changes, password resets, self-service password changes and disablement revoke the target user's active browser sessions. Account create/role/enable/disable/reset/change operations are written to the audit log; rejected current-password attempts are also recorded.
- The authenticated host break-glass password reset is complete: `scripts/install.sh reset-password` securely prompts for a new primary-admin password, updates the verifier in SQLite, revokes sessions and audits the operation without restarting the service or deleting customer data. Login displays the recovery command; another active administrator can reset other users. No unauthenticated web reset endpoint is exposed.
- Database Maintenance exposes SQLite connectivity/storage/WAL status and core row counts; quick/full integrity checks plus foreign-key validation; `PRAGMA optimize` and passive WAL checkpoint; and manual consistent backups created via SQLite `VACUUM INTO`. Backups are private, read-only verified (quick_check, foreign_key_check, expected schema and active administrator), SHA-256 hashed, audited and downloadable.
- Restore is executed by the root installer while the service is stopped, not by the live server process. The operator must type an explicit confirmation; the selected backup and current database are checked; a verified pre-restore snapshot is retained; the replaced database is verified; the installer restarts and health-checks a previously active service and restores the pre-restore snapshot on a failed health probe.
- Maintenance → Settings marks only runtime-connected controls as editable: `devices.online_grace_seconds` and `jobs.stale_after_seconds`. Changes validate, persist and apply immediately; environment-variable overrides take precedence and appear read-only. Other persisted defaults (retention, scheduled database maintenance, agent check-in interval, default job timeout/retry) remain labeled planned/read-only until their runtime consumers are implemented. Maintenance → Deployment displays the Master-held manifest and node/component data read-only; existing-deployment actions are not presented as available.
- Maintenance and Fleet audit pages now use separate, validated `scope=maintenance|fleet` filters. The unscoped audit API remains available for combined review.

Remaining (dependency-gated or separately sequenced):
- Complete certificate lifecycle operations: approval-bound leaf renewal/replacement/rotation with rollback, revocation semantics, CA root/intermediate recovery, rotation and proactive notification delivery; aggregate 30/90-day expiry/trust counts are implemented in merged PR #11; public root/intermediate metadata inventory is implemented in merged PR #10; the first read-only leaf-certificate inventory is in PR #9.
- Add start/stop/restart/reload controls only after a constrained host-level helper, explicit service allowlist, authorization model and rollback/audit contract exist. The current Main Server and SQLite health can be observed through the Maintenance page/API; no privileged systemd controls are exposed.
- Maintenance-to-Setup handoff is implemented: Maintenance issues a short-lived single-use code, Setup redeems it over the already verified SSH connection, and both issuance and redemption are audited. The workstation operator still starts Setup locally. Do not add browser-to-local arbitrary process execution or reusable credentials.
- Scheduled background database maintenance, automatic retention, offload/archive and restore-drill automation remain in P4; the current Maintenance tools are operator-triggered and SQLite-specific.
- Preserve the host root/installer `reset-password` route as the browser-independent break-glass path. An unauthenticated login reset remains intentionally absent until a verified external recovery provider/channel is configured.
- Continue authorization checks on every endpoint, CSRF protection for browser mutations, safe last-administrator/primary-account invariants, and tamper-evident/off-host audit protection as a separate security requirement.

Acceptance:
- Account administration and password changes/resets are only exposed through authorized Maintenance routes; protected administrator invariants, session revocation, audit and CSRF checks have tests.
- The root installer reset works against an installed active primary account without stopping the service or discarding customer data; the recovery instructions appear on the login page.
- SQLite health/integrity/foreign-key checks, optimize/checkpoint, consistent backup creation/list/download and root-only stopped-service restore are authenticated or host-authorized as appropriate, audited and tested. Restore retains a verified rollback snapshot and health-checks reactivation.
- Live device-presence and stale-job thresholds are editable, audited, immediately applied and covered by tests; environment overrides are read-only. Planned persisted defaults are identified as not runtime-connected. Read-only deployment manifest inspection and filtered Maintenance audit are available to administrators.
- PKI/TLS, privileged systemd operations and existing-deployment Setup launch remain disabled until their dependent runtimes and safety/rollback controls pass their own acceptance tests.

### P1.5 Manifest-driven reconfiguration and remote update orchestration

- Keep the deployment manifest on the Master as the sole source of truth; do not require operators to maintain or carry a local cluster layout file.
- **Implemented read-only discovery:** the workstation Setup UI can connect to an existing Debian 13 target over the verified SSH channel and read `/var/lib/euryphos/deployment/manifest.json` without a Master HTTPS dependency. It rejects symlinked directories/files, non-`euryphos` ownership, non-0600 permissions, empty/oversized files, unsupported schema versions, duplicate node identities and a missing Master node. The UI shows a read-only deployment/node/component summary and exposes no mutation action.
- **Workstation operation journal, signed-release verification and approval workflow implemented:** `cmd/euryphos-setup/journal.go` uses schema v4 and migrates v1/v2/v3. It persists initial-install progress, distinct read-only `existing_review` records, and separate `existing_operation` records; keeps at most 40 records and evicts older reviews before completed installs. A review stores target/host-key identity, manifest/plan/live-state fingerprints, readiness, impact, timestamps, bounded steps and verified same-host/off-host backup filename/size/SHA-256 evidence. `cmd/euryphos-setup/release_verifier.go` resolves the exact semver Git tag to a commit, downloads the architecture-matched Linux archive and `SHA256SUMS` from the canonical GitHub release API into bounded private temporary files, re-hashes both, requires the selected archive's unique SHA-256 entry to match, then separately runs `gh attestation verify` on the archive and checksum manifest. The verifier requires GitHub CLI >=2.63.0 with strict signer-workflow/source-ref/source-digest/self-hosted-runner flags; it validates the canonical repository and ID, exact tag/ref/commit, certificate issuer/owner/repository/SAN, verified timestamp, SLSA predicate/build type, external workflow metadata, hosted-runner/repository ID, `runDetails.builder.id`, resolved source dependency and exact subject filename/SHA-256. It deletes temporary download files after verification and stores only hashes/metadata. `cmd/euryphos-setup/existing_operation_http.go` and protected loopback/local-token routes create an approval-pending record only from the exact saved review ID/digest and the active verified SSH target; before creation Setup re-reads the Master manifest and live release/SQLite identity and requires fresh integrity and storage-headroom checks. The distinct operation binds target, host key, manifest/live fingerprints, same-host/off-host backup fingerprints, selected release evidence, impact and initiating SSH account. The UI shows the full evidence and requires the exact typed phrase from that same SSH account within 15 minutes. Approval records only approval and does not itself mutate the remote target. A separate guarded activation operation now re-verifies the actual recovery files, staged archive, prepared payload, published release and signed provenance immediately before mutation; requires a second exact typed activation phrase; journals the one-shot transaction; and attempts compensating rollback. Interrupted outcomes require fresh read-only inspection and explicit typed journal-only reconciliation of a fully verified candidate-active, candidate-inactive or previous-release-restored state. Mixed/unknown states remain blocked; automatic replay is never performed.
- **Manifest-derived review plans implemented:** `cmd/euryphos-setup/existing_plan.go` builds SHA-256-bound, read-only Master upgrade/repair reviews from a fresh SSH manifest read. It summarizes nodes, roles, platforms and components; recognizes only the single-node embedded-SQLite profile; blocks unsupported profiles, additional nodes, roles, components, platforms and database placements; warns when the SSH target differs from the Master identity; and lists expected impact and required backup, artifact, compatibility, approval, verification and rollback checks.
- **Live preflight implemented for existing Basic-profile targets:** `cmd/euryphos-setup/live_inspection.go` performs a bounded, 60-second, read-only SSH inspection of systemd state, active release VERSION and executable SHA-256, running process executable, free/total storage on `/var/lib/euryphos` and `/opt/euryphos`, the local Master health endpoint and SQLite quick_check/foreign_key_check only when the validated manifest declares embedded SQLite. The measured SQLite size includes its WAL file; required recovery headroom is at least 10% or 64 MiB. Unsupported/external database profiles do not run SQLite probes. The plan digest binds all returned live facts; failed/unknown critical checks are surfaced and block readiness rather than being treated as passes. The preview does not select/verify a target release, approve, execute, resume or roll back a change.
- **Protected same-host SQLite recovery snapshot implemented:** `cmd/euryphos-setup/existing_backup.go` and `existing_backup_http.go` expose a separate local-token-protected action for a fresh, journaled review of the supported single-node embedded-SQLite profile. Before remote work, Setup rechecks the verified SSH host-key fingerprint, Master manifest fingerprint, installed release/binary identity, SQLite integrity and data-filesystem headroom. The fixed remote script uses `sqlite3 -readonly ... .backup` so the live service is not stopped and the active database is not modified; it checks the real database/WAL size and backup filesystem headroom, refuses symlinks/unsafe paths and never overwrites an existing deterministic backup. The resulting file is root:euryphos mode 0640: the unprivileged Main Server service can read it for the existing authenticated Maintenance → Database backup download flow, but cannot modify the backup contents. It is verified for quick_check, foreign_key_check, required Euryphos schema tables, at least one active administrator and exactly one active primary administrator. The restore path accepts the same mode-0640 file format and tests the positive restore path, pre-restore snapshot and audit outcome. A malformed backup is rejected before a rollback file is made or live database rows are changed. Setup records file name/size/SHA-256 and bounded step state in the workstation journal. A timed-out/interrupted result is marked unknown and the deterministic file must be re-verified before reuse. The operator can download the snapshot through Maintenance → Database, move it to separate storage and select that file in Setup. The host restore success path is also tested with a mode-0640 snapshot: `cmd/euryphos-server/main_test.go` verifies it is accepted, a pre-restore snapshot is preserved and verified, restored data invariants hold and the restore audit event is written. Restore failure tests now cover malformed input rejected before database mutation, WAL symlink rejection before SQLite opens the live database, and compensating rollback after an injected post-activation audit-write failure; the original database rows are verified after rollback. Manual retention cleanup is implemented: only ordinary server-created mode-0600 backups owned by the running service account and older than 90 days are candidates. Deletion re-verifies the SQLite file, requires an off-host-copy operator attestation and exact typed confirmation, preserves the newest verified server backup, and refuses to leave fewer than two verified server backups. Setup-created mode-0640 snapshots and all pre-restore rollback snapshots are excluded. The action is audited and runs only when an administrator explicitly requests it; there is no automatic purge. `cmd/euryphos-setup/existing_backup_offhost.go` streams the selected file through the workstation app, compares its exact filename, size and SHA-256 with the journaled snapshot, and discards the bytes. It records the successful file fingerprint and a non-secret destination label. This verifies the selected file's bytes; the destination label is operator-provided and Setup cannot independently inspect the physical storage location.
- **Tagged Linux release packaging, SLSA provenance attestation and installer enforcement implemented; not yet exercised by a real release tag:** `scripts/package-release.sh` builds the installer's exact `euryphos-linux-amd64.tar.gz` and `euryphos-linux-arm64.tar.gz` assets from tagged source, embeds the exact tag in each `VERSION`, validates archive contents, emits `SHA256SUMS` and only publishes the complete local output directory after both archives validate. `.github/workflows/release.yml` runs tests/vet, packages both architectures, generates signed SLSA provenance attestations for both archives and `SHA256SUMS` with `actions/attest@v4.2.2` pinned to commit `1e69f48acb82d1966a394da916b4c1698aa569d6`, and creates the corresponding GitHub Release assets. `.github/workflows/go.yml` tests the packaging, checks required attestation workflow permissions/action pin, and verifies the installer runs two attestation checks before extraction. `scripts/install.sh` installs GitHub CLI from its official signed APT repository after validating the published keyring SHA-256, then runs `gh attestation verify` on the archive and `SHA256SUMS`, requiring the Euryphos release workflow, SLSA provenance predicate, Actions OIDC issuer, hosted runner identity and exact `refs/tags/$VERSION`. Any failure blocks extraction. Normal CI passed for the attestation workflow commit `1d1d54a74aea4ac28386d6ba5de93846ed91b7b1` (run [46500684054](https://github.com/gitarman94/Euryphos/actions/runs/46500684054)). Installer enforcement, including checks for both attestation subjects before archive extraction, passed full CI at commit `a8261b8bb6f9c9affe95c3f4112759c19bf826f9` (run [46502973667](https://github.com/gitarman94/Euryphos/actions/runs/46502973667)); this also passed tests, vet, shell validation, release packaging, server/Setup builds and Windows/macOS cross-compilation. No production version tag has been created and no real release attestation/installer verification has yet been exercised, so a production target version cannot yet be selected.

- **Remaining P1.5 delivery sequence:**
  1. **Disposable Euryphos product-update qualification.** Run the supported single-node application update on a disposable Debian 13 systemd/SQLite host. This tests Euryphos binaries, service configuration and SQLite compatibility only; it must not run `apt upgrade`, change Debian packages or upgrade the host OS. Inject failures at service stop/start, current-link switch, unit replacement/daemon-reload, API/UI health, SQLite integrity/restore, SSH loss, Setup termination and disk-full. Verify the original active/inactive and enabled/disabled state, exact data restore and off-host recovery copy. CI contract tests do not replace this product-update drill.
  2. **Published application artifact check (later release task, not a coding gate).** The GitHub release workflow packages versioned Euryphos Linux binaries, `SHA256SUMS` and provenance attestations. No public Euryphos version has been published yet; once a normal product build is ready to publish, exercise that workflow and confirm the installer consumes the published Euryphos artifacts. This is not an OS update and does not block continued feature development.
  3. **P1.6 certificate and service trust.** Continue from the purpose-bound validation foundation into protected CA/key storage, CSR/import, HTTPS for the Master UI/API and verified internal service trust. Keep TLS/mTLS-dependent options disabled until runtime validation and rollback are implemented.
  4. **P1.5.5 multi-node lifecycle.** Multi-node installation, node add/remove, distributed upgrade, Custom topology and multi-Master remain disabled. Resume only after P1.6 service identity/internal mTLS and trust, messaging, external database support, component installers, remote authorization, dependency ordering, health checks and rollback contracts are implemented and qualified together.

- Reinstall/repair, node add/remove, topology changes and coordinated component upgrades remain unavailable. Keep Custom, multi-node, NATS and external SQL Server disabled until their runtimes, trust configuration, installers, health checks and recovery paths exist.
- The orchestration engine must order dependencies, verify every supported node before mutation, enforce concurrency limits, stop on unsafe partial state, and resume/rollback only where component contracts explicitly permit it.
- Continue to separate operator authentication from host authorization. Current workstation app uses SSH password, key or agent; AD-style usernames work only when the target SSH/PAM authentication accepts them. GSSAPI/Kerberos and Entra/Azure-specific SSH auth remain future adapters.
- Support Linux remoting through OpenSSH with host-key verification and host-local privilege elevation. Add Windows remoting only through a separately designed and tested WinRM/PowerShell path.
- Keep private credentials in workstation agents, OS credential stores or a dedicated secret provider. Never store passwords/private keys in the Master manifest.
- Acceptance: from an admin workstation with no local cluster file or Master HTTPS dependency, an authenticated operator can retrieve the Master manifest over SSH, preview target/impact, approve once, execute supported component updates, and inspect per-node results. Unsupported roles/topologies fail before any target is changed. The initial-install journal must remain private, bounded, durable across process restarts and free of reusable credentials; interrupted operations must be inspected before any recovery action.

## P2 — Certificate and service trust infrastructure

The P1.6 implementation sequence advances this platform-independent PKI/TLS workstream. Certificate purposes and validation rules must not depend on Debian paths, APT packages or a particular service manager.

### P1.6.1 Purpose-bound X.509 identity validation (implemented foundation)

- `cmd/euryphos-server/certificate_identity.go` defines distinct purposes for browser HTTPS, internal service server identity, internal service client identity and endpoint/device identity. Telemetry encryption is explicitly not treated as a TLS identity.
- Validation requires a certificate/private-key pair and an explicit trusted CA bundle. It verifies the chain at a supplied validation time, checks validity dates, rejects CA certificates as leaf identities, requires exactly the purpose-specific EKU, requires an exact DNS/IP SAN for server identities or exact URI SAN for service/device identities, and rejects weak or unsupported private-key algorithms (RSA below 3072 bits and ECDSA below 256 bits).
- PEM input and chain sizes are bounded; malformed blocks, non-CA trust roots/intermediates, mismatched keys, untrusted chains, ambiguous EKU and telemetry-encryption-as-TLS use are rejected.
- Regression tests cover valid browser/service/device identities, wrong EKU/SAN, untrusted roots, expired certificates, mismatched keys, malformed trust bundles, trailing PEM data and weak keys.
- This increment is validation groundwork only: no CA or leaf certificate is generated, no private key is persisted, no certificate is uploaded, no listener is switched to HTTPS, and no mTLS path is enabled yet.

### P1.6.2 CA custody and protected key storage — initial implementation merged; qualification open

**Selected trust model**

- Customer-provided PKI is the preferred enterprise path. Euryphos generates each service key on its destination host, exports only the CSR, imports the customer-signed leaf and issuer chain, and never receives or stores the customer CA private key.
- The Euryphos-managed private CA uses a two-tier hierarchy: an offline root CA and a distinct online issuing intermediate. The root private key is created and retained on an administrator-controlled offline workstation or HSM-backed trust authority. Only its public certificate is installed on Euryphos hosts. Setup temporarily uses the protected root key to sign an intermediate CSR; the root key is not copied to the Master and is not stored in the Setup journal, manifest, database, environment file, application release or ordinary backup.
- The intermediate private key is generated on the Master and stored root-owned, mode 0600. Only a fixed-purpose root helper invoked by the verified-SSH Setup workflow may use it to sign approved CSRs. The unprivileged `euryphos` server process must never read the root or intermediate signing key.
- Each service leaf private key is generated on the host where that service runs. The leaf key is root-owned and readable by only that service account/group; the service can read but cannot replace or rotate its own key. A service private key is never copied to another host.

**Linux path and permission contract**

- CA/intermediate signing material: `/etc/euryphos/pki/private/`, directory `root:root 0700`, private key `root:root 0600`.
- Public trust chain: `/etc/euryphos/pki/trust/ca-chain.pem`, directory `root:euryphos 0750`, chain file `root:euryphos 0640`.
- Master leaf identity: `/etc/euryphos/pki/services/master/tls.key` and `tls.crt`; directory `root:euryphos 0750`, key `root:euryphos 0640`, certificate `root:euryphos 0640`. The Master daemon receives read access only; it does not own or write these files.
- Future service identities use distinct directories and service-specific groups. Do not grant the common `euryphos` group read access to keys for unrelated services.
- Paths are fixed by the host helper, not supplied as arbitrary API or UI paths. Every path component is checked for symlinks and unexpected ownership/type before use. Creation uses restrictive umask, exclusive temporary files, fsync and atomic rename. SELinux labels are handled by the later cross-distribution adapter; disabling SELinux is never an acceptable workaround.

**Cryptographic profile and lifecycle defaults**

- Default generated service keys use ECDSA P-256 with SHA-256 signatures. Customer-supplied RSA keys must be at least 3072 bits; supported alternatives must pass the common validator and compatibility tests.
- Default validity targets: offline root 10 years, issuing intermediate 3 years and service leaf 90 days. A leaf renewal review begins 30 days before expiry. These are product defaults, not a promise of automatic rotation; activation remains a separately approved and verified operation.
- Every CA and leaf has a stable fingerprint, serial number, issuer fingerprint, purpose, exact SAN/EKU, validity period and lifecycle status. These public metadata may be recorded; private keys and passphrases never enter SQLite.
- Replacement must be staged as new material and validated against the active trust chain and exact identity. P1.6.4.1 starts that staging foundation in root-only pending slots; it deliberately does not install or activate the candidate. A later lifecycle increment must perform an approval-bound switch, retain the prior key/certificate for rollback, and complete listener health checks before retiring the prior identity.
- Use the Go library `filippo.io/age` v1.2.1 for encrypted offline-root exports. Its tagged `go.mod` declares Go 1.19 compatibility and its license is BSD-3-Clause. Use the standard age v1 passphrase format via `ScryptRecipient` and `ScryptIdentity`, explicitly set the generation work factor to 18 and cap decryption at 22, and bound encrypted input size. Pin the dependency and test interoperability with the age CLI. The upstream v1.3.2 line requires Go 1.25, so do not raise Euryphos's Go 1.23 baseline solely for this feature; reconsider only during an intentional toolchain upgrade. References: [age v1.2.1](https://github.com/FiloSottile/age/tree/v1.2.1), [go.mod](https://github.com/FiloSottile/age/blob/v1.2.1/go.mod), [license](https://github.com/FiloSottile/age/blob/v1.2.1/LICENSE), [Go API](https://pkg.go.dev/filippo.io/age@v1.2.1).
- The offline root backup is operator/customer-controlled and separate from the Euryphos database backup. The online intermediate-key backup is also separately protected; neither is silently bundled into ordinary application or SQLite backups. Root loss, intermediate compromise, CA replacement and dependent-leaf reissuance require explicit recovery procedures.

**Implementation boundary**

The initial P1.6.2 implementation is merged in PR #6. P1.6.3 Setup CSR, customer-PKI import and internal-CA issuance workflows are merged in PR #7. Remaining CA/key-storage interoperability, backup/recovery, failure-injection and real-target permission/SELinux work is qualification work within these increments. Browser HTTPS runtime is merged in PR #8; the read-only Maintenance leaf-certificate inventory is merged in PR #9 at `3760a3581850b547c23745d8e8ef72bffdedaf82`; CA root/intermediate metadata inventory is merged in PR #10 at `11fb03fba2191c505d58b2f2427e63f33c9eda82`; the aggregate expiry/trust summary is in progress as the next Maintenance UI increment. Agent/service mTLS, NATS runtime trust, CA lifecycle, issuance/renewal/rotation/revocation and privileged Maintenance controls remain P1.6.4. The current agent/Setup HTTP API remains unchanged. No live deployment has been reconfigured by these implementation slices.

**Acceptance**

- The Master process cannot read CA signing keys and cannot write certificate directories.
- Root/intermediate/service keys are distinct; each service's key remains on its destination host.
- Customer PKI import never asks for or persists the customer's CA private key.
- Root and intermediate compromise/rotation paths are documented and tested before enabling signing.
- Symlink, path traversal, owner/mode, malformed PEM, key mismatch, invalid identity, expiry and interrupted/low-disk writes fail closed without replacing the active material.
- Logs and workstation journals contain only operation IDs, fingerprints, serials, role/identity and outcomes—not private-key bytes, passphrases or raw secret files.

### P1.6.3 Setup certificate workflows

**Merged implementation:** PR #7 is merged into `main` at `1d841a039eb7173ea0c090bd804a0f207d32ca6e`, on top of P1.6.2 PR #6.

- **Customer-PKI Master browser HTTPS:** the Master generates and retains its private key and CSR. Setup imports a customer-signed leaf/issuer chain and optional public trust bundle; the target validates exact purpose/SAN/EKU, chain/trust, validity and key match before storing inactive material.
- **Euryphos-managed two-tier CA:** local Setup generates the offline P-256 root and age/scrypt-encrypted private-key export. The root key is backed up offline with its passphrase stored separately. Setup creates/retrieves the online intermediate CSR on the Master, signs it locally with the offline root, and sends only the public intermediate/root chain back to the Master. The intermediate private key remains root-only.
- **Master browser leaf:** Setup invokes the fixed helper to issue a 90-day leaf from the target-held CSR and stored key. The leaf plus intermediate chain is validated and stored inactive. Repeated issuance returns the matching stored certificate rather than generating a new serial.
- **Additional internal identities:** separate CSR/key/certificate slots are implemented for `master/internal_service_client` (Master-to-NATS client), `nats/internal_service_server` (NATS listener), and `nats/internal_service_client` (future NATS cluster client). Identities are bound to deployment ID and node ID through the typed identity and URI SAN. Server identities require DNS/IP SANs and serverAuth EKU; clients reject endpoint SANs and use clientAuth EKU.
- **Customer PKI and internal CA for service identities:** local-token-protected Setup routes create/retrieve each CSR, issue through the installed intermediate, or import a customer-signed leaf chain plus public trust bundle. The target generates and retains private keys; no customer CA private key is requested or transferred. CSR retrieval, issuance and identical imports are retry-safe.
- **Storage isolation / current limitation:** service and purpose use separate fixed directories under `/etc/euryphos/pki/services`. The current files are root-owned and readable by the existing `euryphos` group; this is not yet a dedicated NATS service-account boundary. Dedicated service users/groups must be designed and qualified together with the future NATS runtime/installer.
- **No silent replacement:** partial or mismatched key/CSR state is rejected. Existing different trust roots, service keys or leaf certificates are not overwritten. Certificate/key rotation with overlap, rollback and revocation is a separate lifecycle operation and is not implemented here.
- **Boundaries:** the offline root private key never reaches the Master, and the unprivileged Master service cannot read the online intermediate key. Setup still stores internal-service certificates inactive; the Master browser leaf is consumed only when the separate opt-in HTTPS listener is enabled. No NATS runtime or mTLS policy is activated, and this runtime increment does not change the SQLite schema or automatically restart or reconfigure a live service.

The multi-role code and regression tests passed the full GitHub Actions validation job at code head `3a9772cc63d31651ca7edeca0ce3fdbff0eaf1d0` ([run 46658245541](https://github.com/gitarman94/Euryphos/actions/runs/46658245541), [run 46658235197](https://github.com/gitarman94/Euryphos/actions/runs/46658235197)). The merged documentation head also passed ([run 46658593237](https://github.com/gitarman94/Euryphos/actions/runs/46658593237), [run 46658575847](https://github.com/gitarman94/Euryphos/actions/runs/46658575847)). The merged main commit `1d841a0` passed full post-merge CI ([run 46662634102](https://github.com/gitarman94/Euryphos/actions/runs/46662634102)); the following documentation/status sync commit also passed ([run 46663102427](https://github.com/gitarman94/Euryphos/actions/runs/46663102427)). Both code and documentation workflows passed the complete validation job, including tests, vet, shell checks, Linux release packaging, installer/provenance checks, server/helper builds and Setup Linux/Windows/macOS builds. Tests cover separate service identity slots, target-key-bound CSR storage, idempotent issuance/import, identity substitution rejection, customer trust replacement refusal and no trust side effect after a rejected certificate replacement.

**Still open within P1.6.3:** approved certificate/key replacement and rotation with rollback; offline-root/intermediate backup and recovery drills; low-disk/fsync/rename failure injection; and actual target ownership/mode/SELinux qualification. Dedicated OS service users/groups wait for NATS runtime integration. Agent/service mTLS and Maintenance renewal/inventory remain P1.6.4.
 
### P1.6.4 Runtime trust enforcement and Maintenance lifecycle

**P1.6.4a — browser HTTPS runtime (merged PR #8)**

- The Main Server opts into a browser HTTPS listener with `EURYPHOS_HTTPS_ENABLED=true`, `EURYPHOS_HTTPS_SERVER_NAME=<DNS-or-IP-SAN>` and optional `EURYPHOS_HTTPS_LISTEN` (default `:443`). The setting is off by default to preserve existing installations.
- The Linux server reads the Master browser key, certificate chain and explicit trust roots from the fixed root-owned PKI store. Startup verifies key correspondence, the configured DNS/IP SAN, the browser-server EKU, certificate validity and the trusted chain. A missing/invalid identity is a startup error; it does not fall back to cleartext when HTTPS is enabled.
- **Historical implementation detail:** when the opt-in HTTPS listener was enabled, browser UI pages and browser-origin API calls shared that TLS listener. This does not satisfy DEC-052 while any plaintext application listener remains.
- The existing HTTP API listener remains for current agents and workstation Setup compatibility. It is not protected by this increment and must be restricted to trusted networks. Agent TLS/mTLS is not yet implemented. This is not a claim that all Main Server traffic is encrypted.
- Focused tests cover flag parsing, invalid server name/SAN, untrusted and expired certificates, protected-store reads, same-origin UI/API routing, custom HTTPS ports and HSTS. Branch CI passed ([run 46668881388](https://github.com/gitarman94/Euryphos/actions/runs/46668881388)); post-merge `main` validation is tracked separately ([run 46671274002](https://github.com/gitarman94/Euryphos/actions/runs/46671274002)). No HTTPS listener is enabled by default or automatically activated on a deployment.

**Remaining P1.6.4 work**

- Complete certificate lifecycle integration in Maintenance: approval-bound leaf renewal/replacement/rotation, revocation semantics and safe rollback; add CA root/intermediate recovery/rotation. Leaf metadata/expiry inventory is implemented in merged PR #9; public CA hierarchy metadata is implemented in merged PR #10. Key material must never be returned to the browser or persisted in the ordinary database or audit log.
- Enforce HTTPS for all endpoint-agent transport and secure enrollment. Plan a controlled migration of existing deployments to HTTPS, but do not retain a plaintext compatibility listener or HTTP fallback.
- Master↔NATS uses mTLS plus NATS authentication and subject-level authorization once NATS runtime is implemented.
- NATS cluster routes use separately configured cluster TLS/mTLS.
- Master↔SQL Server uses verified server TLS/hostname plus least-privilege database credentials; do not assume ordinary SQL Server TDS uses the same client-certificate mTLS model as NATS.
- CA/root/intermediate recovery, certificate rotation overlap, revocation semantics, filesystem failure injection and actual target owner/mode/SELinux qualification remain required; certificate expiry must never be handled by silently disabling validation.
- Acceptance: invalid, untrusted, wrong-host and expired peer certificates fail closed; renewal/rotation can complete with old identity retained until a health-checked switch, and no private keys are exposed to the browser, UI, logs or journals.

## Cross-repository enterprise-readiness audit — 2026-12-02

### Assessment

The architecture is directionally sound for an enterprise systems-management product, but the current implementation is **not production-ready and is not yet an enterprise endpoint-management release**. The central server has meaningful foundations; the end-to-end agent control plane and actual endpoint qualification are the limiting factors.

**Implemented server foundations:** SQLite device and normalized inventory tables; enrollment/approval/revocation and duplicate-device merge; device details and inventory history; static/dynamic groups; durable job/target records, delivery claims and job alerts; account/session management and audit records; Setup lifecycle and recovery work; protected PKI/CRL workflows; optional NATS mTLS health-probe infrastructure; browser HTTPS; Linux APT/DNF packaging and SELinux policy source.

**Implemented agent foundations:** Go client, initial Linux/Windows system/hardware/network/storage/service/software inventory providers, enrollment with per-device bearer credentials, heartbeat and HTTP job polling, persistent pending-job journal in the local JSON config, and initial typed service control. Agent P5.1.1 now rejects HTTP by default and refuses API redirects.

**Material gaps to close before enterprise claims:**
- Agent execution: the real executor currently implements inventory refresh and service control. Patch scan/install, software install/uninstall, configuration apply, reboot/shutdown and agent update are not implemented despite the server accepting those action names. Keep them unavailable/clearly unsupported in operator UX until real executors exist.
- **HTTPS-only requirement (DEC-052):** current code still has opt-in browser HTTPS and a plaintext compatibility listener. Remove both; Setup must provision a server certificate before first launch and support routine replacement. No plaintext application path is permitted.
- Endpoint runtime: Linux agent service currently runs as root. Windows has inventory and service-control source but no Windows service installer/lifecycle. macOS is a later platform. The encrypted local segment store, telemetry spool/rollups and signed self-update/rollback remain outstanding.
- Product depth: performance telemetry, patch discovery/deployment, software lifecycle, desired-state configuration/drift, compliance reporting and staged fleet rollout are not complete.
- Operations: no real Linux or Windows server-agent vertical-slice qualification has been demonstrated; no tagged server or agent release has completed published-artifact installation qualification; no RHEL/Rocky/AlmaLinux runtime support is certified; no representative fleet load, HA/failover or disaster-recovery results exist.
- Enterprise controls: fine-grained RBAC, MFA/SSO, independent threat/security review, high-impact change approvals, and measured audit/recovery/scale evidence remain release gates.

### Enterprise delivery order

Continue with one small outcome per milestone, keeping server and agent changes in their correct repositories:
1. Agent transport hardening P5.1.1 is merged. Next: P5.1.2 customer trust-anchor configuration and tests.
2. Complete a real Debian 13 server + agent vertical slice: install/enroll/approve/inventory, execute one harmless typed service operation, report/verify result, revoke, reconnect and recover. Qualify Windows separately after a native Windows service installer exists.
3. Add unique device certificates and mTLS (P5.1.3), then contain the legacy plaintext API (P5.1.4) without breaking the verified-SSH Setup tunnel.
4. **PROPOSED — NOT OWNER-APPROVED:** a persistent Agent NATS/WSS connection with per-device authorization and reconnect synchronization was proposed earlier. It is not part of the approved Agent communication plan. Current Agent traffic uses the direct HTTPS machine API. Do not implement Agent NATS/WSS without a separate owner approval.
5. Complete protected local durable agent state and least privilege; then read-only patch discovery, patch execution, software/configuration lifecycle and telemetry as separately testable capabilities.
6. Finish actual platform lifecycle qualification, published signed releases, RBAC/MFA/SSO, threat review, load/failover and disaster-recovery gates before production claims.

The server browser HTTPS listener currently shares one TLS endpoint for the console and browser/API routes. This allows an agent configured with the HTTPS origin to reach the same API route, but it is not a substitute for device mTLS or a separate endpoint trust identity. The compatibility HTTP listener remains a migration concern.

## P1.7 — Cross-distribution Linux server deployment

The server application and SQLite runtime remain shared Go components. Distribution differences belong in the host-deployment adapter, not duplicated server implementations.

### Completed slices

- **P1.7.1 — Distribution identification and fail-closed support gate:** merged in PR #38 (`44276436f1d4cd06abc1219e007395e434e0eab8`). Added read-only `/etc/os-release` classification, rejected unknown and unsupported distributions before mutation, and established Debian 13 as the first installable target.
- **P1.7.2.1 — DNF dependency and baseline SELinux adapter:** merged in PR #39 (`09aaa9fb42c2d3abf104f1490a3ca69491f1c7f7`). Added DNF prerequisite operations, GitHub CLI RPM repo key verification, RHEL/Rocky/AlmaLinux 9/10 installer and Setup preflight paths, early SELinux mode checks, persistent baseline file contexts, and distribution-aware manifest metadata. PR-head validation run #46784143875 passed; post-merge main run #46784362253 and documentation run #46784487520 passed.
- **P1.7.2.2 — Euryphos application RPM release artifacts and verified staging:** merged in PR #40 at `82cd62cc27980a4aef7124641967380b7363b8ab`. Adds scriptless x86_64/aarch64 RPM transport payloads to tagged release packaging, checksums and pinned SLSA provenance; the DNF installer verifies provenance, checksum, RPM metadata, file inventory, modes and SHA-256 digests before non-installing extraction into inactive staging. It never installs the RPM into the host database or executes package scriptlets. PR-head runs #46792450629 and #46792443606 passed, including both-architecture byte-for-byte round trips.
- **P1.7.2.3 — SELinux process confinement:** merged in [PR #41](https://github.com/gitarman94/Euryphos/pull/41), squash commit `aec915d8aab0dd7e306759b69f95289aad05645d`. Adds separate server, root PKI-helper and NATS process domains; dedicated labels for binaries, SQLite/application state, NATS state/configuration, role-separated PKI material, activation journals and Euryphos systemd units/symlinks; constrained systemd control and local health-probe network rules; and a fail-closed policy lifecycle that does not change SELinux mode or overwrite administrator-defined port mappings. The module compiles against AlmaLinux 9 targeted policy and is packaged in the Linux tar/RPM payloads. PR-head workflows #46868929931 and #46868917718 passed; post-merge `main` run #46869393001 passed. Real-host AVC and install/upgrade/recovery qualification remains P1.7.2.4.
 
### Next small increments

P1.7.2.3 is merged in PR #41 (squash commit `aec915d8aab0dd7e306759b69f95289aad05645d`). Its exact-head workflows #46868929931 and #46868917718 and post-merge main workflow #46869393001 passed. The module compiles against the AlmaLinux 9 targeted policy and is included in both Linux archive and RPM payloads. This is code/CI validation only; no live host has been qualified.

P1.7.2.4 is split by one outcome per gate. Do not combine these into one qualification milestone:

**Release and RPM path**
- **P1.7.2.4a.1 — Tagged-release provenance gate: completed.** PR #42 merged at `c56d06572ba34c2d9bdaab84e12067a6ded24a83`. The release workflow verifies SLSA provenance for both architecture tar archives, both RPM assets and `SHA256SUMS` before publication. PR validation runs #46873007453 and #46872981409 passed. Post-merge `main` validation run #46873868708 was in progress at the time of this update; verify its final result before treating main validation as complete.
- **P1.7.2.4a.2 — Publish and verify one approved release candidate:** create one explicitly approved semantic-version tag; confirm the release contains the expected amd64/arm64 tar and RPM assets plus `SHA256SUMS`; verify all five attestations against the exact tag and check all four payload digests. Do not perform a target install in this gate.
- **P1.7.2.4a.3 — Consume the published RPM on one disposable RHEL-compatible VM:** use the normal installer path; verify architecture selection, provenance/checksum validation, rejection of RPM scriptlets, exact payload staging and SELinux module handling without changing SELinux mode. This is an artifact-consumption smoke, not full OS certification.

**Debian 13 reference path**
- **P1.7.2.4b.1 — Clean install and service smoke:** on a disposable Debian 13/systemd target, run the supported APT/tar path, verify service ownership, API/UI health and SQLite creation/write/read. Confirm the RHEL policy artifact is not installed or loaded.
- **P1.7.2.4b.2 — Product upgrade and rollback:** qualify one application upgrade and one deliberately failed activation/rollback. Confirm the host OS and unrelated packages remain unchanged and the previous release remains recoverable.
- **P1.7.2.4b.3 — SQLite backup and restore:** restore a consistent snapshot and verify integrity, foreign keys, administrator invariants, application records and audit data.
- **P1.7.2.4b.4 — Reboot recovery and uninstall:** qualify restart/reboot behavior, recovery from an interrupted product operation, and removal of Euryphos-owned files/services while preserving retained data and unrelated host state.

**First enforcing RHEL 9 path**
- **P1.7.2.4c.1 — Clean install under SELinux Enforcing:** on one disposable RHEL 9 target, verify DNF, scriptless RPM staging, policy installation, labels, executable transitions and service startup. SELinux must remain Enforcing.
- **P1.7.2.4c.2 — Runtime confinement smoke:** verify SQLite writes, Master/NATS mTLS health, PKI role separation and expected SELinux allow/deny behavior. Review AVCs; do not use permissive rules, `setenforce 0` or generated `audit2allow` rules to make tests pass.
- **P1.7.2.4c.3 — Upgrade, rollback and reboot recovery:** exercise one product upgrade, an injected activation failure, rollback and reboot with services returning to the correct state.
- **P1.7.2.4c.4 — Uninstall and policy cleanup:** verify removal of Euryphos-owned services, labels, policy and artifacts without removing unrelated administrator resources.

**Expansion to other Red Hat-family distributions**
- **P1.7.2.4d.1 — RHEL 10 clean-install smoke.**
- **P1.7.2.4d.2 — Rocky Linux 9 clean-install smoke.**
- **P1.7.2.4d.3 — Rocky Linux 10 clean-install smoke.**
- **P1.7.2.4d.4 — AlmaLinux 9 clean-install smoke.**
- **P1.7.2.4d.5 — AlmaLinux 10 clean-install smoke.**
- Run the relevant upgrade/recovery/uninstall suite for each OS only after its clean-install smoke passes. Record exact image/minor version, architecture, DNF/RPM/SELinux policy versions and AVC evidence. Passing on one distribution does not certify another.

**External prerequisites:** an approved release tag/version; disposable VM images for the specific OS gate; console/recovery access; test-only credentials and no production data. Host qualification is incomplete until the actual target result is recorded. A missing VM blocks only the affected target gate; safe independent implementation and CI work may continue.

### Cross-distribution acceptance rules

- Use `/etc/os-release`; reject unknown platforms before any package/service/data change.
- Keep APT and DNF dependency installation narrowly scoped. No broad `apt upgrade`, `dnf upgrade`, distro-sync, host reboot or operating-system updater.
- Keep server/SQLite payload behavior and operator approval/recovery contracts shared between distributions.
- Use SHA-256 checksums and signed SLSA provenance for both archive and RPM artifacts. Never weaken provenance verification to accommodate a new format.
- Keep SELinux Enforcing where enabled; apply explicit file labels and a least-privilege policy. Do not generate permissive policy automatically from AVC logs.
- Do not claim RHEL-family production support until clean install, upgrade, rollback, restore, reboot recovery, uninstall and service-confinement qualification pass on actual targets.
## P3 — Modular server deployment and persistent messaging

### P3.1 NATS integration
- Add NATS Server lifecycle/configuration and a Go NATS client integration for the Master.
- **PROPOSED — NOT APPROVED:** Agent persistent outbound NATS/TLS or NATS/WSS with per-device subjects and certificate identities. Do not implement unless the owner explicitly approves the transport, delivery semantics, broker topology and scale target. Direct HTTPS machine API communication is the confirmed direction.
- Keep the database as the durable source of truth for jobs/policies/results. NATS Core is a notification/transport path; reconnect synchronization recovers missed notifications.
- Add reconnect backoff/jitter, keepalive, connection limits, graceful shutdown, authorization and observability.
- Do not create per-device durable JetStream consumers without a demonstrated need.
- Add local NATS for Basic profile and supported remote/clustered NATS for Custom profiles.
- Acceptance: disconnected agents reconnect and recover durable work; broker restart/failover does not lose database-backed jobs or allow cross-device command delivery.

### P3.2 Database abstraction and external backend
- Keep SQLite as the zero-setup all-in-one default.
- Introduce a deliberate dialect-aware data-access/schema layer; the current SQLite-specific schema/query implementation cannot be switched to another driver by changing a DSN.
- SQL Server is the leading external backend candidate. Confirm the supported SQL Server versions, Go driver, licensing/provenance, migration strategy, query semantics, transaction behavior, locking and backup/restore contract before implementation.
- Customer installs, secures, operates and licenses its database engine; Euryphos provides connection/configuration and schema operations only.
- Keep DB endpoint, credentials and TLS trust in protected bootstrap configuration/secret storage.
- Add integration tests against actual supported SQL Server versions and ensure SQLite remains covered.
- Acceptance: the same application workflows pass the backend conformance suite against SQLite and the supported external backend; unsupported engines are rejected before deployment mutation.

### P3.3 Distributed Master and high availability
- Define shared state/session requirements, leader/lease ownership for scheduler and maintenance tasks, distributed locks, idempotency and split-brain prevention.
- Support multiple Master instances only with an external shared database and tested coordination.
- Define NATS cluster membership, routing, client reconnect, load-balancer behavior and failure domains.
- Add deployment health and recovery procedures; distinguish broker availability from Master/database availability.
- Acceptance: documented and tested failure scenarios demonstrate which operations continue, pause or recover; no zero-downtime claim without evidence.

## P4 — Durable data, retention and database operations

### P4.1 Automated database maintenance
- Implement a bounded background scheduler that consumes validated settings from the central configuration service.
- SQLite: PRAGMA optimize, WAL/checkpoint monitoring, quick_check, scheduled integrity_check, foreign-key checks, cleanup batches, and conditional VACUUM/space reclamation.
- Record last-run time, duration, result, rows/pages affected, errors and database size/write-contention metrics.
- Ensure only one maintenance owner executes each task; distributed deployments require lease/lock ownership.
- Acceptance: tasks survive restart, do not block normal fleet work, are auditable and can be disabled/configured safely.

### P4.2 Historical retention and archive/offload
- Implement configurable retention (default 90 days) for historical/event data only.
- Preserve current device identities, current inventory/state, active accounts, groups, policies, open alerts and queued/running/retryable jobs.
- Add optional customer-configured archive/offload jobs with manifest/checksum and post-write verification; never purge archived records before verification.
- Without archive configured, purge expired eligible history in bounded indexed batches.
- Add preview/estimate, audit and recovery handling.
- Acceptance: tests prove a disconnected device and its current state are retained beyond 90 days while eligible historical rows are purged correctly.

### P4.3 Backup and restore
- Implement consistent SQLite backup and verified restore, including WAL handling and configuration/certificate metadata references.
- Define external database backup integration as customer-operated or explicitly supported integration; do not imply Euryphos can safely back up every remote engine generically.
- Provide backup schedule, retention, destination, encryption, status and restore testing in Maintenance.
- Acceptance: documented restore drills recover a known test deployment and validate schema, device identities, admin access, jobs and audit records.

## P5 — Endpoint agent reliability, security and capabilities

### P5.1 Agent identity and secure enrollment
- Separate agent/device trust from internal service trust.
- Implement unique revocable device certificates or an equivalent reviewed identity model, secure enrollment/approval and rotation.
- Support revocation and compromised endpoint containment.
- Acceptance: one endpoint cannot impersonate another; revocation blocks subsequent authenticated communication.

**Delivery slices**
- **P5.1.1 — Agent HTTPS-by-default and no-downgrade: completed in Euryphos-Agent PR #1**, merge commit `9d57a668bead19e21d12d4258489d2140430d1aa`. HTTPS is accepted by default, HTTP requires a locally persisted exception, server URLs are validated before traffic, and redirects are rejected. PR-head runs #46876173692/#46876127709 and post-merge `main` run #46876430949 passed.
- **P5.1.2 — Customer CA trust bundle: completed in Euryphos-Agent PR #2**, merge commit `f2ca1b4305909c38a98584e38a8d5a6f95e3fada`. Optional `server_ca_file` is bounded to 1 MiB; PEM blocks must be CA signing certificates; symlinks, invalid/trailing data, non-CA certs and writable Unix files are rejected. Custom roots are appended to system roots; hostname/chain verification is not bypassed. TLS integration tests include trusted private CA success and wrong-name/wrong-issuer rejection. Post-merge `main` run #46877805329 passed.
- **P5.1.2a — Initial enrollment CA bootstrap: completed in Euryphos-Agent PR #3**, merge commit `68e806165104b099b844cbe93f4087f84772eb7c`. Linux installer `--server-ca-file PATH` and `EURYPHOS_SERVER_CA_FILE` seed the protected config before one-shot enrollment; existing enrolled devices are not silently modified. Latest PR push/PR runs #46878627957 and #46878639629 passed; post-merge `main` run #46878835211 passed.
- **P5.1.3a — Endpoint-generated key and CSR foundation: completed in Agent PR #4**, merge commit `7f9888e962fa2525ef210cf5fb685056e2ec2fbd`. On Linux, generate the P-256 private key locally and CSR with the exact `urn:euryphos:device:<device-id>` SAN; protect the key/CSR in separate owner-only files, validate on startup, and refuse overwrite/partial/mismatched/symlink state. Windows/macOS are intentionally deferred pending native DPAPI/Keychain storage. Push/PR runs #46880842609/#46880847732 and post-merge main #46881117069 passed.
- **P5.1.3b — Authenticated CSR issuance and protected certificate receipt: completed in server PR #46 and Agent PR #5.** Server merge `12c3cbb9920abe5e03c92166652e0c416560c65a`; Agent merge `5f66946de4eedbe9a1ee8bee42a5f8208946795d`. The server accepts a bounded CSR only from the matching approved canonical device authenticated by its existing bearer credential; validates exact CSR identity, issues with the protected online intermediate after validating its current CRL, persists the public chain and metadata, and provides admin status. Exact CSR retries are idempotent; different CSR, revoked or expired certificate requires the separate rotation workflow. Device revocation marks the SQLite certificate record revoked. The Agent submits after an approved heartbeat, verifies the response identity/key/usage/validity and stores the public chain in a protected file. It does not switch API transport to mTLS. Server final push/PR CI #46885323497/#46885337755 passed; Agent push/PR #46884539366/#46884798020 and post-merge #46885041518 passed.
- **P5.1.3c — Dedicated mTLS Agent API listener:** add a separate agent-facing HTTPS listener with its own server certificate and client-auth requirement. Validate client chain, exact `endpoint_device` EKU and URI SAN/device-record binding plus current CRL before authorizing API calls. Do not set client-certificate-required on the browser console listener because ordinary browser users do not possess device certificates. Keep the existing compatibility HTTP listener isolated until migration is complete. Acceptance: no bearer-only, wrong-device, unapproved, expired or revoked certificate can reach device APIs; browser login continues to work independently.
- **P5.1.3d1 — Server-side certificate renewal staging: merged in server PR #50.** A valid mTLS-authenticated approved device can submit a CSR during the 30-day pre-expiry window. The replacement is stored as staged, exact retries are idempotent, competing CSRs are rejected, and the active identity is unchanged. Schema version 16 records staged rotation metadata and an audit event.
- **P5.1.3d1a — Agent-side staged renewal: next.** Generate a second protected P-256 key and CSR without modifying active key material; submit over current mTLS; validate the returned chain against the staged private key; store rotation ID and staged certificate/key securely. Repeated checks must reuse the same CSR and staged record.
- **P5.1.3d2 — Proof-of-possession activation and safe cutover.** Activate only when the new key proves possession. Atomically switch the server's active certificate identity and the Agent's local active files; preserve a recoverable record of the prior identity. Old identity must not be revoked before successful activation.
- **P5.1.3d3 — Revocation, CRL publication and interrupted-rotation recovery.** Publish revocation through the protected PKI workflow, verify the old certificate is rejected, and recover deterministically from interruption without silently replaying a partial rotation.
- **P5.1.4 — Legacy HTTP compatibility containment:** after secure agent and Setup transport migration, make the plaintext compatibility listener loopback-only or explicitly operator-controlled, retaining the verified-SSH Setup tunnel. Do not break current Setup/agent installations without a staged migration and rollback.


### P5.2 Protected local durable state
- Implement bounded encrypted segment files rather than a client-side SQLite database.
- Encrypt offline jobs/results, policy state, boot events and telemetry with authenticated encryption and unique segment keys.
- Wrap segment keys for local recovery and server-side recovery using the distinct telemetry data-encryption certificate.
- Move the pending-job journal from the JSON config into the protected durable store with verified migration.
- Document limits: encryption at rest does not prevent privileged root/Administrator from inspecting a running process or process-accessible keys.
- Acceptance: crash/reboot recovery, corruption handling, key rotation and bounded disk usage are tested on Linux and Windows.

### P5.3 Least privilege and platform services
- Reduce Linux root execution through narrowly scoped helpers/capabilities where possible.
- Implement and qualify Windows native service lifecycle and installer/updater.
- Add Linux installer qualification across target Arch, Debian and Fedora families, including CachyOS, Bazzite, Nobara, Ubuntu and Mint where compatible.
- Plan native macOS launchd client as a later platform phase.
- Sign releases and validate installer/update artifacts.
- Acceptance: supported platform matrix is backed by automated and real-machine installation, upgrade, restart and uninstall tests.

### P5.4 Agent inventory and typed operations
- Expand and normalize inventory coverage while preserving collection-quality states and last-known-good data.
- Implement typed, validated executors for patching, software lifecycle, configuration enforcement, service/process controls and approved system operations.
- Each action requires explicit authorization, bounded output, timeout, cancellation semantics, idempotency classification, audit and post-action verification.
- Never present an action as supported until the corresponding agent executor exists on that platform.
- Acceptance: per-action/platform contract tests plus end-to-end execution and verification evidence.

## P6 — Performance telemetry and fleet experience

### P6.1 Telemetry pipeline
- Add timestamped CPU utilization, memory/swap, load/pressure, disk I/O and network throughput metrics where supported.
- Handle counter deltas, resets, suspend/resume, missing permissions and interface/disk identity changes.
- Batch ingestion separately from heartbeat/inventory; bound payloads and sampling.
- Store time-series data with indexed retention and multi-tier rollups (live/current, second, minute, hour, day, month as justified).
- Preserve count/min/max/avg/first/last/sum where meaningful; do not hide spikes with averages alone.
- Acceptance: sampling overhead, storage growth, ingestion load and data correctness are measured on representative Linux and Windows systems.

### P6.2 Performance and fleet UI
- Add fleet performance overview, device time-series charts, stale/unsupported/error states and bounded filters.
- Complete comprehensive device details and searchable fleet inventory.
- Add policy drift, patch compliance, software deployment status and fleet reporting when underlying data is real.
- Acceptance: all charts and status claims derive from actual timestamped backend data and remain responsive at tested fleet sizes.

## P7 — Job safety, patching and configuration management

### P7.1 Job lifecycle contract
- Complete delivery/claim/lease/acknowledgement/result/verification semantics.
- Define action-specific idempotency and retry classification; never blindly retry uncertain side effects.
- Support cancellation, bounded concurrency, rate limits, maintenance windows, staged rings and approvals.
- Recover safely after server/agent restart, disconnect, late result and ambiguous completion.
- Acceptance: failure-injection tests cover duplicate delivery, stale claim, agent crash, server restart, reconnect and uncertain side effects.

### P7.2 Patch lifecycle
- Discover available updates from native package/update mechanisms.
- Normalize update identity, severity, reboot requirement, supersedence and applicability.
- Support approval, maintenance windows, staged rollout, concurrency caps, pause/stop, verification and rollback where native platform supports it.
- Acceptance: end-to-end Linux and Windows patch workflows with truthful per-device outcomes and recovery evidence.

### P7.3 Software and configuration lifecycle
- Implement software install/update/remove from approved sources and package manifests.
- Implement versioned desired-state policies, assignment, drift detection, remediation and verification.
- Include preflight, package signature validation, source allowlists, rollback limits and audit.
- Acceptance: repeat application is safe/idempotent where possible and reports partial/failed state accurately.

## P8 — Enterprise security and release qualification

- Implement fine-grained RBAC and authorization tests; add MFA and SSO only with a defined identity architecture.
- Review session management, CSRF, API authentication, enrollment, secrets, certificate handling, uploads, privilege boundaries and audit integrity.
- Add dependency and release provenance checks, signed artifacts and supported upgrade paths.
- Conduct threat modeling and independent security review before production claims.
- Load test incrementally (for example 10k, 50k, 100k, then 300k connected agents) and measure memory/client, file descriptors, TLS CPU, throughput, reconnect storms, p95/p99 dispatch latency, database contention and failover.
- Validate backups, restores, certificate rotation, CA loss, broker loss, Master loss, DB loss and disaster recovery.
- Acceptance: documented security, reliability, scale and recovery gates pass on the exact supported release topology.

## Owner decision register — 2026-12-02

The following records separate confirmed direction from current implementation and unresolved choices. This register is authoritative for scope control; detailed flows remain in the handoff and lifecycle documents.

### Confirmed by the project owner

| ID | Status | Direction |
|---|---|---|
| DEC-001 | **OWNER-APPROVED** | The Agent is a headless machine client. It communicates directly with the Euryphos machine API; it does not use a browser, browser UI, browser session, browser cookies, or administrator sign-in flow. Browser features belong to the administrator console only. |
| DEC-002 | **OWNER-APPROVED** | Agent-to-server communication uses HTTPS. This applies to enrollment/bootstrap and normal device API traffic. Plaintext HTTP is not an approved production transport. |
| DEC-003 | **OWNER-APPROVED** | Endpoint leaf certificates use a 365-day default lifetime, and renewal eligibility begins 90 days before expiry by default. Both values must be customer-configurable through server-side settings. A device already inside the configured renewal window should become eligible promptly. |
| DEC-004 | **OWNER-APPROVED** | "Government/defense-contractor-level security" is a high-assurance product objective. It is not a claim that Euryphos currently satisfies a named certification or compliance framework. The precise required baseline remains an owner decision. |
| DEC-052 | **OWNER-APPROVED** | HTTPS is mandatory for every Euryphos application endpoint from first launch. Port 80 and plaintext HTTP listeners/fallbacks are prohibited. Initial Setup uses a customer-provided trusted certificate when available; otherwise Setup generates and installs a self-signed server certificate. Setup must also support routine certificate replacement/updates on each server. Missing or invalid certificate material must block service startup rather than trigger HTTP fallback. |

### Current implementation facts — not approval

- The Agent supports HTTPS by default, but a persisted explicit HTTP test exception still exists.
- **CURRENT IMPLEMENTATION — SECURITY GAP:** the server still has a plaintext compatibility listener and browser HTTPS remains opt-in in the current code. This conflicts with DEC-052 and must be removed/changed before a compliant release.
- Device mTLS support exists in both repositories, but the dedicated server listener is disabled by default and the Agent uses it only when explicitly configured. The current default path still permits bearer-authenticated device requests.
- The current PKI code has a hard-coded 90-day endpoint leaf lifetime; the server renewal-staging endpoint has a hard-coded 30-day eligibility window. These are implementation values, not the approved customer policy in DEC-003.
- NATS broker/Master health-probe foundations exist. Persistent NATS Agent transport is not implemented.

### Proposed, not approved

- Make per-device mTLS mandatory for every normal Agent API request after a narrowly scoped HTTPS enrollment/bootstrap and certificate-issuance phase.
- Remove bearer fallback from normal device operations once mTLS identity is established; define an explicitly controlled, audited recovery/bootstrap process for lost or expired identities.
- Keep endpoint messaging on direct HTTPS API requests unless the owner explicitly approves another transport. NATS/WSS Agent transport must not be treated as selected or required.
- Separate Agent API ingress from the administrator browser listener at the listener/hostname level. The requirement for API-only traffic is approved; whether it requires a separate port, hostname, or certificate role is not yet decided.

### Open owner decisions — block dependent implementation

DEC-052 is not open: HTTPS-only ingress, no TCP 80 listener, Setup-generated self-signed fallback, and routine Setup certificate replacement are owner-approved. The implementation details remain design work; do not weaken the HTTPS-only requirement.

| ID | Decision required | Why it matters | Status |
|---|---|---|---|
| DEC-005 | Is mTLS mandatory for all normal Agent traffic after enrollment, with bearer authentication limited to a tightly scoped bootstrap/recovery path? | Determines authentication, ingress, credential lifecycle, enrollment and recovery. | **OPEN OWNER DECISION** |
| DEC-006 | Should Agent API traffic have its own hostname/listener/certificate, separate from the admin-console HTTPS listener, or may the API share a TLS listener while remaining a separate headless API surface? | Determines ingress topology, TLS identity and firewall configuration. | **OPEN OWNER DECISION** |
| DEC-007 | **SUPERSEDED by DEC-052** | Agent HTTP mode/test exception is not an approved product mode. Agent-to-server traffic must use HTTPS; remove the persisted HTTP exception from production builds and use HTTPS test fixtures. |
| DEC-008 | What formal assurance baseline applies: for example, CMMC 2.0 / NIST SP 800-171, NIST SP 800-53 controls, FIPS 140-3 validated cryptography, a customer-specific overlay, or a hardening target without a certification claim? | Drives crypto modules, evidence, access control, logging, development and release qualification. | **OPEN OWNER DECISION** |
| DEC-009 | What administrator authentication is required at first release: local accounts with MFA, enterprise SSO/SAML/OIDC, smart-card/PIV/CAC integration, or staged support? | Changes the identity provider, session model and operator workflow. | **OPEN OWNER DECISION** |
| DEC-010 | What privilege model should the Agent use for system-wide inventory and administrative actions: one elevated service, least-privilege service plus narrowly scoped privileged helper, or a platform-specific hybrid? | Affects service design, installers, threat surface and supported actions. | **OPEN OWNER DECISION** |
| DEC-011 | Should certificate renewal staging/activation be automatic under server policy, or should an administrator approve each device rotation (or only exceptions)? | The current server stages automatically when eligible, while parts of the roadmap describe operator approval. | **OPEN OWNER DECISION** |
| DEC-012 | Is NATS intended only for optional server-internal messaging/health checks, or should it remain at all? Agent transport over NATS is not approved. | Determines whether to continue investing in the broker or keep the product's Agent channel as direct HTTPS. | **OPEN OWNER DECISION** |
| DEC-013 | What customer control is required for inventory/telemetry retention, audit retention, data deletion/export and backup cadence? | Determines database growth, legal hold, reporting and restore behavior. | **OPEN OWNER DECISION** |
| DEC-014 | What initial fleet size and availability target must be supported (single-host SQLite with tested limits, or a defined HA/remote-database requirement)? | SQLite remains the approved current database direction; scale/HA constraints must be measured before promising capacity. | **OPEN OWNER DECISION** |



### Additional major decisions requiring owner review

The entries below are **OPEN OWNER DECISION** unless explicitly labelled otherwise. The "current" column describes implementation or documentation only; it is not approval.

| ID | Area | Current implementation / prior assistant proposal | Owner decision required |
|---|---|---|---|
| DEC-015 | Enrollment bootstrap | One-shot Agent enrollment sends an active server account's username/password to `POST /api/v1/enrollment` over the configured origin. The server creates a pending device and returns a unique device UUID plus bearer credential. After administrator approval, the Agent submits its Linux CSR using that bearer credential. | Should bootstrap use an admin/enroller account, a short-lived one-time enrollment token/code, pre-provisioned device identity, administrator-issued invitation, or a combination? What is the credential lifetime and who may issue/revoke it? |
| DEC-016 | Device approval | New enrollments become pending and require an administrator to approve before normal device operations. | Should every device require manual approval, or can selected enrollment sources/groups auto-approve? What checks should be mandatory before approval (serial, TPM, AD domain, certificate, ownership)? |
| DEC-017 | Device identity and duplicate handling | Server issues its own device UUID. Duplicate candidates are based on normalized SMBIOS UUID, with serial + manufacturer + model fallback. Admin chooses canonical record; merges/aliases preserve continuity. | Are these identity signals sufficient? Should TPM identity, motherboard replacement, VM cloning, reimaging, domain identity, or administrator-assigned identity participate? What should happen when signals conflict? |
| DEC-018 | API ingress and TLS topology | Current server has an opt-in browser HTTPS listener that also serves same-origin `/api/` routes, a separate plaintext compatibility API listener (documented default TCP 80), and an opt-in dedicated Agent mTLS listener (documented default TCP 8443). | Should the Agent API use the same HTTPS listener as the admin console but remain a separate API surface, or have its own hostname/listener/certificate? Is TLS terminated directly by Euryphos or by a customer reverse proxy/load balancer? Define trusted proxy behavior and required ports. |
| DEC-019 | Device authentication after bootstrap | Bearer-authenticated device API remains the default when `agent_api_url` is not configured. When configured, the dedicated mTLS listener requires the client certificate and does not fall back to bearer. | Resolve DEC-005: mandatory per-device mTLS for all normal traffic, bearer-only device auth, or a hybrid? Define exact bootstrap and lost/expired-credential recovery boundaries. |
| DEC-020 | HTTPS-only enforcement | **SUPERSEDED by owner-approved DEC-052.** Current Agent/server code still contains plaintext paths. | Remove the Agent HTTP exception and server TCP 80 listener; use HTTPS for all application and loopback endpoints. | **RESOLVED — IMPLEMENTATION REQUIRED** |
| DEC-021 | Agent dispatch transport | Current Agent polls the HTTPS/HTTP JSON API roughly every 30 seconds for one job at a time, then posts progress/results. No Agent push channel exists. | Is periodic HTTPS polling acceptable, or is lower-latency long-polling, Server-Sent Events, WebSocket, or another HTTPS-based mechanism required? Define expected dispatch latency and behavior behind proxies/firewalls. |
| DEC-022 | NATS role | Current NATS package is pinned to v2.15.3 and configured as a loopback-only broker with mTLS/ACL protections. The optional Master client performs an authorized health probe; business subjects and Agent subscriptions are not enabled. | Should NATS remain for internal Master/service messaging, be removed, or be used for Agent commands? Agent NATS/WSS transport is **PROPOSED — NOT APPROVED** and is not implemented. |
| DEC-023 | NATS endpoint architecture (proposal only) | Prior assistant documentation proposed one unique revocable identity per Agent, per-device NATS subjects/ACLs, a persistent outbound TLS or WSS connection, server-side durable job truth in SQLite, and reconnect synchronization. A 300,000-endpoint load-test example also appeared in the proposal. | Do not implement this proposal unless approved. If considered, decide whether Agent traffic is direct HTTPS or NATS-over-TLS/WSS, Core NATS vs JetStream, subject naming/permissions, durable delivery/replay, broker placement/cluster/failover, proxy support, and an actual capacity target. The 300,000 number is not an approved or tested capacity claim. |
| DEC-024 | Policy delivery | No general desired-state policy download/apply loop is currently implemented. The Agent currently downloads job/action payloads through the job-claim route. | What policy types should exist (software, patching, configuration, security baseline, schedules, inventory, maintenance windows)? Are policies pulled by polling, pushed over a live channel, or both? Define policy assignment, versioning, signatures, precedence, expiry and conflict resolution. |
| DEC-025 | Offline policy and command behavior | A proposal in the Agent handoff describes versioned, signed policies, encrypted local storage, and only explicitly designated offline-safe actions. This is not implemented. | Which actions may run offline? Which require fresh server authorization? How long may cached policies remain valid? What happens on revocation, clock drift, or policy conflict? |
| DEC-026 | Agent timing defaults | Current documented defaults are approximately 30 seconds for heartbeat/job polling and 15 minutes for full inventory. These were implementation defaults, not recorded owner-approved product settings. | Confirm desired defaults and allowed ranges for heartbeat, job check-in/dispatch, inventory refresh, metrics sampling, retry/backoff and maintenance windows. |
| DEC-027 | Job timeouts and recovery | Current Agent job deadline defaults to four hours (configurable 60 seconds–24 hours in the handoff); a server receive lease is ten minutes. Agent journals in-flight jobs and does not blindly replay uncertain work. | Are these values acceptable? Define per-action timeout policy, job expiry, cancellation, retry limits, pause/resume, offline duration, and how an operator resolves an indeterminate outcome. |
| DEC-028 | Agent configuration authority | Current Agent config is a local JSON file with server URL, device identity/credential, intervals, job timeout, CA trust file, optional mTLS API URL, HTTP test exception, GPS privacy setting and pending-job state. There is no general remote configuration-policy engine. | Which settings must be local-only, server-managed, or locally overridable? Define precedence, audit, config versioning, secret rotation and behavior if the server sends a value that conflicts with local security/privacy restrictions. |
| DEC-029 | Local configuration storage | Linux config is documented at `/etc/euryphos/agent.json`; Windows uses ProgramData. Linux credentials/key files use restrictive permissions. Windows DPAPI/ACL-protected key storage and macOS Keychain are incomplete. | Confirm config paths, encryption-at-rest requirements, key protection per OS, tamper detection, backup/restore and whether local administrators can inspect or change configuration. |
| DEC-030 | Agent privilege model | The Linux Agent service currently runs as root. The Agent handoff recommends a least-privilege service plus narrowly scoped privileged helper, but that design is not approved or implemented. Windows service identity/lifecycle is also incomplete. | Choose root/LocalSystem service, least-privilege service plus helper, or a platform-specific hybrid. Define exact privileged operations, service account rights, filesystem/network restrictions and whether a helper is acceptable. |
| DEC-031 | Job execution surface | Current real executors are `inventory.refresh` and constrained `service.control` (start/stop/restart/enable/disable). The design documents prohibit unrestricted arbitrary shell by default. | Should Euryphos support signed scripts or only typed actions? Define who authors/signs actions, code approval, arguments, sandboxing, output collection, timeout, audit, and whether remote shell is permanently excluded. |
| DEC-032 | Patch lifecycle | Patch scan/install is not implemented. Roadmap text proposes OS/package-manager-aware discovery, approval, staged deployment, verification and rollback. | Define patch sources and behavior for Windows Update, apt, dnf, pacman and atomic systems; patch rings, approval levels, deadlines, reboot rules, maintenance windows, rollback and emergency security updates. |
| DEC-033 | Software deployment | Install/uninstall executors and software catalog are not implemented. Prior design text proposes signed artifacts and hash/provenance validation. | Define catalog ownership, supported package types, approved repositories, internal artifact hosting, signature/hash requirements, install context, uninstall rules, detection and rollback. |
| DEC-034 | Configuration management | Desired-state configuration, drift detection and remediation are not implemented. Prior proposal describes versioned signed policies and conflict/precedence handling. | Define what configuration domains are controlled, how profiles/policies are assigned, precedence, exceptions, compliance reporting, remediation cadence and whether users can override settings locally. |
| DEC-035 | Inventory scope | Current Agent uploads five categories: system, network, storage, services and installed software. The owner requested broad endpoint visibility and a comprehensive device detail view. | Review the exact required fields, collection sources, freshness, unsupported-state reporting, sensitive-data exclusions, and whether inventory is full, incremental or both. |
| DEC-036 | Performance telemetry | High-frequency CPU, memory, disk I/O and network time-series sampling/graphs are not implemented. The Agent handoff contains a proposal for multiple rollup tiers (seconds/minutes/hours/days/months). | Is continuous performance telemetry required? Define counters, sampling intervals, retention/rollups, overhead budget, graphs/alerts and whether process/user activity is collected. |
| DEC-037 | GPS and privacy boundaries | GPS is not currently collected. Agent configuration defaults it off and the docs say a remote policy cannot override local disablement. Your requirement confirms a client-level ability to disable GPS; the default and remote-override rule were assistant-selected. | Confirm default state, whether the local Agent setting is an absolute opt-out, whether an administrator can request/enable collection, accuracy limits, retention, audit, and which platforms can provide coordinates. |
| DEC-038 | Data retention and deletion | SQLite stores current inventory, historical changes, jobs and audit records. A complete customer-configurable retention/deletion/export policy is not established. | Define retention separately for inventory history, telemetry, jobs/results, audit, enrollment events and backups; legal hold, export, deletion, archive/offload and per-customer limits. |
| DEC-039 | Audit assurance | Audit entries exist for user, job and Setup/PKI operations. A tamper-evident/immutable audit architecture, external SIEM export and retention/alerting requirements are not fully defined. | Define mandatory event fields, actor/target/authorization/target snapshot/correlation IDs, tamper evidence, write access, retention, export/SIEM, alerting and audit access controls. |
| DEC-040 | Administrator authentication | Current console uses local accounts with `admin` and `enroller` roles. The handoff records Argon2id password verifiers and a 15-character minimum. MFA, SSO/OIDC/SAML, LDAP/AD and PIV/CAC integration are not implemented. | Choose the first-release authentication methods, MFA requirement, AD/LDAP/Entra integration, smart-card/PIV/CAC requirements, session timeout and recovery/break-glass behavior. The current roles/password parameters are implementation choices, not confirmed final policy. |
| DEC-041 | Authorization / RBAC | Current roles are coarse (`admin` and `enroller`). Fine-grained roles, delegated administration, approval separation and tenant boundaries are incomplete. | Define roles/permissions, device/group scope, least privilege, separation of duties, high-impact approvals, two-person control and whether multiple organizations/tenants share a server. |
| DEC-042 | PKI hierarchy and crypto profile | Current implementation includes an Euryphos two-tier CA (offline root/online issuing intermediate), role-specific certificates, P-256 Agent keys/CSRs, certificate-purpose/EKU/SAN checks, CRL validation and protected key slots. Some details were selected during implementation. | Approve or replace the CA model, algorithms/key sizes, certificate profiles, key custody/HSM expectations, CA lifetime/rotation, customer-CA integration, CRL/OCSP strategy, backup/recovery and FIPS requirements. |
| DEC-043 | Certificate renewal workflow | Server renewal staging currently accepts an eligible request using the current mTLS identity; it stages a replacement and leaves the active certificate unchanged. Agent-side staging is in open PR #11 and is not merged. Activation, overlap, proof-of-possession, old-certificate revocation, fleet visibility and lost/expired-device recovery are incomplete. | In addition to approved DEC-003 timing, decide automatic renewal vs per-device/exception approval, renewal checks/retry cadence, staged certificate lifetime, overlap period, activation ordering, recovery process and audit/alerting. |
| DEC-044 | Certificate recovery and revocation | Current device revocation blocks identity through server-side device/certificate state; endpoint rotation does not yet publish a complete new device CRL lifecycle. Expired/lost Agent identity recovery is not complete. | Define lost key, expired cert, cloned device, compromised endpoint and CA compromise procedures; who may re-enroll, whether a one-time recovery credential exists, required approval, CRL publication and recovery audit. |
| DEC-045 | Server and database topology | Current supported deployment is single-node Debian 13 + local SQLite. Setup has a multi-node readiness foundation, not a working distributed deployment. Remote SQL Server is only a future candidate in documentation. | Confirm whether the product remains single-node SQLite for initial release, or needs separated Master/database/broker roles, remote DB, multiple Masters, clustering or HA. No remote database/HA work is approved by implication. |
| DEC-046 | Scale and availability targets | No measured production capacity or HA/failover qualification exists. A 300,000 endpoint example appeared only in the unapproved NATS proposal. | State expected endpoint counts per server, job throughput, dispatch latency, inventory volume, uptime/RTO/RPO and growth assumptions. Benchmark before publishing capacity. |
| DEC-047 | Deployment and network boundaries | Server reference target is Debian 13 in a Proxmox CT, with systemd and SQLite. Agent makes outbound connections. Current docs contain several ports/listeners and future proxy/cluster candidates. | Confirm required ports, bind addresses, DNS names, reverse proxy/load balancer support, outbound-only rule, proxy authentication, certificate termination and whether any inbound Agent connection is prohibited. |
| DEC-048 | Server/Agent update model | Server has tagged-release/provenance verification foundations; Agent has no complete signed self-update/rollback lifecycle. The Agent Linux bootstrap currently downloads source from GitHub and builds locally. | Decide release cadence, update rings, automatic vs operator-approved upgrades, signed artifacts/provenance, offline repos, rollback, compatibility matrix, pinning and emergency patch process. |
| DEC-049 | Setup, Maintenance and Console boundaries | Current architecture separates workstation-run Setup (verified SSH lifecycle operations), persistent server Maintenance (accounts/DB/PKI), and Main Console (fleet management). | Confirm these are the intended permanent operator experiences, who may use Setup/Maintenance, whether Setup must remain a separate local app, and which operations require explicit typed approval or two-person approval. |
| DEC-050 | Server-side configuration defaults | Defaults for online/offline grace, stale-job alerts, certificate expiry bands, Setup handoff and other time windows exist in implementation. They are not all recorded as owner-approved product defaults. | Review each customer-visible timeout/threshold and decide defaults, allowed ranges, configurability, per-customer overrides and audit behavior. |
| DEC-051 | Product assurance and compliance claims | "Government/defense-contractor-level" is a target objective, not achieved certification. The implementation is not currently FIPS-validated or formally certified. | Specify applicable contract/customer baseline (for example, CMMC/NIST controls or customer-specific requirements), assessment level, evidence, independent testing and what Euryphos may claim in product documentation. |

Decision order: DEC-005 through DEC-008 first, then administrator identity and Agent privilege, followed by renewal approval, NATS, data governance and scale. Ask and record answers one at a time; do not bundle unanswered choices into an implementation assumption.

## Suggested implementation sequencing

This is a dependency-oriented order, not a final sprint plan:

1. **Contracts first:** deployment manifest, lifecycle journal, role/privilege boundaries, security threat model and explicit supported topology matrix.
2. **Safe setup foundation:** temporary Setup invocation, host helper, Basic profile using only currently supported components, initial admin bootstrap and lifecycle preview.
3. **Persistent Maintenance foundation:** distinct navigation/API authorization, account lifecycle/recovery and operational audit.
4. **PKI foundation:** local key/CSR generation, CA import/generation, certificate validation and atomic activation; then runtime TLS enforcement and renewal.
5. **Reliability foundations:** job safety, agent durable state and real end-to-end Linux/Windows qualification.
6. **Messaging and database scale:** NATS integration and external database adapter, each with conformance/failure tests.
7. **Lifecycle automation:** supported reinstall/repair, expansion, topology changes and component upgrades after each managed component has a reliable installer/health contract.
8. **Operations and product depth:** database maintenance/retention/archive, telemetry, patching, software/configuration management and richer fleet UX.
9. **Enterprise release gates:** RBAC/MFA/SSO, security review, scale, HA and disaster recovery.

The exact order may change when implementation exposes dependencies. A feature must not be exposed as selectable in Setup until the underlying component, installer, health checks, upgrade/rollback path and tests exist.

## Cross-cutting acceptance rules

Every implementation phase must include:

- Scope limited to a coherent, testable set of changes.
- Source changes in the correct repository (server vs agent).
- Unit and integration tests for success, invalid input, permission failure and interrupted operation.
- Installer/configuration validation where affected (`bash -n`, platform checks, service lifecycle).
- CI results from the changed commit; do not cite stale CI as validation.
- Upgrade compatibility and preservation tests for existing data/configuration.
- Security review of new trust boundaries, secrets and privileged operations.
- Documentation updates to README, Project Handoff and this backlog only where needed.
- Explicit list of what remains unimplemented and any operational limitations.
- No claims of production readiness, capacity, zero downtime or full platform support without measured evidence.

## Not in scope unless explicitly approved

- Python or Rust runtime/dependencies.
- Docker Compose as a required deployment method.
- PostgreSQL or MariaDB as a database direction.
- SQLite on NFS/shared network storage.
- Agent-side SQLite.
- A permanent separate Setup daemon.
- Arbitrary remote shell execution through either UI.
- Unattended remote access that bypasses operator-configured identities and host-key verification, or copying private keys between nodes/workstations.
- Automatically upgrading customer-managed database engines.
- Treating a 300,000-agent target as achieved capacity before testing.



## Owner-approved scalability objective — no fixed endpoint ceiling

**OWNER-APPROVED OBJECTIVE:** Design Euryphos for effectively unbounded horizontal growth; the eventual deployment may exceed one million managed endpoints. The previously mentioned 300,000 figure was an arbitrary example, not a ceiling, target or capacity claim.

Literal infinite capacity cannot be guaranteed. The architecture must avoid arbitrary fixed ceilings and provide a credible path to horizontal partitioning, service scaling and capacity expansion. Actual capacity must be established by load tests and operational qualification at progressively larger scales.

**Current state:** single-node Debian 13 + local SQLite reference deployment; not qualified for million-device or horizontally scaled production operation.

**Not approved:** replacing SQLite, introducing a distributed database, NATS Agent transport, a particular sharding/partitioning scheme, multi-region deployment, clustering, or a fixed endpoint capacity. Present these as options with trade-offs and obtain owner approval before implementation.

Required future design/validation:
- Define endpoint-count and growth scenarios, including >1 million.
- Model per-device state, inventory volume, telemetry, jobs, audit and certificate lifecycle at scale.
- Identify partition keys and cross-partition operations without committing to a design prematurely.
- Define service boundaries, statelessness, queueing/backpressure and failure isolation.
- Benchmark enrollment, heartbeat, inventory ingestion, job dispatch/results, certificate renewal and audit throughput.
- Test noisy-neighbor isolation, reconnect storms, server/broker/database failures, rolling upgrades and recovery.
- Publish measured limits and tested topology; never describe a target as achieved capacity without evidence.



## Standing owner working instructions

Follow [OWNER_WORKING_AGREEMENT.md](OWNER_WORKING_AGREEMENT.md) in the server repository. Owner approval labels are mandatory. Do not treat existing code or assistant proposals as approval. Keep routine progress reports concise and include completed, not completed, approval needed, validation and exact documentation links.
