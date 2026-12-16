# Euryphos — Implementation Backlog

**Purpose:** Consolidated inventory of work required to deliver Euryphos. This backlog is both the long-range work inventory and the source of truth for selecting the next dependency-ready milestone. Execution follows the milestone operating model below.

**Status date:** 2026-12-16
**Server repository:** `gitarman94/Euryphos`
**Agent repository:** `gitarman94/Euryphos-Agent`

## Quick read

| Area | Current state |
|---|---|
| Product maturity | Early development; not production-ready. |
| Supported deployment | Master + local SQLite + co-located NATS. NATS is mandatory. Remote SQL/broker placement and HA are not supported by Setup yet. |
| Agent control plane | Authenticated per-device NATS/WSS/TLS on TCP 443; no Agent HTTPS fallback. Paired lifecycle/CRL control paths are NATS-based. |
| First-install | PR #192 current head `0452e9b8a83681f8183bc6a092667e67fd4334ec`: exact-head CI pending. Setup's strict NATS receipt contract now validates WSS mTLS; the pre-existing test fixture was updated. Setup PKI integration uses Setup CA and service CSR/issuance endpoints; only first CRL is helper-seeded due the open Maintenance-audit bootstrap dependency. NATS/Master helper-kill recovery tests added but not yet CI-qualified. |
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

## Current execution checkpoint — 2026-12-16

The immediate priority remains the functional single-node Master + local SQLite + co-located NATS installer in Server PR #192. Current head is `d7f4d9be729bc7ab15e569c36255c35bb16c58cb`; exact-head CI has not yet completed. The Debian 13 marker parsing itself was already fixed in this branch family and now has parser-to-classifier regression coverage plus a live Setup assertion for `debian` / `13` / `apt`. The initial Setup-over-SSH failure was malformed `/api/plan` JSON in the harness, corrected with jq. The next observed live failure was Setup rejecting the helper's `websocket_authentication` NATS receipt field; Setup now strictly validates mutual TLS for broker and WebSocket auth, with handler regressions. The existing first-install test fixture was updated for the required field after Go CI caught the stale fake receipt. The Setup-over-SSH fixture exercises offline root creation, target-held intermediate CSR, offline signing/install, and NATS/Master/auth service certificate CSR/issuance via Setup. A first-install-only CRL bootstrap is now implemented in the existing verified SSH install-intermediate operation: it creates CRL #1 with no revoked entries only when that operation installs previously absent CA material, returns signed metadata plus the exact-file SHA-256, and refuses stale/invalid replacement. Setup validates the receipt, independently fetches protected PKI inventory over the pinned SSH connection, compares issuer/number/count/expiry and exact-file SHA-256, then records verified success in the durable local initial-install journal. The normal /api/pki/ensure-crl route and all existing-deployment refresh/revocation still require central Main Server Maintenance audit. The direct root-helper test shortcut has been removed; Setup now independently checks the protected inventory metadata and exact file digest. Exact-head tests and full Setup-over-SSH CI remain pending. NATS/Master process-kill interruption tests now exercise durable journal retention and systemd restart/pre-start recovery; these tests are not CI-qualified yet and are not a real reboot. SSH loss during installation and full VM/bare-metal SELinux-Enforcing/reboot qualification remain open under #22; PQC Gate 0 remains open and Gate 1 blocked.

## P0-A — Functional Server installer prototype (TOP IMPLEMENTATION PRIORITY)

**Active implementation PR:** [#192](https://github.com/gitarman94/Euryphos/pull/192), stacked on Setup/PQC PR [#190](https://github.com/gitarman94/Euryphos/pull/190). PRs remain draft/open. Current Server PR #192 head is `0452e9b8a83681f8183bc6a092667e67fd4334ec`; exact-head validation is pending. Setup's Debian 13 status assertions, jq-built plan request, strict NATS broker/WSS mTLS receipt validation, Setup-driven CA and service issuance flow, and NATS/Master helper-kill interruption cases are implemented. Do not treat these as accepted until exact-head Go, security and full Setup-over-SSH CI pass. The clean-install initial CRL sequencing fix is implemented on the active branch but awaits Go tests and exact-head Setup-over-SSH CI; SSH loss during install and actual VM reboot/SELinux-Enforcing host qualification remain open.

### Fixed scope

One supported Linux host running Master, local embedded SQLite and mandatory co-located NATS. Remote SQL, separated/multiple brokers, HA, multi-node orchestration, Windows and external Agent enrollment are outside this prototype.

### Existing implementation and regression coverage

- Workstation Setup is a temporary loopback HTTPS application and manages the remote Server over verified SSH. Agents do not use SSH.
- Clean-target inventory is checked at plan, approval and installer execution. Partial/unverifiable footprints fail closed. Recovery is inspection-only, bound to the exact SSH host/port/account/fingerprint; consumed plans are not replayed.
- Scanner/live-inspection protocols reject malformed, ambiguous, oversized or truncated output and enforce bounded SSH exchange deadlines. Uncertain state cannot authorize mutation.
- Intended install sequence: Master + local SQLite + NATS runtime; protected NATS configuration; fingerprint-confirmed NATS activation; fingerprint-confirmed Master mTLS activation; readiness; first-administrator creation.
- Real activation path: the NATS and Master intentional systemd starts retain durable activation journals, so pre-start hooks now consume short-lived single-use `/run` permits bound to the exact journal; Master permits also bind the actual protected enabled environment. Reboot/interruption clears `/run`, so recovery restores or blocks the prior safe state. Setup uses a temporary `nats-auth` responder only while checking broker/ Master health before the permanent Master responder is running; the temporary JWT has only the health-probe pub/sub subject, exact Master leaf/current-CRL validation, and its in-memory signing/XKey material is wiped on close. The permanent Master ACL is unchanged. The current `acb551c` source/test head passed exact-head PR validation and live NATS integration, including NATS lost-receipt retry before Master messaging is enabled and Master activation replay rejection without duplicate responder or service restart. The production Debian 13/systemd container integration also passed on this head; it exercises the base installer and production PKI-helper activation sequence directly, not Setup's full SSH orchestration. Latest source `b20d963` adds build-time exact-source pinning for qualification Setup builds; exact-head validation is pending.
- The Server now enforces the first-admin prerequisite at the API boundary: bootstrap accepts only loopback or a source IP assigned to this Master, and independently requires live Master/NATS mTLS readiness. Setup's request to the configured management IP is treated as same-host; a non-ready request is audited and returns 503 without creating a user. Regression tests cover remote denial, assigned-IP acceptance and pre-readiness no-side-effects.
- The production `scripts/install.sh install` base stage is exercised on Debian 13 + systemd in CI. It verifies release identity, Master service activation, SQLite integrity, NATS v2.15.3 staged/disabled, service identity separation, protected permissions, HTTPS health and no first-admin before mTLS. This is container-level evidence, not issue #22 host acceptance.
- Installer completion output distinguishes the Master HTTPS Management Console from Agent NATS WSS/TLS, removes misleading Agent API/Setup API URLs and Master-certificate Agent trust instructions, and states that a clean install is not Ready before Setup's NATS/Master mTLS activation. The production output function is exercised by the shell regression suite.
- Setup's first-install deadline covers SSH upload, installer execution, health checks and protected manifest verification; cancellation closes SSH and durably marks uncertain work `needs_inspection`. A blocked-upload regression covers cancellation. Before execution, the target verifies the staged installer SHA-256 against the reviewed plan; an altered-transfer regression proves mismatch rejection and inspection gating.
- Installer operations share a host-wide non-blocking mutex at /run/euryphos-installer.lock. Unsafe paths, special files, symlinks and hard links are rejected; ownership/mode are enforced; synchronous children retain the lock if the parent shell is interrupted.
- Public action/argument validation precedes root validation, package bootstrap, lock creation, helper download and host probing. Regressions cover invalid invocation and install/reinstall/uninstall/restore dispatch.
- CI covers Go tests/vet, Linux packaging, NATS mTLS/authorization, systemd/SELinux fixtures, Setup browser trust, OpenSSH hybrid/composite interoperability, supply-chain checks and seven minimal Debian/RHEL-family images.

### Required implementation — continue now

1. Trace the actual public install action through Setup, scripts/install.sh and every invoked helper. Record each incomplete or missing stage; function presence and mocked tests are not proof.
2. Complete immutable source/binary acquisition and provenance: pinned versions, checksum/signature/attestation verification and fail-closed handling of changed/missing inputs.
3. Complete host provisioning: OS dependencies, service users/groups, directory ownership/modes, PKI, NATS binary/configuration/service, Master binary/configuration, local SQLite, systemd and SELinux.
4. Complete ordered activation: NATS fingerprint confirmation and mTLS readiness first; Master mTLS activation/readiness second; first administrator only after both are healthy.
5. Make retries and failure recovery safe: staged/atomic writes, durable transaction state, rollback to verified prior state, bounded diagnostics and no silent adoption of partial installs.
6. A new `scripts/test-setup-first-install-over-ssh.sh` now drives the real Setup executable through its authenticated HTTPS API into an actual OpenSSH server in a fresh Debian 13/systemd CI target. The CI build injects the same full source SHA into Setup with `-X main.setupInstallerSourceCommit`; Setup's reviewed plan must return that commit and an installer SHA-256 matching an independent download before approval. The test explicitly approves the SSH host fingerprint, asserts the negotiated hybrid KEX and composite host/user signatures, runs Setup's transfer/installer/health/manifest flow, then drives production Setup NATS configuration, wrong-fingerprint rejection, failed-NATS-start recovery, lost NATS response reconciliation, wrong Master fingerprints, Master rollback failure with a retained journal, systemd pre-start recovery, lost Master response reconciliation, readiness and first-admin gating. The test-only seeder currently provisions the offline root/intermediate chain, NATS/Master/NATS-auth leaf identities and initial CRL directly on the disposable target. Setup's production NATS configuration, activation and recovery handlers are exercised, but Setup's own CA/CSR/certificate issuance workflow is not yet exercised. The existing `/api/pki/ensure-crl` path requires a Main Server Maintenance handoff; because first-admin creation is correctly gated on NATS mTLS readiness, bootstrap CRL initialization has a sequencing dependency that remains open. Resolve this without weakening existing-deployment CRL audit requirements. Exact-head CI for this new job is pending; no pass is claimed yet. This privileged container is not the full-system Debian 13/SELinux-Enforcing host gate. The new test does not yet inject a mid-install SSH disconnect, kill the PKI process during activation, or perform a real VM reboot with a pending journal. Those remain required before #22 can pass. Existing Setup regressions still cover install deadline/cancellation, SSH closure, durable `needs_inspection` and target-side installer SHA-256 verification.
7. Complete issue #22 native full-system qualification: record exact source hashes, package/binary digests, service state, SQLite integrity, negotiated TLS identity/group, exposed listeners, first-admin gate, activation failure/rollback, interruption and reboot/recovery. Do not transfer container CI evidence to the host gate.

**Coding continues now.** Independent review, owner-workstation browser trust import/removal and Setup restart/reconnect, and native-host acceptance are later review/authorization/qualification gates; they must not pause source implementation or automated testing.

### Post-implementation gates

- Qualify first install, upgrade, preserve-data reinstall, purge reinstall, backup/restore and uninstall on supported disposable Debian/RHEL-family hosts.
- Obtain independent review/approval of the DRAFT operator runbook.
- Complete owner-workstation browser trust lifecycle and Setup restart/reconnect.
- Complete Server [#22](https://github.com/gitarman94/Euryphos/issues/22) on full Debian 13/systemd/SELinux-Enforcing before Agent [#53](https://github.com/gitarman94/Euryphos/issues/53).
- Keep PQC Gate 0 open until source/runtime/provider, workstation and host evidence is accepted; Gate 1 remains blocked.

### Separate Agent supply-chain finding

Agent PR [#86](https://github.com/gitarman94/Euryphos-Agent/pull/86) remains draft/open because the strict DEC-086 scanner-tool license gate denies 11 scanner-only dependencies (ten MPL-2.0, one BSD-2-Clause-Views). No policy exception or ignore is approved. This does not supersede or block Server installer implementation.


## Active work queue — 2026-12-16

1. **P0-A — functional Server installer, PR #192.** Current head `0452e9b8a83681f8183bc6a092667e67fd4334ec` includes the Setup plan JSON fix, Debian 13 live identification assertion, strict WSS mTLS receipt validation, Setup-driven CA/service issuance, first-install receipt fixture repair, and NATS/Master PKI helper-kill interruption tests. Exact-head validation and full Setup-over-SSH test are pending. Next dependency: make exact-head Setup flow pass through NATS/Master PKI activation/readiness/first admin, then close the clean-install CRL audit sequence and SSH-loss-during-install test. Actual VM/bare-metal reboot and SELinux-Enforcing acceptance stay open under #22.

## P0 — Continuous source/spec audit and safe corrections (parallel workstream)

**Purpose:** Reconcile the Server and Agent repositories with current owner-approved requirements one subsystem at a time. Preserve sound tested foundations and correct specific mismatches with focused regression tests.

This is not a full-rewrite authorization and is no longer a hard gate in front of dependency-ready feature work. Keep the audit moving in small slices (one subsystem or boundary per change); do not block the NATS enrollment dependency chain on an exhaustive inventory of unrelated UI, installer or worker code.

### P0.0 — Mandatory PQC foundation (owner requirement; Server #183)

**Status: Gate 0 OPEN; Gate 1 BLOCKED.** P0-A installer readiness must provide a repeatable, maintainer-approved installed deployment before real-host Gate 0 qualification. The [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md) is authoritative for exact endpoint groups, source/runtime inventory, trust/MITM requirements, exception dispositions and closure evidence.

- **Gate 0:** reconcile every TLS/SSH/identity consumer, trust store, provider/runtime and classical dependency; enforce TLS 1.3 with the assigned hybrid group on every TLS leg, including private networks; reject downgrade/classical fallback. The Setup local browser root/leaf uses ephemeral ML-DSA-44; its headless Chrome/NSS trust lifecycle is CI-tested, but owner-workstation qualification remains open.
- **Gate 1 (blocked):** prove negotiated hybrid TLS 1.3 and downgrade rejection on the installed NATS WSS and all deployed Server/NATS legs; capture version/group/peer identity; qualify reconnect, restart, rotation and performance. Future cluster/route/leaf/gateway links require an approved hybrid group.
- **Gate 2:** modernize device/service/recovery PKI, CRL, update/package signatures and NATS NKEY/JWT identity signatures through supported standards/ecosystem designs. Do not migrate live key/certificate formats before interoperability and rollback are proven.
- **Gate 3:** complete lifecycle, recovery, platform, performance and deployment-specific assurance evidence before production claims.

No proprietary cryptography, silent downgrade, automatic classical fallback or indefinite unowned exception. Algorithm availability and CI do not establish FIPS 140-3 validation, CNSA 2.0 compliance or government authorization. See Server [issue #183](https://github.com/gitarman94/Euryphos/issues/183).

### P0.1 — Full source and specification audit
**Status: IN PROGRESS.** Initial repository/source map and major requirement mismatches are identified; the file-level audit and dependency/test matrix are not yet complete.
- Inventory every source package, executable, API route, database table/index, background worker, NATS integration, UI view, installer, test, build workflow and documentation file in both repositories.
- Cross-check each against the Owner Decision Register, Owner Working Agreement, Product Manual, this backlog and the latest owner discussions.
- Produce a file-level matrix: aligned/preserve, modify, replace, remove, missing, security concern, test gap, documentation mismatch.
- Record dependencies and migration/compatibility risks before changing persistent data or public contracts.

**FOSS collector evaluation disposition (#137):** prototype gopsutil first as an optional Go library for common CPU, memory, storage, network and uptime metrics; keep native collectors for SMBIOS/serial, BIOS/chassis, battery, directory/OU, installed software, services and fields with strict platform/freshness semantics. osquery offers broader SQL inventory but adds a separate daemon/extension runtime, packaging/resource burden and Apache/GPL dual-license review; do not make it a production dependency without field parity and measured cost. Fleet is a reference product, not an embedded control plane. step-ca is not a drop-in for the current enforced CRL lifecycle. Salt is a poor fit for the Go/NATS architecture. No collector/runtime dependency is approved by this evaluation; preserve native fallback and run a bounded prototype/measurements before a go/no-go decision.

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

## Owner-confirmed product requirements — 2026-12-03

These requirements define the intended product; they do not describe capabilities already implemented. Owner-approved scope and unresolved decisions are maintained in this backlog's Owner decisions, Deferred requirements and open issue sections.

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

This backlog is the canonical requirements and owner-decision register. The Project Handoff is a short operational snapshot; do not duplicate detailed decisions there.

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

Server's pinned Syft SPDX/CycloneDX generation, Grant FOSS license enforcement and govulncheck checks passed exact-head CI. Agent's historical green main-branch license scan is invalid: its Grant artifact reported zero packages. Agent PR #86 corrected inventory collection and exact module/version coverage; its product and govulncheck dependency reports pass, but 11 Syft/Grant scanner-tool dependencies remain denied by the unchanged strict Agent DEC-086 allow-list. Treat the Agent scanner-license gate as OPEN until an owner disposition or compliant scanner/toolchain resolves those findings; do not describe both repositories' license gates as complete. Keep tool/dependency evidence current and review signed provenance against actual tagged release artifacts. Do not install scanners on managed endpoints or send private inventory to third-party scanners.

Server and Agent main branches already contain the following foundations; do not recreate them:
- HTTPS-only Server UI/API/Setup ingress; PKI identities, protected key storage and staged certificate operations.
- Hardened NATS service, restricted bootstrap, outbound device-certificate WSS, per-device ACLs and pinned-broker tests.
- Fleet inventory/history, static/dynamic groups, administrator/session safeguards, audit and Maintenance.
- SQL outbox, encrypted Agent inbox/journal, durable acceptance, Server-enforced TTL, results/progress/leases and Force Cancel.
- Linux packaging and patch-management foundations; Windows/Linux Agent inventory and service foundations.
- Server FOSS SBOM/license/vulnerability checks pass CI; Agent inventory coverage is corrected but its scanner-tool license policy remains blocked on 11 disallowed transitive packages (Agent PR #86).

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

This is the canonical compact register of unresolved choices. Approved requirements are distinguished from decisions still needed; see the detailed owner-approved requirement sections below.

| Topic | Current decision / unresolved item |
|---|---|
| Instruction signing | Approved: additive developer certificates; verify within NotBefore/NotAfter; distribute new public trust material promptly; explicit authenticated revocation overrides validity; cached trust expires at certificate NotAfter. Still open: signing-key custody, issuance approval, rotation/recovery and full offline update semantics. |
| Delivery TTL | Server-clock enforcement and optional `jobs.delivery_ttl_seconds` are implemented. Owner requirement gives a configurable 5-minute–10-day range; the default and any per-object defaults/retention relationship remain unresolved. |
| Bootstrap credential (DEC-071) | Bootstrap-only shared credential is approved. Scope, maximum reuse, rotation/overlap, abuse controls, rate limits and quotas still require explicit owner disposition. |
| CRL lifecycle (#107) | Still needed: maximum accepted CRL age/refresh policy and behavior for already-established sessions after revocation or CRL change. |
| Policy engine | Language/runtime, triggers, execution context (service/user), conflict/precedence, validate-only versus validate-and-fix, rollback/withdrawal semantics, signing and activation remain unapproved. Do not execute synchronized Policy snapshots. |
| Approval and administration | Define per-Action/Task approval, second-person approval, MFA step-up, waiver authority, propagation, granular RBAC and directory/federation mapping. |
| Location/GPS | Default location collection, consent/privacy and precedence between local/admin settings and remote Policy remain undecided. Do not infer a default. |
| Group reconciliation | Dynamic rule contract is implemented; default sync interval and retry/unknown semantics remain open. A one-hour interval is only a suggestion. |
| Data at rest | Agent local-state encryption is implemented; Server SQLite/backup encryption beyond filesystem/volume controls needs an owner-approved policy and design. |
| Recovery identity | Certificate Recovery Safe Mode is approved as behavior; recovery credential, platform key storage, allowlisted actions, stale-CRL behavior and emergency rotation remain design gates. |
| Assurance and scale | Identify applicable formal assurance profile, numeric performance/availability SLOs, platform/release matrix and supportable topology. >1M endpoints remains an objective, not a capacity claim. |
| Deployment topology | Current supported profile is all-in-one Master + local SQLite + NATS. Remote DB/broker, multi-Master, clustering and HA require separate approved implementation/qualification; do not expose unsupported choices. |

P1.6.5.1 bootstrap CA/server-leaf trust experience and ephemeral local Setup certificate UX are implemented on main; retain the host/browser trust qualification gates.

## Suggested implementation sequencing

The active work queue above controls the current order. Complete the single-node installer prototype before host qualification; complete #22 before #53. PQC, transport cleanup, CRL, platform breadth, distributed topology and scale work must follow their documented dependencies. Do not expose a deployment option in Setup until its components, installer, health checks, upgrade/rollback path and tests exist.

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

Follow the [Standing owner working instructions](#standing-owner-working-instructions). Owner approval labels are mandatory; existing code or assistant proposals are not approval. Progress reports must distinguish completed, not completed, approval needed and validation.


---

# Owner-approved policy, instruction and authoring requirements — scope reference, not a status checklist (2026-12-03)

This section records normative owner-approved scope and deferred choices, not implementation status. Current status and work order live in P0–P9 and the Current Work Queue. This backlog is the canonical decision register; issue-specific acceptance remains in GitHub.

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

These are approved requirements and design constraints, not implementation claims. Current status and order are maintained in P0–P9 and the Current Work Queue; this backlog is the canonical decision register.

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


## Direct NATS ingress — implemented boundary and remaining work

Server PR #188 and Agent PR #82 are merged. Setup uses an explicit TCP4 Master management bind; Agent WSS terminates directly in NATS on a dedicated ingress IPv4 at TCP 443; local native NATS TCP remains private/loopback. The plan and installer validate address assignment, IP:port collisions, DNS/SAN identity, service capability and SELinux policy. No TLS-terminating reverse proxy is the default.

The current generator supports one Agent-ingress IP per NATS process and the supported co-located Master + SQLite + NATS profile. Multi-NIC/multi-broker placement, topology-aware Setup, clustering, shared database, JetStream and HA remain disabled/future work under #171. Repository/CI integration on a non-loopback ephemeral port does not qualify privileged TCP 443, public DNS/firewall/routing, systemd or SELinux Enforcing on a real host. Those remain under #22/#53/#183.

## Open system gates — concise status

- **#171 topology:** one selected ingress IP per NATS process and the single-node profile are implemented. Multi-NIC distribution, multiple NATS systems, multiple Masters, shared transactional data, cluster/JetStream/Object Store, topology-aware Setup and distributed recovery are not implemented.
- **#173 Agent data plane:** all active management paths migrated so far use authenticated per-device NATS. Remaining task is retire unused Agent HTTP URL/client/config compatibility and Server device-mTLS routes/listener only after source/caller audit proves they are unused.
- **#22 → #53:** full Debian 13/systemd/SELinux host activation/recovery first; then Agent NATS-only installer/enrollment/retry/interrupt qualification. No Proxmox LXC substitution.
- **#107:** owner decisions for CRL freshness and established-session behavior, complete TLS consumer inventory and host qualification.
- **#182:** independent Certificate Recovery Safe Mode remains unimplemented; design/credential/action decisions remain gates.
- **#108:** keep regression evidence classified by unit, CI, live broker, host, Windows-native and load/failure levels.
- **#183:** hybrid TLS key establishment is distinct from PQ signature/identity migration. ECDSA X.509/CRL and Ed25519 NKEY/JWT remain classical dependencies; preserve no-live-identity-migration rule.
- **At-rest:** Server SQLite currently relies on restrictive filesystem permissions/WAL, not SQLCipher/application-level database encryption. Decide host/volume/backup encryption before security-sensitive deployment.

Issue/PR chronology and superseded validation snapshots are retained in Git history; active acceptance lives in P0 sections and the Current Work Queue.

## Setup SSH interoperability — current disposition

Server PR #190 uses hybrid KEX `mlkem768x25519-sha256` and composite ML-DSA-44/Ed25519 host and public-key user signatures `ssh-mldsa44-ed25519` only; classical-only KEX/host/user signatures fail closed. The checksum-pinned OpenSSH 10.6p1 CI harness passed and runs an authenticated Setup client command using composite keys. Debian 13 stable OpenSSH 10.0p1 is below this requirement; use a verified 10.6+ target such as the documented backports candidate, with explicit host/user key migration and rollback.

This is upstream interoperability evidence only. Actual supported target daemon/key migration, workstation SSH-agent compatibility and rollback remain host qualification. Setup must not replace the target daemon or keys automatically. Agents never use SSH.


## 2026-12-16 P0-A Setup-over-SSH harness regression

The latest exact-head Server PR #192 run (`8645e0e7dfefb285381ba90d25b8dce2f5b49621`) passed Go tests/vet, supply-chain, live pinned-NATS and OpenSSH hybrid/composite interop, but the Debian 13/systemd Setup-over-SSH job stopped at `POST /api/plan` with HTTP 400 / `invalid request body`. The harness concatenated malformed JSON: `management_https_listen` lacked its closing quote. The target had already passed verified SSH login and inspection. This regression increment builds the request using jq, validates the result, asserts live Setup reports `distribution=debian`, `version=13`, and `package_manager=apt`, and connects marker parsing directly to Debian 13 classification in a Go test. Installation/PKI/first-admin success remains unclaimed until exact-head CI reruns. Existing PKI fixture seeding and SSH-loss/process-kill/reboot gaps remain open.


## 2026-12-16 Setup-over-SSH PKI progression

The first exact-head Setup-over-SSH run after fixing the invalid plan JSON advanced through verified hybrid/composite SSH, plan approval, source pin checks, complete installation, manifest/SQLite/health/readiness preconditions, then failed at `POST /api/pki/configure-nats` with HTTP 502. Its response showed the remote helper had returned `websocket_authentication`, which Setup's strict result decoder did not model. Server PR #192 commit `6cd62d9e71d70cc62bcd65ae8cbcb1a464aab7bd` adds the explicit field and validates the value as `mutual_tls_uri_san_mapping`; tests cover valid, missing and weakened receipts. Exact-head Go and integration CI are still required.

The following integration test increment removes the Go fixture that created CA and service cert state behind Setup's back. It exercises Setup's offline root, target-held intermediate CSR, offline signing, install, and NATS server/Master client/NATS-auth service CSR issuance APIs. It still creates the initial CRL via the root-owned PKI helper, because `/api/pki/ensure-crl` currently requires an existing-deployment Maintenance audit handoff. This bootstrap audit/sequencing limitation is explicitly open; no change may relax existing-deployment audit enforcement. The new integration test is pending CI and is not yet evidence of successful PKI activation.


## 2026-12-16 P0-A implementation status and test gaps

Current PR #192 head is `0452e9b8a83681f8183bc6a092667e67fd4334ec`; exact-head CI has not yet completed. The current implementation/test delta is recorded in `docs/PROJECT_HANDOFF.md` under "2026-12-16 current Setup-over-SSH implementation increment". Do not mark Setup-over-SSH install, NATS/Master activation, first admin or interruption recovery accepted until exact-head workflow evidence exists. The initial CRL clean-install audit sequencing issue remains open; the Setup CRL route's existing-deployment Main Server Maintenance audit must not be bypassed. Process interruption tests deliberately kill target PKI helper processes after durable journal creation and check restart recovery; a real VM reboot remains untested. SSH loss during the installation transaction, full VM/bare-metal SELinux-Enforcing qualification and reboot test remain acceptance gaps.


## 2026-12-16 installer initial-CRL bootstrap — implementation in progress

The clean-install deadlock is addressed in source on p0a-installer-serialization, with acceptance still pending. The initial CRL is now created only as part of the existing verified Setup SSH install-intermediate action, not through a test-only direct root-helper invocation. The PKI helper creates CRL #1 with zero revoked entries only while the journaled first-install operation is completing CA publication. It stores the CA chain, creates and reads back the initial CRL, and only then publishes the trust-root marker; if interrupted before trust-root publication, a retry can safely resume. A current existing CRL is returned unchanged. Stale/invalid CRLs are never replaced or refreshed by this path; when the chain and trust-root marker are both already present but the CRL is missing, the helper is called with bootstrap disabled and fails closed for explicit centrally audited recovery.

RevocationListMetadata now has explicit snake-case JSON tags (issuer, number, this_update, next_update, revoked_count), fixing the helper/Setup wire-contract mismatch as well as the old shell assertion mismatch. Setup validates the receipt against the supplied offline-signed intermediate, checks current CRL validity, bounds and digest, and stores the intent/result (or uncertain outcome requiring inspection) in the durable workstation Setup journal before advancing. Existing-deployment refresh and revocation remain exclusively on the central Main Server Maintenance-audited Setup endpoint.

Added unit tests cover the JSON wire schema, number-1/empty creation, idempotent readback, preservation of an existing revoked set, refusal to create outside initial CA publication, and Setup receipt issuer/freshness/digest validation and independent protected-inventory hash matching. The Setup-over-SSH harness now expects the receipt from POST /api/pki/install-intermediate and verifies it again through GET /api/pki/crl; it no longer calls the root-owned helper directly.

**Not yet accepted:** exact-head Go tests/vet, the complete Debian 13/systemd Setup-over-SSH workflow, security/static/package checks, and full PR #192 CI. This source change does not close #22: actual full-system Debian 13/SELinux-Enforcing, SSH-loss-during-install, interruption/reboot and owner-workstation qualification remain open. Keep #53 blocked behind #22.
