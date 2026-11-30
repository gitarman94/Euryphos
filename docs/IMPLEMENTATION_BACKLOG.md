# Euryphos — Implementation Backlog

**Purpose:** Consolidated inventory of work required to turn the current early-development codebase into the intended Euryphos product. This is not yet the execution plan. The project owner will later select and sequence bounded implementation phases from this backlog.

**Status date:** 2026-11-30  
**Server repository:** `gitarman94/Euryphos`  
**Agent repository:** `gitarman94/Euryphos-Agent`

## How to use this document

- This file records **what remains to be implemented**, not claims that it already exists.
- The [Project Handoff](PROJECT_HANDOFF.md) is the authority for detailed architecture decisions, current source paths, API contracts, constraints and validation history.
- When implementation begins, convert selected backlog items into a separate, explicit phase plan with scope, dependencies, acceptance criteria, test evidence and rollback conditions. Do not try to implement this entire backlog in one change.
- Mark an item complete only when code, tests and required documentation are present. A design note or placeholder UI is not completion.
- Keep the README concise. Do not create another roadmap/status document that duplicates this backlog.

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
- `cmd/euryphos-setup` is a workstation-driven Setup app: local loopback browser UI, SSH password/private-key/agent authentication, first-use host-key verification, Debian 13/root preflight, Basic Master + SQLite install, health check and first primary-admin bootstrap. It measures cgroup-aware CPU/RAM, `/var/lib` disk capacity and TCP 80/8080; occupied ports and unreachable GitHub access block installation. Plan generation checks the exact pinned GitHub source-archive endpoint (HTTPS where target `curl` is available; otherwise TCP-only reachability is explicitly reported) and checks configured Debian APT repositories by downloading signed indexes into temporary state/cache directories with APT update hooks disabled. The review screen displays a SHA-256-bound plan; approval rechecks remote blockers and executes the exact installer bytes held in memory. Plans expire after 15 minutes and are consumed once. A durable workstation operation journal records approval and initial-install/single-node-repair steps; interrupted/failed initial installs can be closed only by explicit read-only postcondition verification, while interrupted/failed repairs remain manual-review items and are never replayed. Existing deployments can be inspected over the verified SSH channel using the Master-held version-1 manifest. P1.5.3 adds a separate digest-approved repair workflow for an exact single-node SQLite Master match. It restores allowlisted managed file ownership/permissions and the systemd unit from the active release, and permits only API/UI listener-port changes while preserving bind addresses. The installer checks port conflicts, snapshots the prior configuration/unit/service state and managed-path metadata, verifies the SQLite database read-only, and attempts automatic rollback with explicit outcome reporting if activation or health checks fail. It never replaces the active binary or changes SQLite contents, manifest, accounts, installed packages or topology. Custom remains disabled and the clean-install path never overwrites an existing deployment.
- `scripts/cluster-update.sh` remains an interim HTTPS-based helper for an existing one-Master deployment; it is not the fresh-install path and requires a trusted HTTPS certificate.
- Main Server has a separate Maintenance area. Account lifecycle, host-root break-glass password reset, authenticated self-service password changes, SQLite status/integrity/optimization, verified manual backup, root-installer restore with pre-restore rollback snapshot and health verification, runtime-connected settings, read-only deployment manifest and scoped Maintenance audit are implemented for the Master + SQLite profile. Certificate/PKI/TLS lifecycle and privileged service controls remain dependency-gated; launching workstation Setup for existing-deployment operations remains tied to completion of P1.5.
- NATS, external database backend, certificate/PKI and HTTPS runtime, Custom/multi-node Setup, certificate/service-control Maintenance dependencies, scheduled retention/archive, full lifecycle orchestration, telemetry pipeline and full fleet-management actions are not implemented.

Re-check source and latest CI before relying on this list. Do not treat an earlier successful CI run as evidence for code changed afterward.

---

## P0 — Define and lock the lifecycle/security contracts

These are prerequisites for implementation because they define safe boundaries across the installer, server, UI and operating system.

### P0.1 Deployment manifest and lifecycle state
- Define a versioned deployment manifest describing node identity, role placement, component versions, endpoints, ports, data paths, trust roots, certificate references and deployment profile.
- Store bootstrap-only secrets and connection material in protected host configuration/secret storage, not in the application settings table.
- Define durable lifecycle operation records: requested operation, initiating principal, plan, approval, completed steps, current state, errors, backup references and rollback/resume state.
- Make lifecycle steps idempotent or explicitly detect when they have already run.
- Define compatibility rules for mixed component versions and schema/application combinations.
- Acceptance: Setup can inspect and render a read-only deployment plan from a manifest without changing the live deployment.

### P0.2 Privilege and trust boundaries
- Define which process owns each privileged operation and the narrow allowlist of operations it may perform.
- Browser-facing Setup and Main Server processes must not run as root.
- Use a constrained host-level helper for package installation, protected file writes and systemd operations; never expose arbitrary shell execution.
- Define authorization for local console, SSH tunnel, Maintenance-launched Setup and break-glass operations.
- Threat-model CSRF, session theft, local privilege escalation, malicious upload paths, symlinks, file replacement, command injection and replay.
- Acceptance: security review approves the process/privilege diagram and every privileged operation has an explicit authorization and audit requirement.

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
- Add certificate inventory, renewal/replacement and TLS trust status after P2 certificate/PKI and Master TLS runtime support exists.
- Add start/stop/restart/reload controls only after a constrained host-level helper, explicit service allowlist, authorization model and rollback/audit contract exist. The current Main Server and SQLite health can be observed through the Maintenance page/API; no privileged systemd controls are exposed.
- Connect a safe launcher for existing-deployment workstation Setup after P1.5.4 upgrade/recovery has explicit approval, host authorization, backup and rollback contracts, and after the local-process launch/shutdown boundary is implemented. P1.5.3 single-node repair/reconfiguration is implemented in workstation Setup; P1.5.1 journaling and P1.5.2 read-only SSH manifest inspection are complete. P1.5.4 now has a digest-approved single-node upgrade transaction for the existing SQLite Master: exact source-artifact transfer/checksum, additive-only schema gate, protected SQLite/configuration/manifest/systemd snapshot, staged release activation, active-service health checks, inactive-service preservation and application-only rollback with the database retained. Interrupted-upgrade inspection/recovery and destructive Debian 13 host qualification remain outstanding. The Maintenance deployment view remains read-only. Multi-node launch/lifecycle also requires P1.5.5 and its P1.2/P2/P3 prerequisites.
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

P1.5 is divided into **five bounded implementation parts**. P1.5.1 and P1.5.2 are complete. P1.5.3 is implemented for its explicitly bounded single-node repair scope. P1.5.4 has its single-node upgrade transaction implemented; interrupted-upgrade recovery and real-host destructive qualification remain open. P1.5.5 multi-node orchestration is not implemented and remains dependency-gated. Two P1.5 parts remain in progress: P1.5.4 and P1.5.5.

See [docs/P1.5_FILE_MAP.md](P1.5_FILE_MAP.md) for the current source-file inventory, implemented P1.5.4 transaction and the remaining recovery/qualification and orchestration work.

#### P1.5.1 — Durable workstation operation journal (implemented)

- Setup writes a versioned JSON operation journal under the current workstation account's private configuration directory (`Euryphos/setup/operations.json`); the exact resolved path is printed at launch.
- Persisted fields include plan digest/expiry, source commit, installer SHA-256, target identity, approval, timestamps, bounded event history, per-target steps, attempts, results, recovery state and rollback eligibility.
- Initial install and the bounded single-node repair workflow are split into installer transfer, remote action and postcondition verification steps. Each transition is persisted using same-directory temporary writes, restrictive permissions, file flush and atomic replacement. Repair does not use the initial-install recovery verifier.
- A process-level file lock prevents concurrent Setup processes from writing the same journal. Malformed, oversized, unsupported-version and symlink files fail closed.
- Restart detection marks approved/running operations interrupted; it never replays remote actions automatically.
- After reconnecting to the same verified SSH target, the operator can request read-only recovery. Recovery requires the matching installer process to have exited, a valid deployment manifest, the exact pinned release, active systemd service and healthy Master endpoint. It does not repeat installer commands.
- SSH credentials, private keys, key passphrases, agent session material and installer bytes are never written to the journal.
- The clean initial-install operation has no previous Euryphos release, so rollback eligibility is recorded as unavailable. General rollback execution is not claimed.

#### P1.5.2 — Existing-deployment manifest inspection (implemented and CI-validated)

- The version-1 deployment manifest contract is shared by Main Server and workstation Setup under `internal/deploymentmanifest`; both use the same decoder and validation rules.
- Setup reads `/var/lib/euryphos/deployment/manifest.json` through the already authenticated, host-key-verified SSH connection. It does not depend on the Master HTTPS listener or send credentials to the target command line.
- Inspection is read-only. It verifies that the manifest is a regular non-symlink file, has owner-only permissions, is non-empty and no larger than 1 MiB, has a supported schema, and is complete/valid before displaying it.
- Setup presents deployment ID/profile, Master identity, node inventory, roles, platform, management metadata and component state/version.
- It also reads remote hostname/FQDN/addresses, systemd service state and the installed Master version. The UI compares those observations with the manifest and highlights target-identity, OS, version, architecture, service and component-version drift.
- Identity mismatch is a warning and a future mutation gate, not an automatic correction. No manifest field is used as a shell command or credential source. A new SSH target attempt first closes the previously connected target so a failed connection cannot leave stale host context active.
- Existing installations remain blocked from the clean-install plan path. P1.5.2 itself is read-only; P1.5.3 adds a separate repair plan and execution route with stricter identity/profile gates.

#### P1.5.3 — Single-node repair and reconfiguration (implemented; supported scope is intentionally bounded)

- Setup creates a separate digest-bound single_node_repair plan only after a fresh verified-SSH inspection proves the connected target matches the Master in a valid one-node single-node-sqlite manifest. The active release version must be known and systemd must be settled as active, inactive or failed.
- The immutable plan pins the exact downloaded installer bytes, SHA-256 and source commit. Its digest includes the full manifest, Master identity, installed release, pre-operation service/listener state, exact requested API/UI listener values and the allowlisted actions.
- Approval performs a second remote inspection. Any manifest/topology/component change, target mismatch, service-state drift, release drift or listener change invalidates the plan before mutation.
- Setup exposes exactly two editable server settings in this repair scope: API TCP port (EURYPHOS_API_LISTEN) and Web UI TCP port (EURYPHOS_LISTEN). The current bind addresses are preserved and are included in the approved result. Both ports must be valid distinct TCP ports; the target checks existing listeners for conflicts before taking a snapshot or making changes.
- The installer requires the Setup approval marker, a valid active release binary/unit/version, private existing configuration and manifest, a managed SQLite database path and a successful read-only PRAGMA quick_check. Missing/corrupt state or unsupported deployment shape fails closed.
- Before the first change, the installer creates and verifies a root-only snapshot under /var/lib/euryphos/backups containing the old environment file, old systemd unit or its absence, previous service active/enabled state and UID/GID/mode metadata for every managed path it changes (including the SQLite file and existing WAL/SHM sidecars).
- Repair reasserts the documented owner/mode for managed application/configuration/manifest/backup/SQLite paths, atomically changes only the two approved listener keys while preserving every other configuration line, and reconciles the systemd unit only from the already-active release.
- It never downloads/replaces the server binary, installs packages, restores or modifies SQLite contents, rewrites the deployment manifest, changes bind addresses, creates accounts, changes service enablement or alters topology.
- The previous active/inactive/failed service state is preserved. An active service is restarted only when configuration/unit reconciliation is needed or the prior API health probe fails. Health checks use the preserved listener bind addresses and approved ports for API and Web UI.
- Any failure after the verified snapshot triggers an EXIT-trap rollback attempt: restore the prior config, systemd unit/presence and managed-path metadata, reload systemd, and restore the previous service active/inactive state. For a previously active service, rollback verifies the original API/UI endpoints. The installer emits an explicit rollback outcome and retains the snapshot for manual recovery if rollback is incomplete.
- The workstation journals installer transfer, remote repair execution and post-repair verification. Repair never uses the initial-install recovery verifier; interrupted/failed repairs remain manual-review items and are never automatically replayed.
- Tests cover port normalization (IPv4, wildcard and IPv6), invalid/equal ports, approval digest changes, full-manifest drift, postcondition drift, journal step/result capture, protected local routes/UI, and the installer's allowlist/snapshot/rollback/port-conflict contracts.

Explicit P1.5.3 exclusions:
- No arbitrary environment-file editing, hostname/bind-address changes, TLS/PKI changes, database engine/profile changes, topology changes or shell/SQL command entry.
- A missing/corrupt binary, environment file, manifest or database; failed SQLite integrity check; unsupported architecture/profile; or unverifiable Master identity requires manual recovery. Repair does not reinstall a damaged binary or rebuild/restore a damaged database.
- Real customer-host qualification on Debian 13 systemd/SQLite (including disk-full, abrupt power loss and SSH termination at every mutation boundary) remains a release/operations validation task. GitHub CI validates unit/static contracts and builds; it cannot substitute for destructive fault-injection against an actual customer deployment.
- Do not enable NATS, external SQL backends or remote nodes until their installers and runtime integrations exist.

#### P1.5.4 — Single-node upgrade, safe resume and rollback (transaction implemented; interrupted recovery and host qualification remain)

Implemented in workstation Setup:
- `POST /api/upgrade-plan` and `POST /api/upgrade` are protected by the local Setup token. The immutable plan binds the complete inspected single-node Master baseline, exact source commit, installer SHA-256, source archive SHA-256 and target SQLite schema version.
- Read-only preflight verifies the active release and unit, version marker, managed SQLite path, `PRAGMA quick_check`, current schema version, target Go compiler version (Go 1.23+), systemd active state and enablement state. Setup re-inspects the complete baseline immediately before execution.
- The exact pinned installer and source archive are transferred over the verified SSH connection. The target rechecks the archive SHA-256 and path structure before building; no moving branch or different artifact is fetched during execution.
- The source archive is rejected when the SQLite migration source contains destructive schema operations such as DROP or RENAME, or when the column migration helper is not additive-only. The legacy `setup_tokens` table is retained to avoid a destructive migration that would break older application releases after rollback.
- The installer builds and validates a separate candidate release before the maintenance window. It snapshots the prior configuration, deployment manifest, installed systemd unit, active-release path, service active/enablement state and a protected SQLite online backup; the backup is checked with `PRAGMA integrity_check` and SHA-256 before activation.
- Activation uses an atomic current-release link and systemd unit replacement. An initially active service must pass API/UI health checks and reach the pinned schema version. An initially inactive service remains inactive; schema migration is deferred until the operator next starts it.
- Post-activation checks verify SQLite integrity/schema, Master identity/topology, listener values, active release and systemd state. Rollback restores the prior application release, configuration, manifest, unit and active/inactive state. It deliberately never overwrites the live SQLite database; the verified pre-upgrade backup is retained for operator recovery.
- The journal records pinned artifacts, transfer/run/verify steps, backup path/hash, candidate release/version and rollback outcome. Failed/interrupted remote mutations are not automatically replayed.

Tests added cover archive path traversal, additive-only migration acceptance, target schema/Go preflight, service-state/schema semantics, backup/result metadata, plan digest/journal persistence, route authorization, installer backup/activation/rollback contracts and post-upgrade state validation.

Still required before P1.5.4 is complete:
- Add read-only inspection of interrupted-upgrade postconditions and an explicit operator-approved recovery decision; do not replay remote mutations.
- Add fault-injection tests for disk-full, SSH loss, abrupt process/host termination, stop/start failures and API/UI health failures at every mutation boundary.
- Qualify on a real Debian 13 systemd/SQLite host and verify operator backup retention/restore procedures. GitHub CI and static contracts are not a substitute for destructive host qualification.

#### P1.5.5 — Multi-node orchestration and node lifecycle (dependency-gated; not implemented)

- Add manifest-driven node inventory, add/remove/replace-node planning and component placement only after P1.2 has qualified the required deployment profiles and P2/P3 runtimes exist.
- Build a dependency graph for Master, NATS, external database and other supported components. Validate all nodes, connectivity, certificates, capacity and version compatibility before the first mutation.
- Use explicit bounded concurrency, dependency ordering, per-node journals/results, stop-on-unsafe-partial-state and operator-controlled recovery.
- Add rolling upgrades only when component availability/quorum and mixed-version compatibility are defined and tested. Keep customer-facing service identities stable when moving component placement.
- Add Windows remoting only as a separately designed and tested WinRM/PowerShell adapter; do not imply OpenSSH Linux support applies to Windows.
- GSSAPI/Kerberos and Entra/Azure authentication adapters remain separately scoped. Continue to keep credentials in workstation agents/OS credential stores or a dedicated secret provider, never in the deployment manifest.

**P1.5 completion acceptance:** From a workstation with no local cluster file and no Master HTTPS dependency, an authorized operator can inspect the Master manifest over verified SSH, review and approve a digest-bound supported lifecycle plan, execute only supported operations, and inspect durable operation/per-node results. P1.5.1–P1.5.3 cover the workstation journal, inspection and bounded single-node repair. P1.5.4 must complete tested single-node upgrade/recovery; P1.5.5 remains gated on qualified multi-node profiles, PKI and component runtimes. Unsupported components/topologies fail before any host is mutated.

## P2 — Certificate and service trust infrastructure

### P2.1 Certificate purposes and identities
- Maintain separate certificate purposes for browser HTTPS, internal service identity, endpoint/device identity and telemetry data encryption.
- Use customer-provided PKI or an Euryphos-generated private service CA.
- Generate each service private key on its destination host; issue a unique leaf certificate with correct SAN and EKU.
- Distribute only public CA certificates to trust participants. Never share service private keys or distribute the CA private key to service nodes.
- Define CA custody, backup, renewal, rotation, revocation, expiry monitoring and recovery.
- Acceptance: each service has a unique identity; private keys remain local and permissions are verified.

### P2.2 Setup certificate workflows
- Upload CA/public certificate chains and signed leaf certificates through protected upload handling.
- Generate local keys and CSRs, export CSRs for customer signing and import the signed response.
- Offer generation of an internal self-signed private service CA for deployments that need a quick internal trust setup.
- Validate PEM parsing, key/certificate match, chain, validity period, SAN, EKU, algorithm and file permissions before activation.
- Stage replacements atomically, test the affected connections and roll back on failure.
- Never log, display, return or place private key material in ordinary application settings.
- Acceptance: malformed, mismatched, expired or wrong-role certificates are rejected without changing the active certificate.

### P2.3 Runtime trust enforcement and Maintenance lifecycle
- Enforce verified TLS and mTLS where required; do not provide a trust-all or `TrustServerCertificate` bypass.
- Master↔NATS uses mTLS plus NATS authentication and subject-level authorization.
- NATS cluster routes use separately configured cluster TLS/mTLS.
- Master↔SQL Server uses verified server TLS/hostname plus least-privilege database credentials; do not assume ordinary SQL Server TDS uses the same client-certificate mTLS model as NATS.
- Maintenance monitors expiry and supports leaf renewal/replacement; CA-root/topology migrations invoke a reviewed Setup operation.
- Acceptance: invalid, untrusted, wrong-host and expired peer certificates fail closed; renewal can be completed without exposing private keys.

## P3 — Modular server deployment and persistent messaging

### P3.1 NATS integration
- Add NATS Server lifecycle/configuration and a Go NATS client integration for the Master.
- Implement agent persistent outbound connections over TLS or WSS, device identity, authorization and per-device subjects.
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
