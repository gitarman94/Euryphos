# Euryphos — Implementation Backlog

**Purpose:** Consolidated inventory of work required to deliver Euryphos. This backlog is both the long-range work inventory and the source of truth for selecting the next dependency-ready milestone. Execution follows the milestone operating model below.

**Status date:** 2026-12-15
**Server repository:** `gitarman94/Euryphos`
**Agent repository:** `gitarman94/Euryphos-Agent`

## Quick read

| Area | Current state |
|---|---|
| Product maturity | Early development; not production-ready. |
| Supported deployment | Master + local SQLite + co-located NATS. NATS is mandatory. Remote SQL/broker placement and HA are not supported by Setup yet. |
| Agent control plane | Authenticated per-device NATS/WSS/TLS on TCP 443; no Agent HTTPS fallback. Paired lifecycle/CRL control paths are NATS-based. |
| First-install | P0-A remains the first priority. Server PR #190 is draft/open; see the dedicated P0-A section for current head, tests and blockers. |
| PQC | Owner-approved mandatory hybrid TLS policy. Gate 0 remains open; Gate 1 is blocked. See [CRYPTO_TRANSPORT_PROFILE.md](CRYPTO_TRANSPORT_PROFILE.md). |
| Product foundations | Inventory, groups, typed objects, Job-backed execution, audit, SQLite and PKI foundations are implemented to varying maturity. See P0/P1–P9. |
| Outstanding release gates | Debian 13/systemd/SELinux host qualification, #22 → #53, #173 transport cleanup, #107 CRL policy/host tests, Windows-native lifecycle, other Linux distributions and measured fleet capacity. |

The table is a status index, not a substitute for the active work queue or owning acceptance criteria.

## Change accounting — required on every increment

This backlog is the canonical active to-do list across the Server and Agent repositories. Keep it synchronized with code and GitHub as work proceeds.

1. Every implementation PR updates the quick read, its owning P-section and the current active work queue in the same change. For cross-repository work, update both repositories' handoff documentation and link the paired PRs.
2. Keep only unfinished acceptance criteria in the active queue. Once a feature is merged and its required tests pass, remove it from the active to-do list and record it in the concise implemented baseline/current checkpoint with the merge PR, commit and evidence level. Do not leave completed items labelled remaining or current.
3. A PR being open, draft, or CI-in-progress is not completion. State exactly what has passed, what is still running, and what evidence is still required. Merge-dependent items remain active until all paired changes are on main.
4. Distinguish CI evidence from disposable Debian 13/systemd/Proxmox and native Windows host qualification. Never move a host-qualification item to completed based on hosted CI alone.
5. Before ending each work increment, update the related GitHub issue with changed scope, PR/commit links, validation results, open gaps and the next concrete task. Update the regression inventory (#108) when a new regression boundary is added.
6. Keep docs/PROJECT_HANDOFF.md limited to current architecture boundaries, actual main/PR state and the next work order. The backlog owns the long-running to-do list; do not create competing TODO documents.

## Current execution checkpoint — 2026-12-15

P0-A remains first in the dependency order. Server PR #190 is draft/open; exact implementation and documentation-head CI evidence, remaining workstation/host gates and the current tested source SHA are recorded in the P0-A section below. #22 must pass before #53. PQC Gate 0 remains open and Gate 1 blocked. All other work must respect this ordering and the active queue.

## P0-A — Installer / first-install readiness (TOP PRIORITY; BLOCKS HOST QUALIFICATION)

**Status: source/CI-qualified implementation slice; not ready for operator handoff.** Server PR [#190](https://github.com/gitarman94/Euryphos/pull/190) remains draft/open. Tested Setup source candidate: `d36ca5f23c51598fe17c495600f05ac8f23b20f9`. Implementation/workflow head: `646a11f95613fd813a62a49f04cd1cad5f65fea8`. Current documentation head: `408c63435c823b1c0b091b70caf8fc1267c568d0`.

**Implemented and CI-qualified**
- Workstation Setup is a loopback-only HTTPS application; it administers the remote Server over hybrid/composite-only SSH. Agents do not use SSH.
- Clean-install planning, approval and the remote shell installer independently scan for Euryphos/NATS artifacts and service identities. Any partial footprint or unverifiable NSS lookup blocks clean installation. Only `getent` status 2 means an identity is absent.
- Dirty/uninspectable targets receive durable inspection-only journal state bound to the original SSH host, port, account and verified host-key fingerprint. Consumed plans are never replayed; only explicit read-only inspection can release a proven-clean target for a new reviewed plan.
- Installed-state recovery validates protected manifest/profile, release path and executable metadata, pinned NATS v2.15.3 archive/version/URL/digest, service identities/groups, systemd units, ownership/modes, Master health and SQLite integrity. Partial/ambiguous state remains blocked.
- The required Setup sequence is Master + local SQLite + NATS install; protected NATS config; fingerprint-confirmed NATS activation; fingerprint-confirmed Master mTLS activation; readiness; then first-administrator creation.
- Setup closes pending SSH material/sessions on graceful or unexpected server exit and removes its temporary public ML-DSA root PEM, reporting removal failures explicitly.
- Playwright 1.66.0 / Chrome for Testing 159.0.8154.59 verifies untrusted rejection, exact-root trust, rejection after trust removal and fresh-root behavior after Setup restart. The Chrome setup action is pinned to verified signed release commit `48ad923757ca74d66703209fe939badbdf80f2f4`.

**Validation evidence**
- Exact implementation-head Go tests/vet, installer/systemd/SELinux/RHEL checks, Linux packaging, Server/PKI/Setup builds and cross-compilation, browser lifecycle, OpenSSH 10.6p1 hybrid/composite interoperability and supply-chain checks passed in [#49509378580](https://github.com/gitarman94/Euryphos/actions/runs/49509378580).
- Paired pinned-NATS Server/Agent lifecycle passed in [#49509389524](https://github.com/gitarman94/Euryphos/actions/runs/49509389524).
- Documentation-only head `408c63435c823b1c0b091b70caf8fc1267c568d0` passed push Go validation [#49510480145](https://github.com/gitarman94/Euryphos/actions/runs/49510480145), PR Go validation [#49510484734](https://github.com/gitarman94/Euryphos/actions/runs/49510484734) and paired NATS [#49510484760](https://github.com/gitarman94/Euryphos/actions/runs/49510484760). These runs validate the docs revision; the earlier exact implementation-head run validates the source change. All are hosted/fixture evidence, not installed-host qualification.

**Still blocking operator handoff — dependency order**
1. Maintainer review/approval of the [DRAFT runbook](INSTALLER_OPERATOR_RUNBOOK.md).
2. Actual owner-workstation/profile browser trust import/removal and Setup restart/reconnect. Headless CI is not a substitute.
3. Only after those gates, one disposable full Debian 13 systemd VM/bare-metal target with SELinux Enforcing: clean install; NATS/Master mTLS activation and readiness; first-admin gate; external Agent WSS/TLS TCP 443; invalid bootstrap rejection; retry, rollback, Setup/SSH interruption, restart, reboot and recovery.
4. #22 full-system activation qualification precedes #53 Linux NATS-only Agent installer/enrollment qualification. Proxmox LXC, cloud variants and Windows remain separately qualified target classes.

**Do not authorize operator execution or claim production readiness from hosted CI.** The runbook remains DRAFT. Historical implementation detail and superseded candidate SHAs remain available in Git history and [issue #22](https://github.com/gitarman94/Euryphos/issues/22), [issue #53](https://github.com/gitarman94/Euryphos/issues/53) and PR #190; they are intentionally not repeated here.

## Active work queue — 2026-12-15

Use this as the short, ordered to-do list. Detailed acceptance criteria and subsystem requirements remain in their owning P-sections; closed issues and merged implementations are not active tasks.

1. **P0-A — installer / first-install readiness.** Server PR #190 is draft/open at workflow head `646a11f95613fd813a62a49f04cd1cad5f65fea8` (Setup source/test candidate `d36ca5f23c51598fe17c495600f05ac8f23b20f9`). Exact-head push Go validation, tests/vet, installer/systemd/SELinux/RHEL guards, Linux packaging, builds/cross-build, real Chrome/NSS browser trust lifecycle, OpenSSH 10.6p1 hybrid/composite interoperability and supply-chain checks passed in [#49509378580](https://github.com/gitarman94/Euryphos/actions/runs/49509378580); paired NATS Server/Agent lifecycle passed in [#49509389524](https://github.com/gitarman94/Euryphos/actions/runs/49509389524). Agent runtime remains unchanged and SSH-free. Next dependencies remain DRAFT runbook maintainer review, actual owner-workstation/profile restart/reconnect and trust removal, then disposable full Debian 13/systemd/SELinux-Enforcing installation, NATS/Master mTLS readiness, external Agent WSS/TCP 443, retry/rollback and reboot/interruption recovery. No owner-host action is authorized before runbook approval.
2. **P0.0 / PQC mandatory foundation — Server #183.** Gate 0 remains open and Gate 1 stays blocked. Continue the source/runtime/exception inventory. Defer host-based Gate 0 collector execution until P0-A provides a repeatable installed deployment. After P0-A, qualify installed hybrid/composite SSH peers and key migration/rollback; run hybrid TLS positive and downgrade-negative tests on the real NATS listeners; verify external Agent, public TCP 443, binary provenance, reboot/interrupted recovery and obtain #107 owner decisions. Follow #183; do not change live identity hierarchies or claim production readiness.
3. **#22 → #53: disposable Debian 13 qualification.** Once P0-A is met, use the same primary full Debian 13/systemd VM run to cover clean Setup install, Master/NATS activation/readiness, first-admin creation, installer retry, NATS-only enrollment, failure/rollback, Setup/SSH interruption and reboot/pre-start recovery. Merged PR #168 supplies injected-effect CI coverage but not host evidence. Proxmox LXC remains a separate compact-profile qualification and cannot substitute for the full-system result. Keep #22 open until the primary host evidence is recorded; #53 depends on it.
4. **P3.1.1e / Server #173: final Agent HTTPS compatibility retirement — RELEASE BLOCKER.** Owner direction is NATS 100% or nothing. Paired Server #175 / Agent #72 move Force Cancel, work receipts, progress/results, running-claim heartbeat and claim/tombstone resolution to authenticated NATS; Server #177 / Agent #74 move renewal staging to NATS; Server #178 / Agent #75 move activation/rollback/finalization to NATS with detached P-256 proof-of-possession; Server #180 / Agent #77 move signed CRL bootstrap and refresh to NATS. The CRL HTTPS endpoint/client are removed. Remaining work is remove Agent ServerURL/AgentAPIURL and unused HTTP request/client compatibility, retire Server device-mTLS listener/routes once shared handler dependencies are removed, align installer/config/README, then complete the final source audit. No Agent HTTPS primary or fallback is approved; browser/admin/Setup HTTPS stays unchanged.
5. **#107: CRL lifecycle policy and qualification.** Obtain owner decisions for stale-CRL freshness and already-established-session behavior, complete the Server/Agent TLS/NATS auth-consumer inventory, and qualify CRL replacement/distribution/restart/reboot/recovery on the disposable Debian 13 reference host.
6. **P0.4 lifecycle breadth.** Broaden typed Question evaluators and Console authoring/results; add further Action payloads only with approved parameters and per-operation safety policy. Policy language/evaluator/execution remains owner-deferred.
7. **#108 and release evidence.** Maintain the single cross-repository regression/readiness inventory. Complete native Windows installer/service/DPAPI qualification, other supported Linux distribution runtime qualification and repeatable fleet-load/failure baselines. Cross-compilation and hosted CI do not close host-level gates.


## P0 — Continuous source/spec audit and safe corrections (parallel workstream)

**Purpose:** Reconcile the Server and Agent repositories with current owner-approved requirements one subsystem at a time. Preserve sound tested foundations and correct specific mismatches with focused regression tests.

This is not a full-rewrite authorization and is no longer a hard gate in front of dependency-ready feature work. Keep the audit moving in small slices (one subsystem or boundary per change); do not block the NATS enrollment dependency chain on an exhaustive inventory of unrelated UI, installer or worker code.

### P0.0 — Mandatory PQC foundation (owner requirement; Server #183)

**Status: GATE 0 IN PROGRESS — initial source inventory recorded; Gate 0 is NOT closed.** Source/CI work can continue, but real-host Gate 0 execution is blocked until P0-A installer/operator readiness provides a repeatable installed deployment and instructions. The cross-repository findings and exact remaining closure items are in the [Server continuation handoff](PROJECT_HANDOFF.md#gate-0-initial-cross-repository-inventory-2026-12-11). PQC remains an immediate development prerequisite, not a future enhancement. Follow the ordered gates in [Server issue #183](https://github.com/gitarman94/Euryphos/issues/183).

- **Gate 0 — inventory/profile (IN PROGRESS; OPEN):** The canonical source/algorithm inventory and exception register are in [CRYPTO_TRANSPORT_PROFILE.md](CRYPTO_TRANSPORT_PROFILE.md). Owner policy requires TLS 1.3 with the assigned hybrid group on every Euryphos TLS leg, including inter-server/NATS links and private networks; no classical TLS fallback or downgrade is allowed. Current endpoint groups remain `SecP384r1MLKEM1024` on Agent↔NATS and Server↔NATS, and `X25519MLKEM768` on browser/admin and local Setup HTTPS. The local Setup HTTPS identity uses an ephemeral ML-DSA-44 root CA signing a separate ML-DSA-44 localhost leaf; only the public root PEM is written temporarily, and no ECDSA certificate fallback is allowed. The headless Chrome/NSS trust-lifecycle regression passes on Chrome 159.0.8154.59 and Playwright 1.66.0 at Server PR #190 head `646a11f95613fd813a62a49f04cd1cad5f65fea8`; owner-workstation/profile qualification remains open.
- **Gate 1 — transport baseline (blocked until Gate 0 closes):** after all Gate 0 owner, source/runtime, trust/exception and disposable-host acceptance criteria pass, prove negotiated hybrid ML-KEM TLS 1.3 on Agent-to-NATS WSS and every deployed Server/NATS leg. The current generated single-node broker has no cluster/leaf-node/gateway routes; any future broker or Server interconnection must use TLS 1.3 and an approved hybrid group even on private networks. Keep endpoint-specific groups: `SecP384r1MLKEM1024` on Agent↔NATS WSS and Server↔NATS TCP, and `X25519MLKEM768` on browser/admin and local Setup HTTPS. Capture actual negotiated TLS version/group and authenticated peer identity with secret-safe diagnostics; reject classical-only peers against the real pinned broker. Verify reconnect, broker restart/rotation and performance. A TLS handshake on Windows can be tested independently, but production certificate-authenticated Windows Agent sessions remain blocked until Gate 2 defines and implements PQ-ready device key storage and identity support; do not add a new ECDSA-only Windows identity path. Gate 1 must not be merged or deployed ahead of Gate 0 closure.
- **Gate 2 — signatures and identity:** implement/evaluate ML-DSA certificates and signatures for device/Server/recovery PKI, CRL, updates/packages and recovery artifacts; resolve NATS NKEY/JWT Ed25519 compatibility through a supported ecosystem design. This gate precedes expanding identity, PKI, recovery, trust and signing features.
- **Gate 3 — qualification:** complete end-to-end lifecycle, downgrade/replay/rollback, recovery, performance, supported-platform and applicable FIPS 140-3/government-profile evidence before production.
- No silent downgrade, automatic classical-only fallback, proprietary cryptography or unowned indefinite classical exception. Do not rotate existing live hierarchies until the corresponding proof and rollback are complete.
- Independent product work may continue only where it does not deepen classical-only assumptions. New cryptographic interfaces must be crypto-agile and align with the approved profile.

### P0.1 — Full source and specification audit
**Status: IN PROGRESS.** Initial repository/source map and major requirement mismatches are identified; the file-level audit and dependency/test matrix are not yet complete.
- Inventory every source package, executable, API route, database table/index, background worker, NATS integration, UI view, installer, test, build workflow and documentation file in both repositories.
- Cross-check each against the Owner Decision Register, Owner Working Agreement, Product Manual, this backlog and the latest owner discussions.
- Produce a file-level matrix: aligned/preserve, modify, replace, remove, missing, security concern, test gap, documentation mismatch.
- Record dependencies and migration/compatibility risks before changing persistent data or public contracts.

### P0.2 — Correct existing architecture and boundaries

**Implemented foundations:** HTTPS-only Server ingress; protected Master/NATS identity and controlled activation/recovery; restricted NATS enrollment; UUID-bound device certificates; outbound device-mTLS WSS and per-device ACLs; durable SQL outbox/encrypted Agent inbox; acceptance, Server-enforced TTL, results/progress and Force Cancel.

**Remaining:** NATS-only Agent transport migration (#173); full Debian 13 VM/bare-metal Setup and installer qualification (#22/#53); qualify public WSS only after Setup provisions DNS/SAN, trust and ingress; complete supported Windows and Linux distribution qualification. Durable acceptance, device presence and Policy snapshot synchronization are on both mains. The supported reference profile remains Master + local SQLite + local NATS.

### P0.3 — Plain Server-owned instruction TTL and durable acceptance

**Implemented:** durable claim acceptance; optional `jobs.delivery_ttl_seconds`; persisted Server-owned claim deadlines; Server-clock enforcement at first acceptance; encrypted Agent persistence; and idempotent retry after a lost acceptance acknowledgement. A first acceptance after the deadline is rejected. An acceptance already recorded before expiry remains valid after the deadline.

**P0.3.1 / #95 — COMPLETE:** deterministic TTL-boundary tests and paired pinned-NATS lost-acknowledgement, restart and replay qualification passed; #95 is closed.

**P0.3.2 / #96 — removed by owner decision:** do not add a separate ML-DSA-87 key, signer registry, signed TTL manifest, Agent trust snapshot or Setup signer lifecycle. Those mechanisms were unnecessary for a time-based TTL and have been removed from the implementation. No offline signer-age policy or Debian signer-host qualification is required. Instruction code-signing certificates remain a separate P0.4 requirement.

The Server remains authoritative for TTL. The Agent persists received work before requesting acceptance and clears an unaccepted local claim only after the Server returns `410 delivery_expired`. Force Cancel host/race qualification remains separate.

### P0.4 — Rework existing data model and operator interface

**Implemented foundations**
- First-class Instructions, Questions, Actions, Tasks, Policies, Deployments and Results; immutable object revisions and exact revision pins.
- Shared direct/group targeting with frozen target/provenance snapshots. Bounded inventory Questions, Task execution, read-only `inventory.refresh` / `patch.scan` Action Deployments, Deployment recovery inspection, Force Cancel and safe per-target retry reuse the existing Job/NATS execution lifecycle.
- Policy assignment plans and audited one-way assignment/withdrawal (schema v36); versioned per-device NATS snapshot sync/wake and encrypted Agent snapshot caching. Assignment targets are frozen; group changes apply to future plans, and active target changes require withdrawal plus a new plan. Policy definitions are not evaluated or enforced.
- Schema v38 adds an immutable per-device execution index/common Results API. PR #166 centralizes transactional Job/target/provenance/index materialization. `jobs/job_targets` remain the execution/status/result substrate; this is not yet an independent durable Results store.

**Still outstanding**
- Broaden typed Question/query evaluators and Console authoring/results.
- Add Action Deployment payloads and per-operation approval only after exact parameters and safety rules are owner-approved. `service.control` remains supported in Task steps but not yet as a general Action Deployment payload; `patch.install` remains blocked pending approval policy.
- Normalize typed authoring/revision-validation contracts across distinct objects; add later revisions/restoration and custom Action/package/signing workflows only after their contracts are approved.
- Policy language, evaluation, triggers, execution context, signing/trust, conflict handling and remediation remain owner-deferred. Do not activate or execute Policy definitions until those semantics are approved.

PR history/schema details are in GitHub; retain additive SQLite migrations and existing Job semantics during follow-on work.

### P0.5 — Correct PKI and certificate lifecycle defaults

**Implemented:** purpose-bound certificate validation, protected CA/key custody, Setup issuance and staged endpoint renewal. Endpoint leaves default to 365 days with a configurable 90-day renewal window; internal service leaf defaults remain separate.

**Implemented:** staged-key proof-of-possession activation, persisted 30-minute previous-identity overlap, Server rollback/finalize transitions, protected Agent key backups, local cutover, replacement-identity NATS reauthentication and interrupted-operation recovery. The Agent does not finalize until the replacement NATS session is ready.

**Server groundwork implemented:** an administrator-only, paginated `GET /api/v1/maintenance/retired-device-certificates` inventory exposes the previous public certificate chain and bound serial/fingerprint only for finalized rotations; staged and rolled-back rotations are excluded. The Maintenance Certificates view exposes the same read-only inventory. No CRL mutation occurs in the Server.

**Implemented in merged PR #128:** Setup consumes the separate short-lived read-only retired-device inventory capability, pages finalized rotation records, and creates a typed approval bound to the device UUID, rotation UUID and exact public chain digest. The root-only PKI helper independently verifies the exact certificate against the installed intermediate and Master SQLite rotation record, rejects current/rolled-back/changed identities, and appends the approved serial to the protected signed CRL. Setup verifies the newer CRL and supports interrupted/uncertain-result reconciliation. The Server application does not receive CA private-key access.

**Remaining:** obtain the CRL freshness and already-established-session policy decisions; complete the Server/Agent TLS/NATS client-auth consumer inventory; qualify CRL replacement, distribution, restart/reboot and Agent recovery on disposable Debian 13 (#107); complete Windows-native DPAPI key protection and mTLS qualification. Broker-side Master CRL authorization through the isolated NATS callout is implemented and CI-qualified by PR #136.

Staging must never replace or revoke the active endpoint identity. Keep endpoint, browser and internal-service certificate profiles separate.

### P0.6 — Correct enrollment, authorization, grouping and transport security

**Implemented foundations:** restricted NATS enrollment, UUID-bound device identity, outbound device-mTLS WSS/ACLs, mandatory HTTPS ingress, optional static/dynamic groups and shared direct/group resolution for generic Jobs. Installed-software inventory remains separate from OS patch management.

**Remaining:** Question/Task/Action planned targeting is on main, and the revision-pinned Policy assignment/one-way withdrawal lifecycle is implemented by Server PR #153; versioned per-device Policy snapshot sync is implemented by Server PR #155 and Agent PR #63. Policy language/evaluation/execution remains owner-deferred; active Policy assignment membership semantics are defined by the frozen-target contract (changes apply to future plans; existing targets change through withdrawal/new assignment). Focused operation-level authorization, cross-device credential denial and device merge/removal coverage are merged by PR #156; granular operator RBAC remains. AD/LDAP and Linux directory attributes have implementation coverage (Server PR #152 / Agent PR #62); Debian 13 NATS installer/Setup qualification (#22/#53), NATS-only Agent transport migration (#173), and public WSS after Setup trust/recovery qualification remain.

**Acceptance:** prove direct targeting without group membership, overlapping/empty groups, membership changes, RBAC denial, cross-device denial, installer bootstrap and disconnect/restart recovery.

### P0.7 — Documentation and sequencing — COMPLETE FOR THIS PASS

Active status and remaining work are kept here. Merged implementation and CI history stays in GitHub; current source boundaries and continuation notes stay in Project Handoff. Owner-approved requirements below remain normative and are not removed as completed work.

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
- **Check-in synchronization:** core device facts and queued results are reconciled on check-in. The versioned Policy snapshot contract (Server PR #155 / Agent PR #63) fetches the device's active, exact-revision assignment set over NATS, uses a SHA-256 digest for unchanged responses, validates before replacing the encrypted local snapshot, and never evaluates or executes definitions. Routine-cycle sync is implemented, and assignment/withdrawal changes now trigger an immediate device-scoped wake (Server PR #162 / Agent PR #67). Administrator Questions/queries are typed one-time instructions on the shared Job/NATS execution path, not a separate request contract. Do not activate or execute Policies until the owner approves the language, evaluator, triggers and execution-context semantics.
- **Policy triggers and context:** policies have service-start and/or system-event triggers, may skip service-start execution, and can run as the Agent service identity or logged-in user. Exact context selection and event catalogue remain open.
- **Local storage:** encrypted local SQLite holds Agent execution state. The current PendingJob journal uses AES-256-GCM; Unix key files are owner-only and Windows key material uses DPAPI. Extending this protection and schema to policy, result and collected/exchanged data remains open.

**Important:** the backlog still contains implementation and qualification work for much of this scope. Owner approval of a requirement must never be reported as implementation, test completion or production qualification.

- **Component-independent deployment (DEC-087):** Master, SQL database and NATS are independently deployable roles. Any supported combination of co-location and separation is valid; all three may run together, each may run separately, or two may share a host while the third is remote. The deployment environment determines placement. This is one product architecture, not separate small/enterprise editions. The current embedded SQLite implementation remains local-only; remote SQL requires a supported client/server backend and is not yet implemented. An external SNI-aware L4 load balancer is optional and can distribute new Agent TLS connections across a NATS pool using TLS passthrough.

## Authority and product workflow

Owner decisions and unresolved questions are recorded once in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md). Do not duplicate the decision register here.

The operator workflow is install, secure, connect, manage and maintain:
- **Setup:** install, repair and upgrade the supported deployment.
- **Maintenance:** accounts, certificates, service health, settings, database operations, backups and audit.
- **Main Console:** fleet inventory, groups, Questions, Actions, Tasks, Policies, Deployments and Results.
- Browser, administrator API and Setup use HTTPS. Agent management uses outbound NATS over WSS/TLS on TCP 443; private broker links use NATS/TLS.
- No plaintext fallback or second manual approval after valid authorized enrollment.

## Milestone operating model

- Deliver one small, independently verifiable outcome per PR; avoid unrelated refactoring and file-by-file fragmentation.
- Keep production changes, focused success/failure tests, required CI and necessary documentation together.
- Separate automated/CI evidence from disposable-host qualification. Never substitute mocks or CI builds for real-host evidence.
- Record unavailable environments or owner decisions explicitly. Continue dependency-ready work without claiming the missing qualification.
- Validate the final PR head, fix failures, then update the backlog and Project Handoff with current status, evidence and the next dependency-ready task.
- Distinguish implemented, tested, CI-passed, host-qualified and production-ready.
- Preserve project constraints: Go-first, SQLite, Debian 13 Proxmox reference deployment, separate Agent repository, no required Docker Compose/PostgreSQL, no unapproved live/destructive changes and explicit recovery.

## Implemented baseline — concise reference

Server and Agent main branches already contain the following foundations; do not recreate them:
- HTTPS-only Server UI/API/Setup ingress; PKI identities, protected key storage and staged certificate operations.
- Hardened NATS service, restricted bootstrap, outbound device-certificate WSS, per-device ACLs and pinned-broker tests.
- Fleet inventory/history, static/dynamic groups, administrator/session safeguards, audit and Maintenance.
- SQL outbox, encrypted Agent inbox/journal, durable acceptance, Server-enforced TTL, results/progress/leases and Force Cancel.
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

Current source-level boundaries and code navigation are maintained in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md) to avoid duplicating the live architecture summary here.

## P1 — Separate Setup, Maintenance and fleet management

### P1.2 Additional topology and deployment-profile support
- Current executable profile: one Master with embedded SQLite and co-located NATS. Controlled broker/Master-mTLS activation is required before a deployment is Ready; dedicated remote SQL/NATS placement is not yet supported and must not be advertised as selectable in Setup.
- Keep Custom and all unimplemented component-placement choices disabled. Enable a choice only after its installer, runtime integration, certificate/trust handling, health checks, update path and rollback behavior are implemented and tested together.
- With local NATS runtime already implemented, add dedicated remote broker placement and a supported external database backend only after their identities, trust, installers, health checks and recovery paths exist.
- Complete multi-node validation for DNS, package-repository and inter-node connectivity, resource capacity, certificate trust and component/version compatibility before any host is mutated.
- Do not silently SSH to remote hosts, copy their private keys or provision them without a separately approved remote-host workflow.
- Acceptance: every selectable deployment profile and component placement has an end-to-end installation, verification and rollback test; unsupported combinations remain disabled or are rejected before mutation.

### P1.4 Main Server → Maintenance

**Remaining:** constrained host service controls with authorization/rollback; scheduled database maintenance, retention and archive/offload; automated restore drills; stronger tamper-evident/off-host audit; and the certificate/CRL qualification gates tracked under P0.5/#107.

**Acceptance:** Maintenance APIs are authorized and CSRF-protected as appropriate; backup/restore preserves integrity and a recovery copy; host recovery does not rely on an unauthenticated browser reset; Setup actions require the single-use handoff and verified SSH host key.

### P1.5 Manifest-driven reconfiguration and update orchestration

**Remaining:** disposable Debian 13 product-update/rollback/backup-restore/reboot/uninstall drill; publish and consume an approved tagged release; complete RHEL-family/SELinux host qualification; add multi-node orchestration only after each role has a tested installer, identity, health, upgrade, rollback and recovery contract.

**Guardrails:** no OS package upgrade or host reboot as part of an Euryphos app update; use verified SSH host keys; keep private credentials out of manifests/journals; reject unsupported platforms/topologies before mutation.

## P2 — Certificate and service trust infrastructure

The P1.6 implementation sequence advances this platform-independent PKI/TLS workstream. Certificate purposes and validation rules must not depend on Debian paths, APT packages or a particular service manager.

### P1.6.1 Purpose-bound X.509 identity validation — IMPLEMENTED

Purpose-specific validation covers browser HTTPS, internal service and endpoint/device identities. Keep identity validation independent of OS paths and service-manager behavior.

### P1.6.2–P1.6.4 — CA custody, Setup issuance and runtime trust

**Implemented:** offline-root/online-intermediate custody, host-generated service keys, protected role-separated storage, Setup issuance/import, staged certificate operations, NATS identities and controlled service activation/recovery.

**Invariants:** private keys stay on destination hosts; the offline root never resides on the Master; the Server process cannot read CA signing keys; mismatched existing identity material is never overwritten; replacement requires explicit approval and health-checked activation.

**Remaining qualification:** Debian 13 filesystem/service ownership, SELinux/RHEL enforcement, interrupted writes, root/intermediate backup recovery, real listener handshakes, endpoint rotation recovery/cutover/rollback on real hosts and CRL policy/host qualification.

## P1.7 — Cross-distribution Linux server deployment

**Implemented:** Debian APT and RHEL-family DNF/RPM packaging, OS support gating, signed artifact/provenance checks and SELinux policy packaging.

**Remaining:** qualify Debian 13 install/upgrade/rollback/backup-restore/reboot/recovery/uninstall; qualify RHEL 9 with enforcing SELinux; then qualify RHEL 10, Rocky 9/10 and AlmaLinux 9/10 separately. Record exact image, architecture, policy version and AVC evidence. Never use permissive mode or broad host upgrades to pass.

## P3 — Modular server deployment and persistent messaging

### P3.1 Internal NATS messaging and broker placement

- **Implemented:** NATS service/packaging, protected Master identity, auth-callout, restricted bootstrap, device mTLS/ACLs, outbox/inbox and live Agent messaging.
- **Remaining:** public WSS/DNS/SAN and external routing; Debian 13 installer/Setup qualification (#22/#53); migrate remaining certificate control paths to NATS; later broker placement and cluster lifecycle. Job claim acquisition (#160/#65), execution-start acknowledgement (#159/#64), durable acceptance (#61/#158), inventory upload/history (#161/#66) and assignment/withdrawal Policy wake (#162/#67) are merged on both mains. Device presence and Policy snapshot sync are already NATS-based.
- SQLite remains the current durable business source of truth. Broker delivery is not proof of receipt or completion; Agents remain outbound-only with unique revocable identities.
- **Messaging maturity gap:** current implemented work delivery uses a Server SQL outbox with Core NATS and the Agent encrypted local journal. The approved target assigns transient events to Core NATS, durable instruction/acknowledgement/result streams to JetStream, and immutable package content to JetStream Object Store. JetStream business consumers/streams and Object Store package delivery are not implemented; do not describe the current Core NATS path as completing that target. Preserve SQL transaction authority and Agent crash/restart recovery while designing and qualifying the JetStream path.
- Agent edge transport is WSS/TLS on TCP 443; private links use NATS/TLS. Complete trust, health, upgrade, rollback and recovery before enabling remote broker placement.

### P3.1.1 — Agent bootstrap, device certificates, NATS push and check-in

**Implemented on both main branches:** restricted NATS bootstrap/enrollment; Server-assigned device UUID/certificates; outbound device-mTLS WSS and per-device ACLs; device presence; inventory upload/history; claim acquisition, durable acceptance and execution-start acknowledgement; work receipts, progress/results/lease heartbeats, Force Cancel and claim/tombstone reconciliation; staged renewal and activation/rollback/finalization; signed CRL bootstrap/refresh. These use authenticated per-device NATS with encrypted Agent persistence and no Agent HTTPS fallback. The HTTPS enrollment and CRL endpoints/clients, plus migrated Force Cancel/claim-resolution routes, are removed.

**Remaining under #173:** remove legacy Agent `ServerURL`/`AgentAPIURL`, unused HTTP request/client compatibility and installer/config remnants; retire the Server device-mTLS listener/routes only after proving no shared handler callers remain; complete paired source/route-absence audit.

**Delivery architecture:** SQLite and the Agent encrypted journal remain durable state authorities; current work notifications use the SQL outbox and Core NATS. The approved target is Core NATS for transient events, JetStream for durable instruction/acknowledgement/result streams, and JetStream Object Store for immutable chunked package content. JetStream business streams/consumers and Object Store package delivery are not implemented; do not claim the target durability model is complete.

**Topology:** supported Setup remains Master + local SQLite + local NATS. Remote SQL/broker placement, clustering, multi-NATS, HA and distributed recovery require complete installer, identity, health, upgrade, rollback and recovery lifecycles before enablement.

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

**Approved model:** one install path for manual, Configuration Manager and non-domain deployment; reusable bootstrap credential is bootstrap-only; Server allocates the UUID; Agent creates its private key locally; normal traffic uses a unique device certificate and per-device NATS permissions. Hardware serial is an attribute, not the cryptographic identity.

**Remaining:** Debian 13 installer/Setup qualification (#22/#53); broker-side rejection of a copied Master auth-callout certificate; complete TLS/NATS revocation-consumer inventory; CRL freshness/session policy and host qualification (#107); Windows DPAPI key protection/mTLS and platform qualification. Staged renewal and proof-of-possession activation/rollback are implemented; never replace the active identity during staging. macOS remains deferred.

### P5.2 Encrypted local SQLite state
- Implement the owner-required local encrypted SQLite database file(s) for Agent policy tables/state and persisted data collected from or exchanged with the Server.
- **Implemented increment:** Agent PR #63 persists the latest validated opaque per-device Policy assignment snapshot in the existing encrypted SQLite journal. The full normalized policy/evaluation tables, Question/query answer state, command/task output, inventory changes, acknowledgements, pending transmissions and durable results remain to be implemented.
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
- **Partial:** NATS device-presence check-in and routine Policy snapshot fetch are implemented. The check-in fetches the requesting device's active, exact-revision Policy assignment snapshot (Server PR #155 / Agent PR #63). Certificate-renewal status, device-originated fact-change events, default facts and queued result reconciliation remain separate NATS contracts/work. Administrator Questions/queries use the shared typed instruction/Job lifecycle, not a separate request transport.
- Assignment/withdrawal NATS wake notifications are merged in Server PR #162 / Agent PR #67 and passed live pinned-NATS qualification. The wake only triggers the authoritative snapshot request/reply; it does not evaluate or enforce Policies. Administrator Questions/queries must execute as typed one-time instructions through the common Job/NATS lifecycle; urgent device-originated events use their own typed NATS event contracts. Periodic snapshot reconciliation remains the fallback for Policy assignment state.
- **Partial:** Agent validates the Policy sync envelope, device/message correlation, assignment/revision identities, bounded JSON object definitions and SHA-256 digest, then stores the opaque full snapshot in the encrypted journal. No policy language validation, signature trust, transactional activation, evaluation or execution is implemented; those require owner-approved semantics.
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

**Status: COMPLETE; Server issue #54 closed by PR #156.**

- Devices remain fleet records regardless of group membership. Groups are optional targeting collections, never enrollment/authorization boundaries; direct targeting remains supported.
- Static membership is explicit. Dynamic groups use 1–20 rules over allowlisted inventory/directory fields with case-insensitive `eq`, `ne`, `contains`, `starts_with`, `ends_with`; rules combine with `all` or `any`. Empty/NULL fields never match, including `ne`.
- Jobs, supported Question/Task/Action Deployments and Policy assignment plans share direct/group resolution and immutable, deduplicated target/provenance snapshots. Active Policy assignments do not change when group membership changes; use audited withdrawal and a newly resolved plan.
- Policy snapshots synchronize over NATS and are cached encrypted on Agent; this does not evaluate or execute Policy definitions.
- Deployment recovery is read-only and never auto-replays/re-resolves targets. Only the existing exact-claim, known-stopped safe retry may reopen one target/Task step; other outcomes require manual review.
- Policy language/evaluation, broader Question authoring/evaluators and later recovery operations remain separate P0.4 work. Group membership never grants RBAC or expands an Agent's device-scoped identity.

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
- Qualify the Server first on a full Debian 13 systemd VM/bare-metal host; qualify Proxmox LXC separately as an optional compact profile. Qualify each Windows/Linux Agent distribution release and architecture separately. macOS remains deferred.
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
- **Unified instruction execution (owner clarification, 2026-12-10):** every one-time UI-originated endpoint request—whether a Question/query, Action or Task step—must be represented as a typed, revision-pinned, device-scoped instruction and use one execution lifecycle. Product objects remain distinct authoring types: Question collects/evaluates information; Action performs an operation; Task orchestrates ordered Questions/Actions; Policy is a persistent desired-state definition. Deployments pin object revisions and frozen targets; Results capture outputs. The shared lifecycle covers authorization, targeting, delivery/TTL, durable acceptance/start, progress, results, cancellation, audit, retry and recovery. The Agent maps validated action/type identifiers and parameters to registered code handlers; do not accept arbitrary UI-supplied executable code or create a separate information-request transport. Policy assignment/snapshot synchronization remains persistent configuration sync; policy-generated work must use the same instruction lifecycle once Policy semantics are approved.
- **Implementation status:** Merged Server PR #165 (`83a47b52`, schema v38) adds the immutable per-device execution registry and shared admin Results API across generic Instructions, direct Questions, Action/Question Deployments, Task steps and legacy direct Job invocations classified as Action instructions. Merged Server PR #166 (`ddae9aa1`) centralizes transactional Job/target/provenance/execution-index materialization across those paths while retaining typed links, Question answer capture, Task progression, audit and NATS outbox at caller-owned sites. Exact-head PR Go/vet/package/build/supply-chain and live pinned-NATS checks passed (#48632824381, #48632813890, #48632824356). Historical dispatches are backfilled without creating Jobs or NATS messages, and device-merge reporting preserves original plus canonical device identity. Current status/results remain Job-backed. The next step is typed authoring/revision-validation normalization, broader Question evaluators and independent durable Results, not another request protocol.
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
- Manage instruction code-signing certificates in Server Settings > Certificates and persist their public verification material on Agents for offline instruction verification. Each uploaded developer certificate is additive; multiple certificates may remain trusted concurrently. Trust each certificate only within its NotBefore/NotAfter interval. Distribute new certificates promptly to connected Agents without replacing older certificates; explicit revocation overrides validity after an authenticated update. An offline Agent may use a cached certificate only until its own NotAfter.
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

## P0 — Certificate Recovery Safe Mode (owner-approved requirement; implementation pending)

**Objective:** revoke normal authority immediately when a device certificate is expired or confirmed revoked, while preserving a secure, restricted path for legitimate enrolled devices to recover without onsite reinstallation or permanent orphaning.

### Required behavior

1. The Agent detects certificate expiry, confirmed revocation, or a trust/revocation-status condition that prevents normal authentication and enters a persistent, fail-closed Safe Mode.
2. Normal management authority is disabled: no normal Policy delivery/evaluation, Instructions/Jobs, arbitrary scripts or shell, general-purpose command execution, ordinary device NATS subjects, or cross-device access.
3. The Agent may connect only to a dedicated, narrowly scoped recovery service/subject set. Recovery authentication must be independent of the failed/revoked device certificate (for example, a protected device recovery key or hardware-backed identity); do not assume TPM availability across the supported platform matrix.
4. Recovery permits authenticated device/recovery identity and health reporting, certificate/client diagnostics, replacement certificate delivery, protected persistence, proof-of-possession and a fixed allowlist of recovery actions. Every operation is Server-authorized, bounded, replay-resistant and audited.
5. The Server exposes Safe Mode as a first-class device state, including reason (expired, confirmed revoked, stale/unknown revocation status, invalid identity, recovery/client fault), certificate serial/fingerprint/issuer, Agent version/health, last check-in and certificate update, attempts, last error, automatic remediation status and administrator action required.
6. A revoked certificate is never reinstated. Normal mode resumes only after a valid replacement identity is installed and proven, the Server validates it, and a new normal authenticated session is established.
7. Recovery must not be a general-purpose remote shell or policy/job bypass. Full OS/root compromise is outside the guarantee of Agent-local enforcement; the Server must not grant the failed identity normal authority.
8. Offline duration alone must not orphan an Agent. Do not impose a blanket 24-hour Agent-side cache cutoff. Keep CRL freshness policy, signed nextUpdate, Server local maximum age, and recovery eligibility distinct. CRL retrieval/validation failure is not equivalent to confirmed revocation.

### Implementation sequence

- **A. Protocol and threat model:** define independent recovery credential provisioning, storage/protection per OS, rotation/revocation, bootstrap/recovery subject permissions, replay protection, device-merge/re-enrollment behavior and rate limits. Document fallback when hardware-backed identity is unavailable.
- **B. Server authorization:** add dedicated recovery NATS account/subjects or equivalent isolated endpoint; accept only versioned typed recovery messages; bind credential to canonical device identity; enforce disabled/quarantined device status; authorize fixed operation identifiers and certificate issuance. No ordinary NATS permissions during recovery.
- **C. Agent state machine:** persistent Normal → Safe Mode → Recovery Pending → Certificate Installed/Proof Verified → Normal transitions; fail closed on ambiguous outcomes; prevent normal policy/job handlers from running while Safe Mode is active; journal/retry recovery messages safely.
- **D. Certificate lifecycle:** integrate with existing staged renewal/activation/rollback/finalization and signed CRL distribution. Ensure revoked credentials cannot activate or roll back into normal trust. Define safe handling of server certificate rotation and recovery trust-anchor replacement.
- **E. Fleet visibility/remediation:** expose reason, identity, version, health, last contact, recovery attempts/results, automated remediation and manual intervention flags in device APIs/Console; support filtering and targeting Safe Mode devices.
- **F. Verification:** cross-repository unit, integration and adversarial tests for expired/revoked/stale/unknown states; existing-session termination; recovery authentication independence; prohibited normal commands/policies; certificate issuance and proof-of-possession; replay, duplicate, race, restart and offline-week scenarios; disabled device rejection; credential theft/compromise boundaries; audit completeness; Linux and Windows protected storage/service behavior.

**Dependencies / owner decisions still open:** exact recovery credential and hardware-backed fallback; credential rotation/revocation and emergency recovery; permitted fixed recovery action catalog; whether safe-mode reporting is permitted under stale CRL while Server trust is otherwise unavailable; server-side freshness policy and session termination semantics under #107. These are design gates before implementation of the security-sensitive protocol. The owner has approved the Safe Mode behavior and recovery objective, not these mechanism-level choices. No blanket 24-hour Agent cutoff is approved.

## P0 — Government-grade cryptographic architecture and PQC readiness

**Status: mandatory blueprint; design and implementation not yet complete.** This work is a release/security qualification gate, not a claim that Euryphos is FIPS validated or government authorized.

1. Produce a formal threat model and cryptographic architecture covering normal device PKI, recovery PKI, broker/Server identities, code/package signing, data-at-rest encryption, administrator authentication, Protective Mode and Safe Mode. Include normal intermediate compromise, recovery CA/root compromise, Server/broker compromise, endpoint root compromise, malicious insiders, offline endpoints, supply-chain attacks and quantum threat scenarios.
2. Preserve unique Agent-generated device keys and per-device certificates. Design a separate recovery trust hierarchy independent of the normal issuing intermediate and compromise domain. Specify offline trust-anchor custody, HSM/module validation requirements, dual control/quorum, key ceremonies, issuance constraints, rotation, revocation, emergency replacement, out-of-band trust distribution and recovery if the recovery hierarchy is compromised.
3. Establish NIST/FIPS-aligned algorithm profiles: FIPS 203 ML-KEM for PQ key establishment; FIPS 204 ML-DSA and FIPS 205 SLH-DSA for PQ signatures where supported and appropriate; current NIST key-management/TLS/algorithm-transition guidance; explicit security strengths and deprecation schedule. Add a separate CNSA 2.0 profile only for deployments requiring it.
4. Design crypto-agile hybrid migration for TLS/NATS, PKI, signing, update, enrollment, renewal, CRL, recovery and stored data. Prevent downgrade; no silent classical fallback when PQ is mandatory. Validate protocol and certificate ecosystem support rather than assuming algorithm standardization equals protocol support.
5. Build a complete cryptographic asset inventory and versioned algorithm policy; identify quantum-vulnerable key establishment and long-lived sensitive data. Track migration owners, deadlines, compatibility, evidence and exceptions.
6. Specify FIPS 140-3 validated module boundaries and exact validation evidence where the selected profile requires them. CA keys must remain outside the ordinary Server process. Separate key roles and enforce least privilege, dual control, auditable ceremonies and lifecycle management.
7. Map applicable controls to a deployment-specific NIST SP 800-53 baseline/agency overlay. Define control-to-test-to-evidence requirements. Do not claim FIPS module validation, FedRAMP authorization, NIST 800-53 compliance or CNSA 2.0 compliance from algorithm selection or CI alone.
8. Add acceptance gates: independent cryptographic review; protocol downgrade/interoperability tests; PQ/hybrid negotiation; certificate issuance/renewal/revocation/session tests; normal and recovery hierarchy compromise drills; key storage tests across Windows/Linux and hardware/software paths; signed update anti-rollback; disaster recovery; external assessment and deployment-specific evidence package.

**Acceptance:** architecture and threat model reviewed; current standards register recorded; crypto inventory complete; normal/recovery trust domains and compromise recovery documented; selected compliance profile identified; algorithm negotiation/downgrade behavior tested; platform/module validation evidence captured; no unsupported compliance claim in product documentation.

## P0 — Device Protective Mode

Implement a separate administrator-directed state for lost, stolen or compromised endpoints. It is not Certificate Recovery Safe Mode and must not be triggered merely by certificate expiry/revocation. Design restricted, network-containment and full-lockdown levels; allow only explicitly configured Euryphos endpoints where network containment is enabled; persist containment across restart/reboot; require separately authorized release; audit actor, reason, scope and result. Preserve a restricted recovery channel by default unless an authorized operator explicitly disables it. OS firewall, user-session and firmware/BIOS controls are platform-qualified capabilities, not universal guarantees; define safe rollback and recovery before enabling them.

## P0 — PQC-first implementation gate (owner decision)

PQC is the default architectural target for all new Euryphos cryptographic capabilities. Do not defer PQC to a later modernization phase. Implement standardized FIPS 203 ML-KEM for key establishment and FIPS 204 ML-DSA / FIPS 205 SLH-DSA signatures where the actual protocol, certificate ecosystem, implementation and platform support them. Design all TLS/NATS, device/recovery PKI, enrollment, renewal, revocation, signing, updates and data-key interfaces for PQC from the outset.

Classical RSA/ECC use is an explicit, time-bounded compatibility exception only. Every exception must identify the dependency, risk owner, compensating controls and retirement milestone. No silent downgrade or classical-only fallback. Use standards-based hybrid key establishment only as a downgrade-resistant migration bridge. PQ signature deployment blockers must be tracked individually; do not claim support merely because an algorithm exists as a standard.

Acceptance requires supported-platform interoperability, protocol downgrade rejection, key/certificate lifecycle and emergency rotation tests, signed update verification, measured performance, validated cryptographic module evidence where required, and a complete exception register. The release profile must separately identify NIST/FIPS requirements and CNSA 2.0 requirements where applicable. PQC-first does not itself establish FIPS validation or government authorization.



## Owner-approved MITM / enterprise TLS inspection requirements — 2026-12-11

**Security objective:** Protect Euryphos communications against unauthorized interception, impersonation, certificate substitution, downgrade and covert TLS termination, while allowing a deliberately authorized enterprise inspection deployment only through an explicit, constrained and auditable policy. PQC hybrid key exchange is required but is not, by itself, MITM protection; strict peer identity and trust validation are mandatory.

### Default behavior: reject unapproved interception
- Agent and Server must authenticate the intended Euryphos peer using the configured Euryphos trust policy, validate certificate chain, validity, revocation status and expected service identity/SAN, and enforce the endpoint's approved TLS 1.3 hybrid ML-KEM profile.
- Do not silently inherit every operating-system/browser enterprise root CA as authority to impersonate Euryphos NATS or Server endpoints. Define a dedicated, controlled Euryphos trust policy for managed communications; document any platform trust integration explicitly.
- Browser HTTPS caveat: the user's browser/OS may trust an enterprise inspection CA; Server-side TLS cannot prevent that local trust decision from enabling browser TLS interception. A managed-browser trust control or another explicit browser-side identity mechanism is separately required for a strict no-inspection guarantee. Agent-to-NATS uses a dedicated CA bundle and exact broker identity validation.
- A certificate issued by an otherwise trusted corporate CA must not automatically authorize TLS inspection of Euryphos traffic. Unknown, substituted, wrong-name, expired, revoked or unapproved certificates must fail closed.
- No classical-only negotiation, downgrade, unapproved TLS termination or fallback transport is permitted.

### Explicit enterprise inspection mode (optional; disabled by default)
- Provide a future, policy-controlled way for an organization to authorize a specific TLS inspection deployment for legitimate compliance/security monitoring. This is an explicit trust exception, not a general weakening of certificate validation.
- Authorization must require administrator-controlled enrollment/approval of the inspection CA or proxy identity, scoped to named endpoints and devices/groups, with policy version, owner, reason, activation/expiry, revocation and audit records.
- The Agent must expose the active inspection state and peer identity in diagnostics/audit so inspection cannot be covert or mistaken for direct Euryphos TLS.
- Any inspection proxy that terminates TLS creates two independent TLS sessions. Both legs must use TLS 1.3 and the approved hybrid PQC profile; the proxy must validate the real upstream Euryphos identity and must not downgrade either leg. The proxy becomes a trusted plaintext exposure point.
- Agent device authentication must not be weakened or silently converted to unauthenticated proxy trust. The design must explicitly preserve/bind device identity across the inspected connection, including the NATS WSS client-certificate/mTLS behavior, before this mode can be supported.
- If the enterprise proxy cannot meet these requirements, Euryphos must fail closed or require an explicitly approved alternative deployment; it must not silently accept interception.
- Inspection mode must be independently disableable and immediately revocable. Removing/revoking the inspection authorization must restore direct Euryphos peer validation and reject the proxy certificate.
- Record exactly which data becomes visible to the proxy. Transport TLS inspection exposes message plaintext on that inspected leg; it does not provide end-to-end confidentiality from the proxy.

### Required Gate 0 / Gate 1 work
1. Inventory current Agent, Server and Setup trust-store behavior, custom roots, system-root use, certificate pinning/identity checks, mTLS client-certificate handling and all TLS termination points.
2. Define the default direct-connection trust model and test that an enterprise CA not explicitly enrolled for Euryphos cannot impersonate NATS or Server.
3. Add negative tests for wrong SAN/hostname, untrusted CA, substituted certificate, expired/revoked certificate, classical-only TLS, hybrid downgrade and unexpected TLS terminator.
4. Specify the optional enterprise inspection policy and identity-preservation architecture; do not implement it until the security model and mTLS implications are reviewed.
5. If inspection mode is implemented, test both TLS legs for negotiated hybrid group, upstream identity validation, device identity binding, scope enforcement, audit visibility, expiry/revocation and fail-closed behavior.
6. Document that PQC protects hybrid key establishment against relevant cryptanalytic threats, while authenticated TLS trust and endpoint identity checks protect against MITM. A fully compromised trusted endpoint, trust anchor or explicitly authorized inspection proxy remains inside the trust boundary.

**Ordering:** Add trust-store and MITM inventory to Gate 0 now. Gate 0 cannot close until the default trust model and interception threat tests are specified. Enterprise inspection support is a separate design/implementation item and must not delay direct PQC transport proof; it remains disabled by default until qualified.


## 2026-12-12 direct-ingress implementation review

The Server/Agent direct-WSS PR pair is merged: Server #188 and Agent #82. Final PR-head validation passed. The source code closed the Setup-to-runtime binding gaps identified during review; deployed host qualification remains separate:

1. Master HTTPS Setup now requires an explicit local IPv4:port. The value is part of the immutable plan digest and durable Setup journal, is validated against the target's assigned IPv4 interfaces and exact TCP listener table, and is passed to the installer.
2. Master HTTPS and optional Agent mTLS listeners use the preferred TCP4 network. Master HTTPS IPv6, hostname, wildcard and incomplete bind addresses are rejected for this release.
3. The installer verifies that the chosen IPv4 is assigned locally and that the required `iproute2` tools are present; `iproute2` is now an explicit APT/DNF prerequisite.
4. Post-install health probes connect to the selected management IPv4 while preserving HTTPS server-name and certificate validation.
5. Setup's undefined `port80`/`port8080` renderer references were removed. APT and DNF plan steps are now package-manager-specific.
6. Pinned NATS integration now exercises direct WSS on a real non-loopback interface at an ephemeral port, asserts the live hybrid TLS 1.3 group and rejects a classical-only TLS client. This is broker-level integration evidence but not privileged TCP 443, systemd, SELinux or external network qualification.

Do not treat the merged source or hosted CI as Gate 0 closure. Recheck the final default-branch workflows and complete the actual disposable Debian 13/systemd/enforcing-SELinux and public-network qualification before closing Gate 0. The direct ingress currently supports one selected ingress IP per NATS process only. Multiple NICs/address distribution, multiple independent NATS systems, multi-node topology and topology-aware Setup orchestration remain tracked by issue #171. The disposable Debian 13/systemd/SELinux enforcing host qualification and real external TCP 443 reachability are still mandatory and cannot be claimed from CI.

Other open system work remains independently release-blocking: NATS-only Agent HTTP path retirement (#173), restricted enrollment (#53), explicit CRL freshness/active-session policy and full consumer qualification (#107), Recovery Mode (#182), full-system installation/activation qualification (#22) and the cross-repository regression/readiness inventory (#108). PQC identity/signature modernization and the complete exception register remain Gate 2 work; the current transport increment must not be represented as post-quantum device identity or signing.


## 2026-12-12 merged direct-ingress code increment and open blockers

Merged:
- Server direct-ingress/Setup TCP4 contract: PR #188, merge `1874b617c05d8fcc53f8146e2d03a436711932c0`.
- Agent installer TCP 443 requirement: PR #82, merge `021c74bec888893cb231abb7e1a3bcb69a75bc17`.

Final PR-head validation:
- Server Go/packaging/static policy/supply-chain run #48974186021 passed.
- Server live pinned-NATS integration run #48974186033 passed.
- Agent Go/platform/installer/Windows/supply-chain run #48973395123 passed.

Post-merge main checks, latest observed at update time:
- Server Go run #48974605935 in progress; supply-chain job passed.
- Server live NATS integration #48974605947 passed.
- Agent Go run #48974621869 in progress; Windows process-tree and supply-chain jobs passed.
Recheck these post-merge runs before declaring both default branches green.

The following remain release or design blockers and are not completed by the direct-ingress merge or the Setup SSH source increment:
1. **#171 scale-out:** the current code supports one ingress IPv4 per NATS process and one supported single-node profile. Multi-NIC/address distribution, multiple NATS systems, multiple Masters, shared transactional data, NATS cluster/JetStream/Object Store, topology-aware Setup and distributed recovery are not implemented. Keep unsupported profiles disabled.
2. **#173 NATS-only cleanup:** Agent production call-sites no longer appear to use the legacy `Client.request` method, but its compatibility config (`ServerURL`, `AgentAPIURL`), HTTP clients, device-mTLS transport, and associated obsolete test fixtures remain in source. Server's optional Agent device-mTLS listener/routes remain. Perform an explicit paired retirement and route-absence/source-audit increment; do not abruptly remove handlers still shared by NATS transactional logic.
3. **#53 restricted enrollment:** the NATS bootstrap design is implemented, but full first-install, retry, failed credential, interruption/recovery, package and Windows qualification remain.
4. **#107 CRL lifecycle:** owner decisions are still required for acceptable CRL staleness/refresh cadence and established-session revocation behavior. Complete all TLS consumer inventory and disposable Debian 13/systemd qualification.
5. **#182 Recovery Mode:** independent recovery identity, restricted allowlist/session, recovery-specific fleet state, remediation workflows and audit visibility remain unimplemented.
6. **#22 full-system setup:** perform the primary full Debian 13 VM/bare-metal install, ordered broker/Master activation, failure injection, rollback, reboot and interrupted-activation qualification. Proxmox LXC/cloud checks are separate.
7. **#108 regression readiness:** keep exact source/test/CI/host evidence and distinguish unit, CI, live broker, systemd/SELinux host, Windows-native and load/failure levels.
8. **#183 PQC:** hybrid ML-KEM TLS key establishment is required and now exercised against the pinned broker, but device/service cert and CRL signatures remain ECDSA, NATS NKEY/JWT signatures remain Ed25519, and the optional enterprise TLS inspection trust model is not implemented. Complete the classical exception register and MITM/trust policy. Do not claim PQ identity or signature migration.
9. **At-rest data protection:** Server SQLite currently uses restrictive filesystem permissions/WAL but not SQLCipher/application-level database encryption; document and decide host/volume/backup encryption policy before security-sensitive customer use.

Gate 0 remains open. Do not begin Gate 1 or claim production readiness until the P0.0 Gate 0 acceptance in issue #183 is supported by actual disposable Debian 13 enforcing-SELinux host evidence and external reachability tests.


## 2026-12-12 OpenSSH PQC interoperability investigation

- Server PR #190 qualifies Setup SSH against checksum-pinned OpenSSH 10.6p1, with hybrid `mlkem768x25519-sha256` KEX and composite `ssh-mldsa44-ed25519` host/user signatures only. It remains a draft PR and is not a production-target qualification or a classical SSH exception.
- The hosted effective-daemon configuration check initially failed because OpenSSH prints mixed-case directive names; case-insensitive parsing now verifies exact singleton KEX, host-signature and user-signature allowlists. A separate attempt reached authentication but used an invalid runner OS account. The harness now provisions a unique disposable account with a random password hash, keeps password authentication disabled, installs the generated composite key in the account's owned `.ssh/authorized_keys`, and removes the account during cleanup.
- This corrected harness passed against upstream OpenSSH 10.6p1 at Server PR head `ce15c8870bd07e114f515bc3de9c317f8c090cbc`: Go validation, OpenSSH interoperability and supply-chain checks passed in run [#49002617991](https://github.com/gitarman94/Euryphos/actions/runs/49002617991); pinned-NATS Agent/certificate integration passed in [#49002623805](https://github.com/gitarman94/Euryphos/actions/runs/49002623805). Effective policy was exactly `mlkem768x25519-sha256` for KEX and `ssh-mldsa44-ed25519` for both host and user signatures. The Go Setup client completed a `true` command using public-key-only authentication. This is the first successful upstream interoperability proof for the Setup SSH client.
- Evidence-enhanced commit `017d4c16a12b6313226883200778ad9fc79b9be4` passed exact-head Go validation, supply-chain, and the OpenSSH interoperability job in [run #49003163739](https://github.com/gitarman94/Euryphos/actions/runs/49003163739); pinned-NATS Agent/certificate integration passed in [run #49003168575](https://github.com/gitarman94/Euryphos/actions/runs/49003168575). Retained OpenSSH output records KEX `mlkem768x25519-sha256`, host signature `ssh-mldsa44-ed25519`, both directions using `aes128-gcm@openssh.com`, empty MAC fields because the negotiated cipher is AEAD, and successful public-key authentication using composite signature `ssh-mldsa44-ed25519` followed by the authenticated `true` command. The script diagnostics now use correct newline escaping.
- Next, qualify actual supported target installations: Debian 13 stable OpenSSH 10.0p1 is insufficient; verify a supported OpenSSH 10.6+ build (for example, the documented trixie-backports 10.6p2 package), perform explicit host/user composite-key migration and rollback, and test installed client/server peers. Setup must never replace the target daemon or keys automatically.
- Require retained evidence for negotiated KEX, composite host signature, composite public-key user signature, both ciphers/MACs, and classical-only KEX/host/user peers failing closed. If the Go SSH library cannot meet the required profile on any supported peer, record a hard blocker; do not silently fall back.
- Gate 0 remains open. This upstream test does not qualify Debian 13/systemd/SELinux/TCP 443, and does not close the full crypto inventory, runtime/provider reconciliation or owner approval requirements.

## 2026-12-14 P0-A installer clean-target preflight hardening

**Finding:** The interrupted-install recovery scanner enumerated partial Euryphos/NATS state, but the ordinary clean-install planning route relied on the smaller connection-time complete-install marker. The approved install path also did not repeat the full scanner immediately before approval. A host containing only NATS data/configuration, service identities, or another partial Euryphos artifact could therefore evade the earlier marker; a footprint created after plan review could also escape the planning-time check.

**Implemented on Server PR #190 (branch pqc-gate0-implementation):**
- createPlan now performs the full read-only initial-install artifact inventory before downloading/pinning installer content or creating a plan. Any Euryphos/NATS path, unit, or service identity blocks the clean-install path; inspection failure also blocks planning.
- install repeats the full inventory after the target resource/network preflight and immediately before persisting approval or starting remote changes. A dirty or uninspectable target consumes the reviewed plan, persists needs_inspection / requires_inspection, and routes the operator to the existing exact-host-key read-only recovery inspection. No installer transfer/execution occurs.
- The journal quarantine verifies operation kind, planned state and exact plan digest before mutation. It clears the in-memory plan even if persistence fails, and reports failure closed.
- Added regressions for a partial NATS data directory at plan creation, a new partial footprint after plan review, and malformed scan output. Tests assert no replacement plan, durable inspection blocking, and no installer transfer.

Code commits: 26b9edf9d91f256de81d1e38a76562b293975d32 (journal quarantine helper), b3af254fe53becf67ea843e90b0e01aaa9adb840 (plan and pre-execution scans), 0229ecbc4d704d0e68158ad1d7851fa089b30869 (regressions), and 51ef53369da871b9b685b0fc1f06ab27191aabad (Go formatting). The operator runbook pins the source candidate and remains DRAFT.

**Validation status:** The source implementation is committed to the active PR branch. Exact-head Go validation and paired pinned-NATS integration must pass before this increment is called CI-validated; the current exact-head results are recorded on PR #190. These tests do not provide workstation/browser qualification or a disposable Debian 13/systemd/SELinux host result.

**Cross-repository check:** Agent main remains at 5bfc2f04dc22c61801b1e12381e0eb70fa3a7bae; its Go validation #49002542964 passed. Agent PR #84 is documentation-only at 4db4e8b5086b5529c5f435c9c75a65dbe63beaa, with push #49341086475 and PR #49341106072 passed. Agent runtime remains SSH-free; no Agent runtime code, credentials or trust material were changed by this Server installer increment.

**Still blocking P0-A / Gate 0:** Maintainer review of the DRAFT runbook; manual workstation Setup browser ML-DSA root/leaf trust, TLS 1.3 hybrid handshake, trust removal and process restart/reconnect qualification; and a disposable full Debian 13 systemd VM/bare-metal install with SELinux enforcing, NATS/Master mTLS readiness, first-admin gate, external Agent WSS/TCP 443, interruption and reboot/recovery. #22 full-system activation qualification remains before #53 enrollment qualification. Gate 0 remains open; Gate 1 remains blocked. Do not authorize operator execution or claim production readiness from hosted CI.

### Follow-up: durable plan-creation inspection recovery

The plan-creation gate now has a complete operator recovery path. If no prior reviewed plan exists, Setup records a dedicated initial_install_inspection journal operation with the exact target and verified SSH fingerprint, and without invented plan/source/installer hashes. The Recent Setup operations UI exposes the existing read-only Inspect first-install outcome action for this record. If a reviewed plan for the same in-memory target exists, Setup consumes and quarantines that existing plan rather than adding a duplicate inspection record. A partial read-only result remains blocked; a clean result persists inspected_clean and releases the target for a new plan. The new journal kind is validated and survives restart.

Additional source/test commits: 5472274f2f5856c309e9bf577c5f0fda805e429b (inspection-only operation model), 91439d83514ed45c888289119cd90f91183c00d2 (journal validation), a64090b6fec91779ab48e35427a4f4691c87dc2f (plan scan persistence and response), 1f2ee16a1088157d6a02a4a337db8f1008aab1f7 and 9d6a2e27656ac26aa6d02dc84b4fa73dc3292684 (UI recovery rendering), 69a53c2a9054cf63ebf8bd1a24252e8f8f1c6610 (recoverability regressions), 82e00d42b650dac577e6d98b304547c1489dbf2e (quarantine a superseded same-target plan), 56a73c975f2327a0ebd8654efb44a0f1fec1726f (new and superseded-plan tests), 4892dbaddf154c0735a5a8c055ca5a57b0ea0a8d (formatting), and 3dc2c95d007a8a4695b75c94788ee07de1d1768c (journal restart-persistence regression). The runbook now pins that Setup source candidate.

Exact-head CI for final source candidate 3dc2c95d007a8a4695b75c94788ee07de1d1768c must pass before reporting the increment as CI-validated. No workstation browser/restart qualification or disposable Debian 13/systemd/SELinux host evidence has been produced. The operator runbook remains DRAFT; no operator execution is authorized.

### Final UI recovery visibility and consumed-plan behavior

The Setup browser client refreshes the durable operation list after plan-generation and approval failures. The API preserves structured HTTP status and response data. When the server marks a plan inspection-required, the client clears and disables the stale approval control; the operation history exposes the exact-target read-only recovery action. The second-scan failure response identifies the consumed operation ID and inspection requirement. Regression assertions cover both response fields and UI wiring.

Additional code/test commits: 4c1b7fa6d8961d1a41b6a106582697339b9764e1 (structured second-scan response), 4666e337a0d8d46fc81440495d66b1ba0e4d4f15 (UI structured error and refresh handling), 3fa226fff12183f8af26b6d406ec87ae55b70cc1 (second-scan metadata regressions), and 0b887f51e0838fc535e6949eaaf9aca9c92713ee (UI contract regression assertions). The operator runbook pins this final Setup source candidate.

Exact-head CI for final source candidate 0b887f51e0838fc535e6949eaaf9aca9c92713ee must complete before declaring the final increment validated. The prior branch state had successful Go tests/vet and NATS integration, but that validation preceded this UI refresh increment and must not be substituted. The operator runbook remains DRAFT; workstation/browser qualification and disposable Debian 13/systemd/SELinux host acceptance remain outstanding.

### Final journal lifecycle edge case

Inspection-only operations can represent a previously verified installation that is later interrupted by Setup restart. A subsequent read-only scan may find that the installation has been removed and classify the host as clean. The journal validator now preserves the historical InstalledAt timestamp in that inspected_clean state while clearing the inspection gate; it no longer treats the historical timestamp as unresolved current state. Regression covers installed → interrupted-on-restart → inspected_clean → journal reload.

Final code/test commits: e6940737441089bfa40923bb43dfd04d646b5f18 (journal lifecycle validation) and b61f45231b943356af3867b647fa2d64ad88f36c (restart regression). Final Setup source candidate pinned in the runbook: b61f45231b943356af3867b647fa2d64ad88f36c. Exact-head Go validation and pinned-NATS integration for this candidate are still required before calling the full increment CI-validated.

### Final recovery state reset

When read-only inspection proves the target has no Euryphos footprint, Setup now clears stale in-memory installed/admin-created state, deployment identity, operation ID, plan and the target's existing-installation marker as well as clearing the journal inspection gate. This prevents a removed deployment from remaining visible as installed within the same Setup process. Regression covers this state reset.

Final code/test commits: fb7c82decb64e9f78bc7f89832dc0fb0bfb9b59d (clean-inspection state reset) and e29529281f789421edfcb941a8c201808090ff8c plus 4d56f45493c27df50be747d165a8a9fc14172643 (regression and required test import). Final Setup source candidate pinned in the runbook: 4d56f45493c27df50be747d165a8a9fc14172643. Exact-head tests/vet, packaging, hybrid OpenSSH and pinned-NATS workflows must complete before the source increment is treated as validated.

### 2026-12-14 independent shell first-install guard and mode validation

**Finding:** Setup's full scan and approval-time rescan are necessary but not sufficient when an operator or automation invokes the downloaded remote scripts/install.sh directly. Before this change, the shell entrypoint trusted Setup and could create Euryphos/NATS identities and protected directories on a partially provisioned host.

**Implemented on Server PR #190:**
- Added scripts/first-install-guard.sh as a pinned/bootstrap deployment helper and source dependency.
- The guard checks all corresponding Setup artifact paths: /opt/euryphos and active binaries/NATS runtime; /etc/euryphos and NATS configuration; /var/lib/euryphos, deployment manifest and /var/lib/nats; systemd service units and enablement links under /etc and /usr/lib; and Euryphos/NATS passwd and group identities.
- The shell installer runs the read-only inventory before OS prerequisite/package changes and repeats it immediately before creating Euryphos/NATS service identities or protected application paths. It fails closed if getent is absent or the identity database returns an error other than the documented missing-key result.
- The entrypoint validates caller-facing modes before helper downloads or host probes. Unknown modes and direct upgrade are rejected. The only route to internal upgrade is reinstall --preserve-data; reinstall --purge removes the prior state and then enters guarded clean-install mode. Upgrade/preserve-data behavior is not blocked by the first-install guard.
- Added scripts/test-first-install-guard.sh and Go-validation workflow wiring. Isolated tests accept a clean temporary root and reject every inventoried partial path (including dangling symlinks), all four service identities, and identity-database failures. Static assertions verify both guard invocations bracket prerequisite installation and service identity creation, and validate the mode contract.

Source commits: 2d9ac8516e068390e628920e8ab782b76bae7390 (guard, script, CI integration), 99462ce07a9078ac63b33b741e85f483425853d9 (fix shell variable expansion), 572893144f1bd0f3c67fcf16e082e7d1514c62e1 (guard all non-upgrade install-sequence paths), 3a86f563e02861f5f9e30910cbde77b2a1c1e6fe (mode/guard regressions) and 4124fd8396a60404f264430ea4f4cbc573673d4f (reject unknown and direct upgrade modes). The operator runbook pins 4124fd8396a60404f264430ea4f4cbc573673d4f.

**Validation:** On the immediately preceding Server candidate 99462ce07a9078ac63b33b741e85f483425853d9, exact-head Go validation, Linux packaging/build/cross-compilation, OpenSSH 10.6p1 hybrid/composite interoperability, supply-chain checks and pinned-NATS Agent/certificate lifecycle integration passed (Server runs #49380354704, #49380341787 and #49380354603 respectively). That is not validation of the later mode-hardening commits. Exact-head PR workflows for 4124fd8396a60404f264430ea4f4cbc573673d4f are in progress; require a successful current-head result before calling this increment CI-validated.

**Remaining blockers:** DRAFT runbook maintainer review; manual Setup workstation browser root/leaf trust, TLS 1.3 hybrid handshake, trust removal and process restart/reconnect qualification; and disposable Debian 13 systemd/SELinux-enforcing end-to-end installation, NATS/Master mTLS readiness, first-admin gate, external Agent WSS/TCP 443, interruption and reboot/recovery. P0-A and Gate 0 remain open; #22 remains before #53; Gate 1 remains blocked. Hosted CI is not host qualification; no operator execution is authorized.

### Exact-head mode-validation test correction

The first exact-head Go workflow on source candidate 4124fd8396a60404f264430ea4f4cbc573673d4f failed in the new shell-guard test's static message assertion: the installer diagnostic begins with uppercase “Reinstall”, while the test expected lowercase. The functional fixture checks before that assertion passed, but the workflow is correctly recorded as failed. Commit 4fe52c10b7dce2972b5ccb3f14dee55521326910 corrects the case-sensitive expected string. Exact-head Go, package/build, OpenSSH 10.6p1, supply-chain and pinned-NATS workflows must pass on this updated candidate before marking the increment validated.

