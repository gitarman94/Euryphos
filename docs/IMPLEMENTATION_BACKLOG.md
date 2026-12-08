# Euryphos — Implementation Backlog

**Purpose:** Consolidated inventory of work required to deliver Euryphos. This backlog is both the long-range work inventory and the source of truth for selecting the next dependency-ready milestone. Execution follows the milestone operating model below.

**Status date:** 2026-12-08
**Server repository:** `gitarman94/Euryphos`
**Agent repository:** `gitarman94/Euryphos-Agent`

## Quick read

| Area | Current status |
|---|---|
| **Product** | Early development; not production-ready |
| **Core foundations** | Fleet inventory, groups, typed jobs, audit, local SQLite and PKI foundations |
| **HTTPS** | Mandatory HTTPS-only ingress and first-run TLS are committed to `main`; all Server CI checks passed in run [47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868). Debian 13 clean-install/upgrade and recovery qualification remain |
| **Agent messaging** | NATS bootstrap/identity, per-device WSS ACLs, durable notifications/results/progress, acceptance, signed expiry and Force Cancel are implemented. Agent commit [dc1ae10](https://github.com/gitarman94/Euryphos-Agent/commit/dc1ae10db6fae00c6b2b35b82b1d82b30988ec9b) switches the Linux installer to NATS-only enrollment and provisions root-only broker settings. Installer/package and Debian 13 qualification remain open [#22/#53]; ordinary presence, inventory, claim and start remain HTTPS; check-in/policy sync, XML config, public WSS and remaining Force Cancel host qualification are open |
| **Device identity** | Reusable shared package bootstrap is owner-approved for enrollment; Server-issued per-device certificates and configurable automatic renewal are required. Credential scope, rotation and abuse controls remain open |
| **Agent synchronization** | XML-configured logical check-in reconciles requests, policy revisions, certificate status, device facts and queued results. New policies, information requests and urgent commands are pushed immediately; staggering and rollout pacing are part of the design |
| **Policy engine** | Owner-approved requirement: server-authored code policies can target individual devices or optional groups and enforce desired state through periodic/event-triggered evaluation; runtime and signing are open |
| **Administrator access** | Fine-grained per-capability RBAC for individuals and groups is required; Active Directory compatibility is required; exact integration is open |
| **Setup** | Must manage certificates, services, settings, upgrades and reboots across the Server stack; first-run completion requires verified NATS mTLS activation before primary-admin creation; Debian 13 host qualification remains open |
| **Agent privilege and data** | Linux root / Windows SYSTEM service without user prompts; collected/exchanged Agent data stored in encrypted local database file(s) |
| **Endpoint platforms** | Windows 10+, Windows Server 2016+, Debian/Arch/Fedora families and derivatives; macOS deferred |
| **Scale** | Small co-located deployments through more than one million endpoints; measurable capacity and latency targets still require testing |
| **Deployment topology** | Master, SQL and NATS are independent components and may be co-located or separated in any supported combination; optional external SNI-aware L4 load balancing uses NATS TLS passthrough. Current Setup still supports Master + local SQLite + optional local NATS only |
| **Next major engineering outcome** | Complete P0.3 Debian 13 Setup qualification and offline-trust-age owner decision (#96), plus NATS-only Linux installer/package and Setup broker qualification (#22/#53). Server #106 policy, Agent #47 staged renewal and Agent #48 indeterminate outcomes are implemented and CI-verified. Next: staged identity proof-of-possession/cutover/rollback/revocation, P3.1.1e check-in/policy sync and P3.1.1f scale/failure qualification. Shared group-target resolution (#54) is in progress: the generic job path now uses the common selector; first-class operation integration remains. CRL runtime code (#107) is implemented across Server and Agent; freshness/session policy and Debian 13 qualification remain. Continue regression inventory/readiness under [P9.0 / issue #108](https://github.com/gitarman94/Euryphos/issues/108). Product tuning follows repeatable regression baselines and platform qualification. |

**How to use this backlog:** the checkpoint and P-sections define status, scope, dependencies and acceptance. GitHub PRs/commits hold implementation history; the [Project Handoff](PROJECT_HANDOFF.md) holds only current source-level boundaries and continuation notes.

**Backlog authority:** the quick read, P-sections and Current Work Queue define active work. Completed implementation detail belongs in GitHub history, not this file. Never treat a historical status snapshot as a current task.

## Current execution checkpoint — 2026-12-08

- **P0.3.1 / #95 complete:** Server/Agent signed expiry, claim-bound durable acceptance, deterministic before/at/after boundary tests and paired pinned-NATS lost-receipt/restart/replay qualification are merged and CI-green. Server #95 is closed.
- **P0.3.2 / #96:** implementation and live Agent revocation tests are complete; Debian 13 Setup qualification and the owner decision on maximum offline trust age remain.
- **P1.6.4.6 / #107:** Server protected CRL storage, Setup audit/refresh, HTTPS/NATS mTLS enforcement and device-mTLS distribution are implemented. Agent verifies and persists signed Server CRLs, enforces Server and broker TLS revocation, and reconnects NATS after a newer CRL is stored. Latest Server Go run [#4661](https://github.com/gitarman94/Euryphos/actions/runs/48151700336) and Agent Go run [#1301](https://github.com/gitarman94/Euryphos-Agent/actions/runs/48153946912) passed. Remaining: owner-approved CRL freshness/established-session propagation policy and Debian 13 qualification; keep #107 open.
- **P7.4 / #54 targeting foundation merged:** shared `resolveDeviceTargets` powers generic job creation. It resolves direct IDs and static/dynamic groups to distinct approved, non-merged devices; persists immutable per-device job targets and group-name snapshots; and records every inclusion source (direct device or group ID/name). Job detail API and UI expose the `Selected by` provenance. Device merges move source history to the canonical execution target without losing the original selection source. Tests cover overlaps, empty groups, ungrouped direct targets, pending/merged filtering, membership mutation, detail responses and merge preservation. Full Server Go validation, vet, packaging/build and supply-chain run [#4674](https://github.com/gitarman94/Euryphos/actions/runs/48172491110) and live Agent–Server NATS integration [#185](https://github.com/gitarman94/Euryphos/actions/runs/48172491374) passed. First-class Questions/Policy integration and per-operation history semantics remain.
- **Transport boundary:** NATS WSS/device identity, outbox/inbox, results/progress/leases, Force Cancel and bootstrap CLI are implemented. Agent commits [dc1ae10](https://github.com/gitarman94/Euryphos-Agent/commit/dc1ae10db6fae00c6b2b35b82b1d82b30988ec9b) and [da9480](https://github.com/gitarman94/Euryphos-Agent/commit/da948020d831bab2690c2027febdaa6a6067b0b9) switch Linux install to NATS-only enrollment and reload broker settings on repair. Server Setup exposes required NATS activation after clean install and gates first-admin creation on live Master mTLS readiness. /api/health is a liveness probe and reports ready=false while NATS is disabled; /api/ready returns HTTP 503 until SQLite and the NATS mTLS connection are healthy. Debian 13 host qualification remains open under #22/#53. Claim/start, presence and inventory remain transitional HTTPS. Public WSS, final XML config and logical check-in/policy sync remain open.
- **Current constraints:** the supported deployment remains Master + local SQLite + optional local NATS. Generic `jobs/job_targets` is transitional; first-class Instructions, Questions, Actions, Tasks, Policies, Deployments and Results remain P0.4.
- **Next order:** #96 residual P0.3 host/policy acceptance; then #22/#53 Debian 13 Setup and broker-installer qualification, staged identity proof-of-possession/cutover/rollback/revocation, and #107 CRL freshness/session policy plus Debian 13 qualification. P7.4's shared job-targeting foundation is implemented; first-class Questions/Policy use depends on P0.4 object APIs. Server #106 policy, Agent #47 staged renewal and Agent #48 interrupted-job outcomes are complete and CI-verified. P3.1.1e and P9.0/#108 proceed in parallel.
- **Status:** early development, not production-ready. Use the Current Work Queue and open GitHub issues as the active task list; merged PRs are implementation history, not outstanding work.

## P0 — Continuous source/spec audit and safe corrections (parallel workstream)

**Purpose:** Reconcile the Server and Agent repositories with current owner-approved requirements one subsystem at a time. Preserve sound tested foundations and correct specific mismatches with focused regression tests.

This is not a full-rewrite authorization and is no longer a hard gate in front of dependency-ready feature work. Keep the audit moving in small slices (one subsystem or boundary per change); do not block the NATS enrollment dependency chain on an exhaustive inventory of unrelated UI, installer or worker code.

### P0.1 — Full source and specification audit
**Status: IN PROGRESS.** Initial repository/source map and major requirement mismatches are identified; the file-level audit and dependency/test matrix are not yet complete.
- Inventory every source package, executable, API route, database table/index, background worker, NATS integration, UI view, installer, test, build workflow and documentation file in both repositories.
- Cross-check each against the Owner Decision Register, Owner Working Agreement, Product Manual, this backlog and the latest owner discussions.
- Produce a file-level matrix: aligned/preserve, modify, replace, remove, missing, security concern, test gap, documentation mismatch.
- Record dependencies and migration/compatibility risks before changing persistent data or public contracts.

### P0.2 — Correct existing architecture and boundaries

**Implemented:** HTTPS-only Server ingress; protected Master/NATS service identity and activation/recovery; restricted NATS enrollment; UUID-bound device certificates; outbound device-mTLS WSS with strict PKIX/DNS + SPIFFE verification and per-device ACLs; SQL outbox, encrypted Agent inbox, durable results/progress/leases/acceptance, signed expiry and Force Cancel.

**Remaining**
1. **Agent installer implementation merged to Agent main (dc1ae10/da9480):** NATS WSS URL, dedicated CA, deployment identity and broker SPIFFE allowlist are required; a root-only systemd environment file supplies runtime settings; one-shot enrollment selects NATS and does not fall back to HTTPS; repair reloads the environment. Server Setup now shows the NATS activation panel after fresh install and rejects first-admin creation unless the broker and Master mTLS are enabled, active and healthy with no pending journal. Remaining: Debian 13 Setup/install qualification and failure/recovery evidence [#22/#53].
2. Migrate claim acquisition, start acknowledgement, ordinary presence and inventory from HTTPS to versioned NATS flows with durable, idempotent retry/recovery [P3.1.1e].
3. Keep WSS loopback-only until Setup provisions public DNS/SAN, trust, listener exposure and external routing.
4. Qualify service ownership, activation/recovery, WSS/mTLS, auth-callout and ACLs on disposable Debian 13/systemd [#22].
5. Keep supported topology at Master + local SQLite + optional local NATS. Remote SQL/broker, HA and cluster choices stay disabled until their install, trust, health, upgrade, rollback and recovery lifecycle is complete.
6. Preserve outbound-only Agent access, per-device identity/subjects, strict certificate verification and no Agent-to-Agent, inbound listener or relay/proxy behavior.

Transport or privilege changes require negative-path and restart/replay regression coverage; use live pinned-NATS and disposable-host evidence where appropriate.

### P0.3 — Correct instruction lifecycle before expanding execution

**Implemented:** durable claim acceptance; protected ML-DSA-87 signer custody and audited trust registry; canonical signed expiry; Agent mTLS trust sync, encrypted persistence and claim verification; Server acceptance enforcement; and Setup-controlled registration, activation, rotation and revocation. Signer private seeds remain in protected Server storage. Delivery TTL remains opt-in.

**P0.3.1 / #95 — COMPLETE:** deterministic expiry-boundary tests and paired pinned-NATS lost-acknowledgement, restart and replay qualification passed; #95 is closed.

**P0.3.2 / #96 — OPEN only for:**
- **Completed in Server #118:** live Agent-process Setup registration/activation/rotation/revocation, device-mTLS trust refresh and stale revoked-signer claim rejection before acceptance; Setup revocation audit verified.
- **Completed in Server #120:** the actual Agent process restarts after Setup revocation, refreshes trust over device mTLS and rejects the stale claim before acceptance. Server #95 covers paired expiry/lost-ack/restart/replay.
- Debian 13 Setup qualification for signer lifecycle retries and interrupted/restart recovery.
- Owner decision on maximum offline trust age and fail-closed behavior. No default is assumed; offline Agents retain their last authenticated trust snapshot until reconnect.
- Preserve key isolation and actor audit attribution. Never distribute or back up private signer seeds.

P0.3 closes after Debian 13 Setup qualification and the offline-trust policy decision pass. Force Cancel host/race qualification is tracked separately.

### P0.4 — Rework existing data model and operator interface
- `jobs/job_targets/job_alerts` remain the transitional execution substrate. Signed delivery expiry, durable acceptance, results/progress and Force Cancel still live there; first-class objects must link to this path until a tested migration replaces it, not fork or weaken it.
- Preserve device inventory, group membership, authentication, audit, PKI and job-claim foundations where they satisfy requirements; identify gaps and conflicting legacy semantics.
- **Implemented slice — Instructions:** schema v23 adds logical Instructions, numbered revisions and dispatch records linked to the exact revision and execution Job. Admin APIs create drafts, append revisions, list/detail history and dispatch an explicit revision. Dispatch resolves direct/group targets through the shared selector and atomically records target provenance, group snapshots, the Job, NATS outbox and audit event. Job detail links back to its Instruction/revision. The console has an Instructions workspace for draft creation, revisioning and dispatch history. Go validation/build/package/supply-chain run [#4682](https://github.com/gitarman94/Euryphos/actions/runs/48176392925) and live Agent–Server NATS integration [#193](https://github.com/gitarman94/Euryphos/actions/runs/48176393043) passed.
- **Remaining P0.4:** first-class Actions catalog, Tasks, Policies, Deployments and Results; durable policy/result lifecycle; shared revisions and device-level history across those objects; broader console restructuring. Policies' language/runtime remains owner-deferred—do not select or implement one yet. Generic Jobs remain available as the execution/history substrate during this transition.
- Agent PendingJob execution state has been moved from JSON configuration into an AES-256-GCM encrypted local SQLite journal with crash-safe migration/recovery. Separate claim-retirement tombstones are persisted and reconciled before ordinary work; these are not Force-cancel tombstones. Force Cancel controls, encrypted tombstones, reconciliation and cancellation behavior are merged on both repositories; cancellation-before-claim and Linux active-process-tree end-to-end coverage have passed, native Windows Agent process-tree CI has passed, and local Linux/Windows natural-exit race tests are merged. Full Server–Agent natural-completion races, offline/reconnect, Agent-restart and full Windows cross-repository qualification remain open. P0.4 still requires first-class Instructions/Tasks/Actions/Policies, revisioning, durable policy/result data and operator workflows.
- Server schema initialization is in code (schema version 23). Continue the additive in-code upgrade path; do not add a separate migration SQL file or remove compatibility checks without a data-preservation review.

### P0.5 — Correct PKI and certificate lifecycle defaults

**Completed:** endpoint certificate defaults were separated from internal-service certificates. Device leaf lifetime defaults to 365 days and the renewal eligibility window defaults to 90 days; both are customer-configurable through `pki.endpoint_certificate_lifetime_days` and `pki.endpoint_certificate_renewal_window_days`. The generic internal-service leaf default remains 90 days. The base defaults and configuration are implemented and CI-tested.

**Remaining work**
- **Server staged-renewal policy alignment (#106):** complete. The handler reads `pki.endpoint_certificate_renewal_window_days` at runtime (90-day default), the leaf lifetime setting defaults to 365 days, and both values are customer-editable runtime-bound settings. Tests cover the default 90-day boundary, 30/90-day customer overrides, expired active identity and idempotent staging.
- **Agent staged renewal (#47):** implemented on Agent main at [8e55843](https://github.com/gitarman94/Euryphos-Agent/commit/8e558436749f18905308789f4c3fbd173b4b0aa9), corrected at [f66fad5](https://github.com/gitarman94/Euryphos-Agent/commit/f66fad5f78801eab982b3507a93b5e9f43de047b), CI green [48144374246](https://github.com/gitarman94/Euryphos-Agent/actions/runs/48144374246). The client stages a separate protected key/CSR/chain/metadata through device mTLS, follows Server-controlled eligibility and preserves the active identity. PoP cutover/rollback/revocation is separate future work.
- **Activation is separate:** proof-of-possession, overlap, atomic cutover, rollback and only-then old identity revocation remain a later milestone. Staging must never silently replace or revoke the active identity.
- **Revocation lifecycle:** the CRL generation/validation primitive is complete (Server #26 closed), but protected CRL storage/distribution, runtime enforcement, freshness behavior and recovery are tracked in [Server #107](https://github.com/gitarman94/Euryphos/issues/107).
- **Qualification:** test invalid/mismatched keys, partial staged files, disk/fsync failures, restart, expired identity, old/new certificate overlap and rollback on disposable Debian 13/systemd. Windows native protected key storage and mTLS support require their own platform work.

Keep endpoint, browser HTTPS and internal-service certificate profiles separate. Do not apply endpoint renewal defaults to service certificates.

### P0.6 — Correct enrollment, authorization, grouping and transport security

**Implemented foundations**
- NATS restricted shared-credential bootstrap protocol and Agent CLI; UUID-bound device certificate issuance; device-certificate WSS identity and per-device ACLs. Agent commit [dc1ae10](https://github.com/gitarman94/Euryphos-Agent/commit/dc1ae10db6fae00c6b2b35b82b1d82b30988ec9b) switches the Linux installer to NATS-only enrollment. Complete installer/package and Setup broker qualification under [issue #53](https://github.com/gitarman94/Euryphos/issues/53) and #22.
- Mandatory HTTPS-only browser, administrator API and Setup ingress is implemented on main.
- Static and dynamic local groups exist, with correlated membership reconciliation and blank/null rule-value protections. Group membership remains optional and is not an authorization boundary.
- General application install/uninstall actions are rejected; installed-software inventory and OS patch management remain separate.

**Remaining**
- Complete the common optional target selector for direct devices and static/dynamic groups across persistent Policies, information Questions and Tasks/Actions. Snapshot resolved targets and preserve history; membership never grants RBAC or cross-device authority [issue #54].
- Implement granular per-capability RBAC for operators and groups, with Active Directory compatibility and Linux directory-attribute equivalents. Keep user/group authorization separate from device identity and targeting.
- Add directory-derived group membership where approved (AD/LDAP and Linux-compatible sources); define source freshness, deletion and failure semantics before adding more connectors.
- Qualify the NATS-first Linux installer/package path and complete routine Agent-operation migration. Keep HTTPS-only browser/Setup ingress intact; remove transitional device HTTP paths only after NATS replacements and recovery tests pass.
- Keep delivery-expiry signing/acceptance, signer trust, per-device permissions and TLS verification fail-closed. Standard PKIX/DNS SAN plus exact SPIFFE URI verification is required; `InsecureSkipVerify=false`.
- Complete the external Agent WSS FQDN/listener/ingress and remote topology lifecycle only when Setup can provision certificates, firewall/listener settings, health checks, upgrades, rollback and recovery together. Do not expose unfinished placement choices.

**Acceptance:** test direct/group target resolution, overlapping/empty groups, membership changes, group source loss, RBAC denial, cross-device denial, fresh enrollment through the supported installer and NATS disconnect/restart recovery.

### P0.7 — Documentation and sequencing (IN PROGRESS)
- Remove repeated merged-PR narratives, duplicate status tables and superseded correction queues.
- Keep this backlog authoritative for active work, the handoff concise, and owner decisions/requirements separate from implementation status.
- Preserve unique architecture, security, recovery, platform and owner-decision details; do not delete unresolved requirements when shortening history.
- Keep diagrams only where they clarify current flows; verify them against current contracts.
- Order development by dependency and test evidence, not by the date an item was first recorded.

### P0.8 — FOSS SBOM and software supply-chain gates — BASELINE COMPLETE

**Implemented on both repositories' main branches:** pinned Syft generates SPDX and CycloneDX SBOMs; Grant enforces the explicit FOSS license policy; govulncheck scans Go dependencies; release/CI artifacts retain reports. Tool downloads and versions are pinned/verified and unknown or disallowed license findings fail the gate. The Agent and Server workflows run these checks as required CI jobs.

**Maintenance and release follow-up:** review dependency/tool updates regularly, keep transitive-license evidence current, review vulnerability findings, and verify signed provenance against actual tagged release artifacts. Grype remains conditional on owner-approved/commercially compatible vulnerability feeds. Do not install scanner tools on managed endpoints or transmit private customer inventory to third-party scanners.

This baseline is complete; routine maintenance belongs in P8 release qualification, not as an unstarted P0 implementation task.

## Owner-confirmed product requirements — 2026-12-03

These requirements define the intended product; they do not describe capabilities already implemented. The detailed decision register and unresolved questions remain in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md).

- **Fleet-wide management:** Euryphos is an overarching corporate endpoint-management platform for low-latency querying, insight, issue remediation and controlled fleet-wide changes. It must be able to retrieve broad OS-specific facts, not only a fixed short inventory list.
- **Device records and optional groups:** every successfully enrolled device is a connected fleet record in its own right. Groups are optional collections—static or rule-based—that make it easier to target policies, information queries/questions and tasks/actions. A device can also be targeted directly. Group membership does not determine connection state or grant permissions; RBAC and per-device authorization remain separate.
- **Continuous policy enforcement:** administrators author and maintain code-based policies on the Server, target individual devices or optional device groups, and deliver them to Agents. Policies persist in encrypted Agent database file(s), evaluate periodically and on relevant system events, and continually enforce desired state. Runtime/language, signing, publishing rights, resource limits, offline rules and conflict handling remain open.
- **Privileged Agent:** Linux service runs as root and Windows service as SYSTEM, without interactive user prompts. It must perform the authorized management work with very low system and user-visible impact.
- **Administrator authorization:** every management capability/sub-capability has its own RBAC permission, assignable to individuals and groups. Active Directory compatibility is required; exact directory/federation integration remains open.
- **Setup stack operations:** Setup manages server-to-server certificates, service lifecycle, shared settings, coordinated version updates and server reboots across the Euryphos Server stack. Topology, HA, rolling order and partial-failure recovery remain open.
- **Inventory boundaries:** the devices table holds core current system/hardware/OS/network identity facts. Installed software and performance data are separate data domains. The detailed field list already captured in the handoff must become explicit collection and freshness criteria.
- **Endpoint platforms:** Windows 10 and later, Windows Server 2016 and later, and Debian-, Arch- and Fedora-family Linux distributions and derivatives. macOS is deferred. Exact release and architecture qualification is still required.
- **Scale:** support a small home-lab deployment of roughly a dozen endpoints with Master, database and NATS co-located, while designing for organizations with more than one million endpoints. “Unlimited instantly” is an ambition for responsiveness and avoiding arbitrary fixed caps, not an infinite-capacity or zero-latency guarantee.
- **Data handling:** Agent-collected and Agent-exchanged data must be stored locally in encrypted database file(s). Server retention, encryption/key management, backup, export and deletion policy remain open.
- **Device certificates:** installation provisions public trust material; after authorized bootstrap, Server issues a unique device certificate associated with the endpoint serial number. Subsequent Agent communications use that identity. Certificate lifetime and renewal window are configurable on the Server; Agent checks daily and on a new Server connection. Initial bootstrap proof and serial/VM collision handling remain open.
- **Agent configuration and check-in:** installation supplies an XML configuration file containing the Server/broker address, check-in interval and other runtime variables. The XML schema and migration from current JSON implementation remain open. Logical check-in uses NATS, not HTTP polling. The client XML also needs a configurable stagger window and startup/reconnect jitter so a large fleet does not synchronize its traffic.
- **Check-in synchronization:** handle Server information requests, policy deltas, certificate-renewal eligibility, default device facts and queued results. Send core device facts on check-in and relevant changes. Persist data locally and deliver it when connected. New policies, admin requests and urgent commands are pushed immediately over NATS; check-in is reconciliation. New/changed policy revisions are downloaded, validated, stored/activated in local encrypted SQLite and executed immediately. When nothing changed, Agent loops its existing local policy set and evaluates it. Whether that loop executes every policy or only trigger-eligible policies remains open.
- **Policy triggers and context:** policies have service-start and/or system-event triggers, may skip service-start execution, and can run as the Agent service identity or logged-in user. Exact context selection and event catalogue remain open.
- **Local storage:** encrypted local SQLite holds Agent execution state. The current PendingJob journal uses AES-256-GCM; Unix key files are owner-only and Windows key material uses DPAPI. Extending this protection and schema to policy, result and collected/exchanged data remains open.

**Important:** the backlog still contains implementation and qualification work for much of this scope. Owner approval of a requirement must never be reported as implementation, test completion or production qualification.

- **Component-independent deployment (DEC-087):** Master, SQL database and NATS are independently deployable roles. Any supported combination of co-location and separation is valid; all three may run together, each may run separately, or two may share a host while the third is remote. The deployment environment determines placement. This is one product architecture, not separate small/enterprise editions. The current embedded SQLite implementation remains local-only; remote SQL requires a supported client/server backend and is not yet implemented. An external SNI-aware L4 load balancer is optional and can distribute new Agent TLS connections across a NATS pool using TLS passthrough.

## Authority and product workflow

Decision labels and approval rules are defined in [PROJECT_HANDOFF.md#consolidated-owner-working-agreement](PROJECT_HANDOFF.md#consolidated-owner-working-agreement). The owner decision register is maintained once in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md).

The operator workflow is install, secure, connect, manage and maintain. Keep internal infrastructure choices out of normal Setup screens unless they require a customer decision. Operator errors must state the failure, resulting system state and corrective action. Security-sensitive operations require authorization, audit and a tested recovery path.

Current workflow requirements:
- Setup installs, repairs and upgrades the supported server deployment.
- HTTP-based browser, administrator API and Setup endpoints must use HTTPS from first launch; DEC-052 prohibits port 80 and plaintext HTTP fallback. Agent management traffic uses NATS over WSS/TLS on TCP 443 under DEC-085; private Server-to-broker and broker-cluster links use native NATS/TLS.
- **Approved target (DEC-053, transport refined by DEC-085):** Agents initiate persistent outbound NATS over WSS/TLS on TCP 443 and enroll through an authenticated, restricted NATS bootstrap flow. No second manual approval after valid authorized enrollment. Current HTTP enrollment/polling is transitional implementation.
- The Console manages fleet inventory, groups and implemented actions.
- Maintenance manages accounts, certificates, server settings, health, audit and database operations.

**P1.6.5.1:** Mandatory HTTPS-only administrator/API/Setup ingress and first-launch TLS are implemented on `main`. All five Setup HTTPS conversions are present. All Server CI checks passed in [run 47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868). The former PR #51 was closed as superseded because its branch had diverged 239 commits; its source changes were transplanted into main without its stale docs. Debian 13 qualification, routine certificate replacement and end-to-end device mTLS remain separate work.

## Milestone operating model

**Milestone rule:** one small, independently verifiable outcome per PR. Include the required code, focused tests and documentation together; separate real-host qualification from CI. Avoid both oversized PRs and trivial file-by-file fragmentation.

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

## Implemented baseline — concise reference

Server and Agent main branches already contain the following foundations; do not recreate them:
- HTTPS-only Server UI/API/Setup ingress; PKI identities, protected key storage and staged certificate operations.
- Hardened NATS service, restricted bootstrap, outbound device-certificate WSS, per-device ACLs and pinned-broker tests.
- Fleet inventory/history, static/dynamic groups, administrator/session safeguards, audit and Maintenance.
- SQL outbox, encrypted Agent inbox/journal, durable acceptance, signed delivery expiry, results/progress/leases and Force Cancel.
- Linux packaging and patch-management foundations; Windows/Linux Agent inventory and service foundations.
- FOSS SBOM/license/vulnerability gates in both CI pipelines.

**Not qualified for production:** disposable Debian 13/Proxmox install/upgrade/recovery, public WSS ingress, complete Windows end-to-end service/transport workflow, all supported distribution/release combinations and measured fleet capacity. See P0–P9 and the live issue queue.

## Product boundaries

| Experience | Responsibility | Lifetime |
| --- | --- | --- |
| **Setup** | Install, reinstall/repair, expand, reconfigure and upgrade the Euryphos Server deployment and its managed components. | Invoked on demand for a lifecycle operation; exits afterward. |
| **Main Server → Maintenance** | Ongoing server administration: accounts/recovery, certificates, service health/controls, database operations, backups, settings, audit and launching Setup. | Persistent part of the always-running Main Server. |
| **Main Console** | Endpoint/fleet inventory, groups, device facts/history, policy assignments, information questions, instructions/actions, results, status, performance and reporting. | Persistent part of the Main Server. |

Setup handles deployment operations; Maintenance handles ongoing server administration; Main Console handles fleet operations.

**In scope:** broad endpoint inventory and history; optional static/dynamic groups; individual or group targeting; information gathering; controlled OS/service/configuration actions; OS patch inventory and patching where implemented; server-authored persistent policies; per-device instruction execution; audited per-device outcomes; secure enrollment, identity and recovery; self-hosted deployment and operations.

**Out of scope unless separately approved:** general application/software distribution and removal (Euryphos is not an SCCM replacement); Agent-to-Agent communication; endpoint inbound management listeners; arbitrary remote shell/relay/proxy; required group membership for enrollment; separate product editions for small/large customers; automatic certificate cutover without proof-of-possession; claims of million-device capacity or formal compliance without evidence.

## Current implementation boundaries

- **Server:** Go + local SQLite in the supported single-host profile; HTTPS Console/API/Setup; inventory/history, groups, jobs, audit, PKI and Maintenance foundations.
- **Agent:** separate Go service; Windows/Linux inventory foundations, initial system actions, Linux apt/dnf/pacman patching, encrypted SQLite journal and device identity.
- **Transport:** NATS WSS is implemented for enrollment, work notifications, results, progress and leases. Agent Linux installer bootstrap now uses NATS-only enrollment (dc1ae10); claim/start/presence/inventory still use transitional HTTPS.
- **Security:** strict DNS/PKIX + SPIFFE on qualified NATS paths; protected ML-DSA-87 signer lifecycle and signed expiry. Debian 13 Setup qualification, offline-trust-age policy and CRL freshness/session qualification remain.
- **Deployment:** Master + local SQLite + optional local NATS only. Public WSS, remote placements and HA remain disabled pending full Setup lifecycle.
- **Product model:** generic jobs are transitional. First-class Questions, Actions, Tasks, Policies, Deployments and Results plus common targeting remain.
- **Qualification:** CI is not disposable-host, full platform or scale evidence. Follow P9 for gates.


## P1 — Separate Setup, Maintenance and fleet management

### P1.2 Additional topology and deployment-profile support
- Current executable profile: one Master with embedded SQLite and optional local NATS. Dedicated remote SQL/NATS placement is not yet supported; do not advertise it as selectable in Setup.
- Keep Custom and all unimplemented component-placement choices disabled. Enable a choice only after its installer, runtime integration, certificate/trust handling, health checks, update path and rollback behavior are implemented and tested together.
- With local NATS runtime already implemented, add dedicated remote broker placement and a supported external database backend only after their identities, trust, installers, health checks and recovery paths exist.
- Complete multi-node validation for DNS, package-repository and inter-node connectivity, resource capacity, certificate trust and component/version compatibility before any host is mutated.
- Do not silently SSH to remote hosts, copy their private keys or provision them without a separately approved remote-host workflow.
- Acceptance: every selectable deployment profile and component placement has an end-to-end installation, verification and rollback test; unsupported combinations remain disabled or are rejected before mutation.

### P1.4 Main Server → Maintenance

**Implemented for the supported Master + local SQLite profile:** account lifecycle and password recovery; last-administrator protection; session revocation and audit; database health/integrity/optimization; consistent backups and guarded restore with rollback; live device-presence/stale-job settings; read-only deployment manifest; filtered audit; and a short-lived, verified-SSH Setup handoff.

**Still open:** staged endpoint certificate proof-of-possession/cutover/rollback; CRL freshness/session policy and Debian 13 qualification; constrained host service controls with authorization/rollback; scheduled database maintenance, retention and archive/offload; automated restore drills; stronger tamper-evident/off-host audit. Do not expose privileged service controls until their helper, allowlist, permission checks, audit and rollback are implemented.

**Acceptance:** every Maintenance API is admin-authorized/CSRF-protected as appropriate; backups and restores preserve integrity and a recovery copy; host recovery remains available without an unauthenticated browser reset; Setup actions require the single-use handoff and verified SSH host key.

### P1.5 Manifest-driven reconfiguration and update orchestration

**Implemented:** Master-owned deployment manifest; verified-SSH read-only discovery and target preflight; Setup's durable operation journal; signed release/provenance verification; explicit approval and typed activation; guarded upgrade/rollback/reconciliation; protected SQLite recovery snapshots; off-host backup verification and manual retention controls. Setup rejects unsupported topologies before mutation.

**Remaining:** disposable Debian 13 product-update/rollback/backup-restore/reboot/uninstall drill; publish and consume one approved tagged release; complete RHEL-family/SELinux host qualification; add multi-node/remote component orchestration only after each role has a tested installer, identity, health, upgrade, rollback and recovery contract. Remote SQL/NATS placement, Custom topology and multi-node mutation remain disabled.

**Guardrails:** no OS package upgrade or host reboot as part of an Euryphos app update; use OpenSSH with verified host keys; keep private credentials out of manifests/journals; unsupported platforms/topologies fail before mutation.

## P2 — Certificate and service trust infrastructure

The P1.6 implementation sequence advances this platform-independent PKI/TLS workstream. Certificate purposes and validation rules must not depend on Debian paths, APT packages or a particular service manager.

### P1.6.1 Purpose-bound X.509 identity validation — IMPLEMENTED

Purpose-specific validation covers browser HTTPS, internal service server/client and endpoint/device identities. It enforces trusted chains, validity, exact EKU/SAN, supported key strength and bounded PEM input. This foundation is integrated with the CA custody, Setup issuance, HTTPS listeners and device mTLS paths summarized in P1.6.2–P1.6.4; remaining work is host-level qualification below.

### P1.6.2–P1.6.4 — CA custody, Setup issuance and runtime trust

**Implemented:** customer PKI import without receiving customer CA private keys; Euryphos two-tier offline-root/online-intermediate model; host-generated service private keys; protected role-separated key storage; purpose-bound X.509 validation; Setup CSR/issue/import workflows; staged Master HTTPS rotation and rollback; NATS server/client identities; protected NATS config, controlled service activation/recovery, Master mTLS probe and dedicated Agent mTLS/WSS identity paths.

**Required trust boundaries:** private keys remain on their destination host; the offline root never resides on the Master; the unprivileged Server process cannot read CA signing keys; service identities use separate purposes/SAN/EKU and service groups; existing identity material is never overwritten on mismatch; replacement remains staged until explicit approval and health-checked activation.

**Qualification:** disposable Debian 13 filesystem ownership/mode, SELinux/RHEL host enforcement, interrupted key/certificate writes, root/intermediate backup recovery, actual listener handshake, and proof-of-possession certificate cutover/rollback. Endpoint staged renewal is implemented (#47/#106); Server/Agent CRL runtime code is implemented (#107), with freshness/session policy and host qualification still open.

## P1.7 — Cross-distribution Linux server deployment

**Implemented:** OS detection and fail-closed support gating; Debian 13 APT path; RHEL/Rocky/AlmaLinux DNF/RPM packaging; signed artifact/provenance verification; SELinux policy packaging and process domains.

**Remaining:** qualify one disposable Debian 13 reference host (install, upgrade/rollback, backup/restore, reboot/recovery, uninstall); qualify RHEL 9 enforcing SELinux install/runtime/upgrade/recovery; then run separate clean-install gates for RHEL 10, Rocky 9/10 and AlmaLinux 9/10. Record exact image, architecture, policy version and AVC evidence. Never use permissive mode or broad host OS updates to make a test pass.

**Release gate:** no distribution is production-supported until its actual clean-install, service, upgrade, rollback, restore, reboot and uninstall tests pass.

## P3 — Modular server deployment and persistent messaging

### P3.1 Internal NATS messaging and broker placement
- **Implemented:** NATS service/packaging, protected Master identity, auth-callout, loopback WSS, restricted bootstrap, device mTLS/ACLs, outbox/inbox and live Agent messaging.
- **Remaining:** public WSS/DNS/SAN and external routing; NATS installer/package qualification and Debian 13 Setup/recovery evidence [#22/#53]; routine claim/start/presence/inventory migration from HTTPS [P3.1.1e]; and later broker placement/cluster lifecycle.
- SQLite remains the durable business source of truth; broker delivery alone is not proof of receipt or completion. Agents remain outbound-only and use unique revocable identities.
- **Approved target:** NATS WSS/TLS on TCP 443 at the Agent edge; native NATS/TLS for private links. JetStream provides durable instructions, acknowledgements and results; Object Store holds immutable chunked policy/instruction content. Benchmark stream/consumer topology before scaling.
- Advertise remote broker placement only after Setup supports trust, health, restart, upgrade, rollback and network-failure recovery.

### P3.1.1 — Agent bootstrap, device certificates, NATS push and check-in

**Implemented:** restricted NATS enrollment/auth-callout; Server-assigned UUID and device certificate issuance; outbound device-mTLS WSS; per-device subject ACLs; SQL outbox/Core NATS wake-ups; encrypted Agent inbox/deduplication; correlated results, progress and running leases; durable acceptance; signed expiry; Force Cancel. Actual Agent/Server paths have pinned NATS 2.15.3 integration coverage.

**Remaining transport gaps:** the Linux installer selects NATS-only bootstrap (Agent dc1ae10/da9480), and clean-install Setup now requires enabled/active Master mTLS before first-admin creation. Complete Debian 13 installer/Setup qualification and interrupted-activation recovery evidence [#22/#53]. Claim acquisition, start acknowledgement, ordinary presence and inventory also remain HTTPS. The WSS listener is loopback-only pending Setup-managed public FQDN/DNS SAN, trust and external ingress. Do not add an inbound Agent listener or native NATS exposure to endpoint networks.

**P3.1.1e — logical check-in, policy sync and event delivery**
1. Define versioned NATS contracts for check-in reconciliation, information requests, policy revisions, renewal eligibility, device-fact changes and queued state/results.
2. Push urgent requests and changed policies immediately; scheduled check-in reconciles state. Use stable IDs, encrypted local persistence, idempotent acknowledgements and restart replay.
3. Verify policy signature, target, schema and resource limits before atomic activation. Policy language/runtime and execution context remain owner decisions.
4. Finalize XML Agent configuration and safe migration from JSON: broker/trust, bootstrap, intervals/jitter, privacy controls and credential handling.
5. Bound downloads, retries, concurrency and queue pressure; pace non-urgent fleet rollouts.

**P3.1.1f — scale and failure qualification**
- Measure session count, reconnect waves, event/result throughput, inventory ingestion, queue pressure, resource use and p50/p95/p99 latency.
- Inject Agent, Master, NATS and SQLite restart/loss, duplicate/stale events, lost acknowledgements, offline Agents and slow subscribers.
- Test representative fleet sizes and report recovery time and measured capacity. The >1M objective is not a current capacity claim.

**Topology:** current supported setup remains Master + local SQLite + optional local NATS. Remote SQL, remote brokers, cluster/gateway/leaf topology and HA require full Setup trust, health, upgrade, rollback and recovery.

### P3.2 Database abstraction and external backend
- Keep SQLite as the zero-setup all-in-one default.
- Introduce a deliberate dialect-aware data-access/schema layer; the current SQLite-specific schema/query implementation cannot be switched to another driver by changing a DSN.
- No external SQL vendor/backend has been selected. Evaluate candidate backends only after an explicit owner decision; define supported versions, Go driver, licensing/provenance, dialect/schema strategy, query semantics, transaction behavior, locking and backup/restore before implementation.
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

### P5.1 Agent identity, shared bootstrap and certificate lifecycle

**Approved:** installation uses the same package/XML path for manual, Configuration Manager and non-domain deployment. A reusable, extractable bootstrap credential creates a new Server-assigned UUID and is never a normal Agent credential. The Agent creates its private key locally and receives a certificate bound to the UUID. Hardware serial is an attribute, not the cryptographic identity. Normal traffic uses an individual device certificate and per-device NATS permissions; no inbound listener, Agent-to-Agent access or relay/proxy.

**Implemented:** restricted NATS bootstrap CLI, UUID-bound CSR/certificate issuance, protected local identity, device-mTLS WSS and live per-device ACL tests. Agent commit dc1ae10 switches the Linux installer to NATS-only bootstrap; Server #53 remains open for installer/package qualification and Setup broker activation. Dedicated device mTLS API support is a separate transitional channel.

**Remaining:** NATS installer/package and Setup qualification (#22/#53); proof-of-possession activation/cutover/overlap/rollback/revocation for the staged endpoint identity; CRL freshness/session policy and Debian 13 qualification (#107); Windows native key protection/mTLS and platform-specific qualification. Staged renewal (#47) and Server policy (#106) are complete; never replace the active identity during staging. macOS endpoint support remains deferred.

### P5.2 Encrypted local SQLite state
- Implement the owner-required local encrypted SQLite database file(s) for Agent policy tables/state and persisted data collected from or exchanged with the Server.
- Persist received policy revisions, policy evaluation state, information requests, command/task output, inventory changes, acknowledgements, pending transmissions and results that must survive disconnects/restarts.
- Provide queryable local tables for eventual policy code to read. Do not select or implement the policy language/runtime in this milestone; the owner explicitly deferred that decision.
- Keep the install-provisioned XML configuration file separate from the encrypted operational data database. The exact XML schema and migration from current JSON settings remain open.
- Choose and validate encryption, integrity, OS key protection, atomic/crash-safe writes, database migration, key rotation/recovery, backup/restore and local access controls. Do not assume flat-file segments or server-public-key wrapping; those were prior proposals, not approved requirements.
- Document the trust boundary: encryption at rest does not prevent a privileged root/SYSTEM administrator from inspecting a running service or process-accessible keys.
- Acceptance: crash/reboot recovery, corruption handling, upgrade migration, key rotation and bounded disk use are tested on required Linux and Windows platforms.

### P5.3 Privileged Agent services and platform lifecycle
- Preserve the owner-required Linux root and Windows SYSTEM service identities; do not reduce the Agent to an unprivileged service as the product model.
- Harden the privileged service, IPC, installers, configuration, encrypted database/key access, release validation and update/rollback paths without removing required endpoint access.
- Implement and qualify the Windows 10+ and Windows Server 2016+ native service lifecycle and installer/updater.
- Qualify Linux service/install/update behavior across Debian, Arch and Fedora families and their derivatives, including relevant Ubuntu/Mint, CachyOS, Nobara and Bazzite/Atomic variants.
- Keep macOS deferred until the owner reopens that platform scope.
- Acceptance: platform support matrix is backed by automated and real-machine install, silent deployment, boot, restart, update, repair, rollback, uninstall and recovery tests.

### P5.4 Broad inventory, check-in and policy enforcement
- Expand collection beyond the current inventory categories to broad OS-specific facts, including the required core device detail fields; keep installed software and performance information outside the core devices row.
- Implement the owner-defined default device-information payload on logical check-in and report relevant core-field changes without waiting for the next scheduled check-in.
- Implement logical NATS check-in for outstanding Server information requests, policy revision synchronization, certificate-renewal status, default device facts, acknowledgements and queued results.
- Implement immediate NATS notifications for newly assigned/changed policies, administrator information requests and urgent commands; scheduled check-in remains reconciliation, not the gate for new work.
- Implement version comparison against local encrypted SQLite. When a policy is new/changed, download and validate it, store/activate the revision transactionally, and execute the newly accepted policy immediately. When no revision changed, loop the existing local policy set for evaluation.
- Preserve the owner-defined triggers: each policy has service-start, system-event or both; allow the explicit skip-on-service-start behavior. The remaining decision is whether the unchanged-policy loop executes every policy on every check-in or only policies whose trigger conditions are due.
- Implement system-level event monitoring and efficient policy scheduling. Define initial Windows/Linux event sources, filtering, debouncing, deduplication and bounded resource use.
- Support execution under the privileged Agent service identity or logged-in user as appropriate; exact per-policy selector, no-user/multiple-session behavior and security boundary remain open.
- Keep policy language/runtime deferred. Define message/storage/trigger/execution contracts without selecting a coding language or runtime until the owner approves it.
- Persist policies, local evaluation state, collected/requested information, action output and pending results in encrypted local SQLite. Deliver results through NATS when connected; preserve and retry them after disconnect/restart without duplicate application.
- Acceptance: cross-repository tests prove immediate policy notification, changed-policy download and activation, first execution, unchanged-policy evaluation, event/service-start triggers, desired-state re-enforcement, durable local results and reconnect delivery without duplicate application.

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
- Implement Server-authored code-based policies targeted directly to devices or to optional device groups; deliver policy revisions to the Agent's encrypted local SQLite store over NATS.
- Each policy must support service-start trigger, system-event trigger, or both; support an explicit skip-on-service-start setting; continuously evaluate/enforce desired state.
- Add a Windows/Linux system-event monitoring and policy scheduling contract. Event catalogue, throttling, debouncing and resource ceilings require design.
- Support policy/action execution as the privileged Agent service identity or logged-in user where selected. The per-policy selector and multiple/no-session behavior remain open.
- **Deferred by owner:** do not select or implement a policy language/runtime yet. Keep the language and code execution model as an explicit design decision for a later phase.
- Include policy signing/trust, author/publisher RBAC, versioning, activation/rollback, conflicts, offline authorization, audit, execution limits and verification.
- Include preflight, package signature validation, source allowlists, rollback limits and audit.
- Acceptance: repeat application is safe/idempotent where possible and reports partial/failed state accurately.

### P7.4 Common group targeting for policies, information questions and tasks/actions

**Tracked implementation:** [Euryphos issue #54 — common optional group targeting](https://github.com/gitarman94/Euryphos/issues/54).

- Treat each successfully enrolled device as a connected fleet record, whether or not it belongs to a group.
- Keep groups optional. A group is a named collection of devices used to make target selection easier; it is not an enrollment state, device status or permission boundary.
- Allow an operator to target an individual device or a group when creating a policy assignment, an information query/question or a task/action.
- **Group model:** static membership is changed explicitly through member add/remove operations. Dynamic group type is immutable and uses 1–20 rules over an allowlisted set of device fields: hostname/FQDN, OS family/version/distribution/distribution-version/architecture, directory type/domain/OU/site, manufacturer/model/serial/chassis, Agent version, timezone and CPU model/vendor. Rule operators are case-insensitive `eq`, `ne`, `contains`, `starts_with` and `ends_with`; `match_operator` is `all` or `any`. A rule value is 1–512 characters. Empty or NULL inventory fields never match, including `ne`. Dynamic membership is reconciled after changed system inventory, when a group is created or updated, and after device merge. Directory rules only match facts reported by the endpoint; absent directory attributes remain non-matches.
- **Implemented foundation:** shared transaction-aware `resolveDeviceTargets` is used by generic job creation. It resolves direct IDs and static/dynamic group IDs with bounded queries, filters to approved non-merged devices, removes overlaps and returns a sorted distinct device set. In the same job-creation transaction, Euryphos persists immutable `job_targets`, selected group ID/name snapshots and per-device `job_target_sources` entries for every direct or group inclusion. Source history is retained across later membership changes and device merges; the original source device/group ID and selection-time group name are kept. Job detail API returns `target_sources`; the console displays them in its **Selected by** column. Full Go tests, vet, builds, package checks and supply-chain checks passed in [#4674](https://github.com/gitarman94/Euryphos/actions/runs/48172491110); live Agent–Server NATS integration and subject authorization passed in [#185](https://github.com/gitarman94/Euryphos/actions/runs/48172491374).
- **Remaining:** reuse this selector for first-class Questions, information requests and Policy assignments as P0.4 object APIs land; define their target-resolution timing and history semantics; finish operation-specific authorization and lifecycle acceptance. The generic job implementation is not a substitute for those first-class objects.
- Enforce RBAC and per-device authorization independently of group membership. Membership selects devices; it does not grant an administrator permission or expand an Agent's device identity. The Agent receives device-scoped work only and never expands group membership.
- Acceptance: an enrolled device is visible and directly manageable without group membership; group membership changes do not change connection/presence state; policies, information requests and tasks/actions resolve the expected unique device set; cross-device authorization remains denied.

## P8 — Enterprise security and release qualification

- Implement fine-grained RBAC and authorization tests; add MFA and SSO only with a defined identity architecture.
- Review session management, CSRF, API authentication, enrollment, secrets, certificate handling, uploads, privilege boundaries and audit integrity.
- Add dependency and release provenance checks, FOSS SBOM generation and license/Go-vulnerability gates (Syft, Grant, govulncheck), SPDX/CycloneDX artifacts, signed artifacts and supported upgrade paths. Add Grype only after its enabled vulnerability-feed licenses are approved for commercial use.
- Conduct threat modeling and independent security review before production claims.
- Load test incrementally (for example 10k, 50k, 100k, 300k, 500k and 1M+ simulated connected Agents where test infrastructure permits) and measure memory/client, file descriptors, TLS/WSS CPU and overhead, throughput, reconnect storms, p95/p99 dispatch latency, SQLite and Server write/worker contention, JetStream storage/consumer load and failover.
- Validate backups, restores, certificate rotation, CA loss, broker loss, Master loss, DB loss and disaster recovery.
- Acceptance: documented security, reliability, scale and recovery gates pass on the exact supported release topology.

## P9 — Regression testing and product tuning readiness

**Start now; do not wait for feature completion.** Track requirements, source, tests, workflows and qualification evidence in [Server issue #108](https://github.com/gitarman94/Euryphos).

- Classify coverage as unit, SQLite/API, UI, actual Server+Agent+pinned-NATS, platform/package, disposable-host or load/failure. State the evidence level; a mock or CI build is not host qualification.
- Every fix adds a test that fails on old behavior. Feature tests include rejection/authorization, duplicate/retry, restart/recovery and boundaries. Use injected clocks, not sleeps.
- Core regression workflow: install/admin bootstrap; enrollment/identity/revocation; inventory/history/groups/targeting; Questions/Actions/Tasks/Policies; patching; results/audit/RBAC; expiry/replay/cancellation; restart, backup/restore and upgrade/rollback.
- Qualify the Server on Debian 13/Proxmox CT; qualify each Windows/Linux distribution release and architecture separately. macOS remains deferred.
- Before tuning, establish repeatable small, medium and larger topology baselines. Measure CPU, memory, SQLite, network, NATS/queue behavior, throughput and p50/p95/p99. Optimize only measured bottlenecks and rerun regression.
- Exit requires traceable in-scope requirements, passing critical workflows on CI and reference hosts, no known cross-device/data-loss/unsigned-execution/plaintext-fallback/double-execution defect, qualified recovery and reproducible performance baselines.

This is a readiness path, not a claim that the product is production-ready or capable of >1M endpoints.

## Owner decisions

The authoritative decision register is in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md). Do not duplicate it here. P1.6.5.1 still requires owner review of the bootstrap CA/server-leaf trust experience and the ephemeral local Setup certificate UX; implementation is on `main` and the superseded PR #51 is closed.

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
- Reusing or sharing the Server's SQLite database from the Agent. The Agent has its own encrypted local SQLite database.
- A permanent separate Setup daemon.
- Arbitrary remote shell execution through either UI.
- Unattended remote access that bypasses operator-configured identities and host-key verification, or copying private keys between nodes/workstations.
- Automatically upgrading customer-managed database engines.
- Treating a 300,000-agent target as achieved capacity before testing.


## Owner-approved scalability objective — no fixed endpoint ceiling

**OWNER-APPROVED OBJECTIVE:** Design Euryphos for effectively unbounded horizontal growth; the eventual deployment may exceed one million managed endpoints. The previously mentioned 300,000 figure was an arbitrary example, not a ceiling, target or capacity claim.

Literal infinite capacity cannot be guaranteed. The architecture must avoid arbitrary fixed ceilings and provide a credible path to horizontal partitioning, service scaling and capacity expansion. Actual capacity must be established by load tests and operational qualification at progressively larger scales.

**Current state:** single-node Debian 13 + local SQLite reference deployment; not qualified for million-device or horizontally scaled production operation.

**Approved:** NATS Agent transport and an independently scalable broker tier under DEC-053. **Not selected:** replacing SQLite, remote database vendor, database partitioning, exact broker cluster sizes/gateway layout, multi-region/HA topology, or a fixed endpoint capacity. These require engineering design and qualification; SQLite remains single-host only.

Required future design/validation:
- Define endpoint-count and growth scenarios, including >1 million.
- Model per-device state, inventory volume, telemetry, jobs, audit and certificate lifecycle at scale.
- Identify partition keys and cross-partition operations without committing to a design prematurely.
- Define service boundaries, statelessness, queueing/backpressure and failure isolation.
- Benchmark enrollment, heartbeat, inventory ingestion, job dispatch/results, certificate renewal and audit throughput.
- Test noisy-neighbor isolation, reconnect storms, server/broker/database failures, rolling upgrades and recovery.
- Publish measured limits and tested topology; never describe a target as achieved capacity without evidence.


## Standing owner working instructions

Follow [PROJECT_HANDOFF.md#consolidated-owner-working-agreement](PROJECT_HANDOFF.md#consolidated-owner-working-agreement) in the server repository. Owner approval labels are mandatory. Do not treat existing code or assistant proposals as approval. Keep routine progress reports concise and include completed, not completed, approval needed, validation and exact documentation links.


---

# Owner-approved policy, instruction and authoring requirements — scope reference, not a status checklist (2026-12-03)

This section records owner-approved product scope and deferred choices. It is normative, not a progress checklist: these items define the intended product, but are not all scheduled or implemented. Current status and work order live in P0–P9 and the Current Work Queue. The full decision record is in the Project Handoff. The full numbered decision record and open questions are in [PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions](PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions).

## Confirmed requirements

- Define distinct product objects for Questions, Actions, Tasks and persistent Policies; keep Deployments and Results as separate concepts.
- Define a common versioned revision model for Questions, Actions, Tasks and Policies; preserve revisions and support restoration/rollback. Each deployment must pin the exact revision.
- Define a common package/manifest contract that can represent native PowerShell, CMD, Linux and macOS components. Whether a higher-level Euryphos language is needed remains open.
- Design the integrated administrative-UI authoring/editor experience. A VS Code extension is later work.
- Use JSON for metadata/manifests and evaluate binary streaming for package content; do not Base64-encode ordinary binary packages. This is a technical recommendation, not a finalized transfer protocol.
- Reconcile package delivery with the owner-approved outbound Agent-to-NATS/WSS/TLS architecture before implementation. JetStream Object Store is the selected package-content path; validate chunking, resumability, integrity/signature checks, bounded download concurrency and backpressure.
- Require complete Agent-side package download, digest validation and digital-signature verification before execution. Agent automatically retries failed/incomplete downloads. Unsigned instructions are rejected.
- Design certificate/key issuance, custody, signing, revocation and rotation.
- Implement temporary instruction delivery TTL and separate result-retention TTL for Questions, Actions and Tasks: configurable 5 minutes to 10 days, units minutes/hours/days.
- Keep persistent Policies installed and evaluating/enforcing/reporting until explicitly withdrawn; do not apply temporary instruction TTL to installed policies.
- Support static/manual and dynamic/rule-based groups, plus external group sources LDAP, Active Directory and SCCM collections. A device can belong to multiple groups.
- Keep one-time commands/instructions separate from persistent policies.
- Provide device-level policy health and targeted-instruction views; aggregate policy health and instruction executions in separate Console sections.
- Define clear pass/fail outcomes for checks and fixes; finalize status names and transitions.
- Detect and warn about potential policy conflicts; define severity and any deployment-blocking classes.
- Keep Euryphos out of general software distribution; do not build an SCCM replacement.
- Implement granular RBAC for distinct administrative operations; administrators retain full access.
- Upload policy results and state changes; maintain central Server audit logging and comprehensive rolling Agent logs.
- Provide deployment pause, resume, cancel, rollback and policy withdrawal controls, with granular RBAC.

## Deferred or not yet approved

- Scheduled deployment and staged rollout (future expansion; immediate deployment is the initial workflow).
- Final policy language/orchestration model.
- Final package/archive format, manifest schema, compression, size limits and resumable transfer.
- Final policy conflict-resolution/blocking behavior.
- Exact status vocabulary and state transitions.
- Final editor testing/sandbox architecture and production signing approval workflow.

## Dependency order before implementation

1. Define Question/Action/Task/Policy/Deployment/Result object relationships.
2. Define the package and manifest contract.
3. Define signing, trust, key custody and revocation.
4. Implement the selected Agent delivery path using NATS over WSS/TLS on TCP 443, with JetStream durable work and Object Store chunked packages.
5. Define execution, privilege, retries, idempotency and result contracts.
6. Define group targeting snapshots and external synchronization.
7. Define policy lifecycle, checks, remediation, removal and scheduling.
8. Build UI sections and integrated editor against the agreed contracts.

Do not start editor implementation or a new package-delivery protocol before the object model, package contract, trust model and Agent transport design are reviewed.


---

# Supplemental owner-approved requirements — execution, trust and group reconciliation (2026-12-03)

These are approved requirements and design constraints, not a status checklist or implementation claim. Current status and execution order are maintained in active P0–P9 sections and Current Work Queue. Detailed decisions and open issues: [PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions](PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions), section F.

## Confirmed requirements to implement

- Adopt the object model: Question = collect/evaluate; Action = operation; Task = workflow combining Questions and Actions; Policy = persistent validation/remediation definition.
- Add per-Action/script approval metadata. Some actions require no approval; sensitive actions can require approval. The approval workflow and override permissions remain open.
- Policy code controls validate-only versus validate-and-fix behavior and can define preconditions before remediation.
- Manage signing certificate material in Server Settings > Certificates; persist trusted public verification material on each Agent for offline policy verification.
- Agent service defaults to root on Linux/macOS and SYSTEM on Windows; user-context execution must be explicitly requested.
- Support stop-on-error and continue-on-failure instruction execution. Preserve step-level failure results in either mode.
- Default Agent logging records lifecycle and error metadata without dumping all command output. Add an Agent-configurable verbose mode for expanded output capture.
- Policy withdrawal removes policy-owned local artifacts/state and records the removal action.
- Group synchronization is scheduled/configurable and has a manual Sync now action.
- Maintain persistent policy-to-group assignments and run background reconciliation so newly matching devices automatically receive the active assigned policy revision without a manual redeployment.

## Open gates; do not guess

- [x] Agent transport: persistent outbound NATS over WSS/TLS on TCP 443 is the approved architecture (DEC-053/DEC-088); NATS remains the broker/message switch. Private Server-to-broker and broker-cluster links use native NATS/TLS. Browser/admin/Setup surfaces use HTTPS under DEC-052. DEC-088 supersedes the earlier DEC-085 no-DNS-match exception: standard PKIX/DNS SAN plus exact SPIFFE URI verification is required with `InsecureSkipVerify=false`.
- [ ] Define approval requirements, second-person approval, MFA step-up, notification, waiver authority and per-action/task propagation.
- [ ] Define behavior when devices leave a policy-target group.
- [ ] Define whether policy withdrawal reverses system changes or only removes policy-owned files/state.
- [ ] Define the exact user-context execution selection and behavior when no user is logged on.
- [ ] Define continue/stop error behavior scope/default and verbose output retention/upload.
- [ ] Define signing private-key custody, rotation, revocation and offline Agent trust updates.
- [ ] Confirm group sync default interval; one hour is a suggestion, not approved.


---

# Messaging architecture and capacity gate

NATS is the approved messaging platform. Agent edge transport is WSS/TLS on TCP 443; private service and broker links use native NATS/TLS. Use Core NATS for transient events, JetStream for durable instructions/acknowledgements/results, and JetStream Object Store for immutable chunked policy/instruction content. Implement durable semantics, per-Agent ACLs, deduplication, backpressure and reconnect recovery before claiming offline delivery. Benchmark realistic steady-state traffic, fan-out, object transfer, reconnect storms and failure recovery; report CPU, memory, throughput, queue growth and p95/p99. Do not benchmark alternatives or claim capacity without measured evidence.

# Cross-cutting implementation constraints

Classify work as **FIX**, **COMPLETE**, **VALIDATE**, **DEVELOP** or **DECISION**. Preserve sound foundations; trace dependencies, data compatibility, security and tests before replacing them. Complete corrections and required qualification before expanding scope.

- Agent check-in intervals are configurable in seconds. Random-stagger default: **600 seconds**; recommend **900 seconds or more** for larger fleets.
- Independently randomize startup, routine check-in and reconnect schedules; use bounded jittered backoff. Keep liveness, inventory and policy sync cadences distinct.
- Urgent work uses the persistent NATS connection and must not wait for periodic check-in.
- Test fleet-wide reconnect distribution and recovery; do not infer scale from broker vendor connection claims.

