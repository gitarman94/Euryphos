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
- `cmd/euryphos-setup` is an initial workstation-driven Setup app: local loopback browser UI, SSH password/private-key/agent authentication, first-use host-key verification, Debian 13/root preflight, Basic Master + SQLite install, health check and first primary-admin bootstrap. It measures cgroup-aware CPU/RAM, `/var/lib` disk capacity and TCP 80/8080; occupied ports and unreachable GitHub access block installation. Plan generation checks the exact pinned GitHub source-archive endpoint (HTTPS where target `curl` is available; otherwise TCP-only reachability is explicitly reported) and checks configured Debian APT repositories by downloading signed indexes into temporary state/cache directories with APT update hooks disabled. The review screen displays a SHA-256-bound plan (target, actions, source commit and installer checksum); approval rechecks the remote blockers and executes the exact installer bytes held in memory. Plans expire after 15 minutes and are consumed once. Custom remains disabled, and existing Euryphos installations are not overwritten.
- `scripts/cluster-update.sh` remains an interim HTTPS-based helper for an existing one-Master deployment; it is not the fresh-install path and requires a trusted HTTPS certificate.
- Main Server now has a separate Maintenance navigation area. Local account creation, role changes, enable/disable, administrator-driven password resets, authenticated self-service password changes and the audit log are available there. Self-service change requires the current password, enforces the 15-character minimum, revokes all active sessions and is audited; failed current-password attempts are audited. The primary administrator cannot be disabled or demoted. Forgotten-password recovery, certificate lifecycle, service controls, backup/restore, database maintenance and launching Setup from Maintenance are still outstanding.
- NATS, external database backend, certificate/PKI and HTTPS runtime, Custom/multi-node Setup, the remaining Maintenance modules (recovery, certificate/service/database/backup/deployment controls), full lifecycle orchestration, telemetry pipeline and full fleet-management actions are not implemented.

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
- Connect a safe launcher for existing-deployment workstation Setup only after P1.5.4–P1.5.6 provide safe execution, reconciliation, multi-node coordination and authorization. P1.5.2 manifest inspection and P1.5.3 digest-bound single-node upgrade planning/approval are implemented; approval does not execute remote changes.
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

#### P1.5.1 Workstation-side Setup operation journal — implemented for Basic first install

- `cmd/euryphos-setup/operation_journal.go` stores one versioned JSON record per operation under `os.UserConfigDir()/Euryphos/Setup/operations/`; the journal is on the administrator workstation, not in the Master database or deployment manifest.
- Each Basic initial-install record preserves operation identity/kind/state, target host/port/SSH username and host-key fingerprint, plan digest, profile, pinned source commit, installer SHA-256, reviewed actions, creation/approval/update/finish timestamps, step states and sanitized failure information.
- The initial-install steps tracked are target/Apt preflight, installer transfer, installer execution, Master health verification and primary-administrator creation. The local Setup UI exposes the latest 50 records through the token-protected loopback `GET /api/operations` endpoint.
- Journal records are versioned and size-bounded, reject unknown JSON fields, use private directory/file modes on POSIX, and update through a temporary file plus rename. Windows relies on the current user's configuration-directory ACL. Passwords, passphrases, private keys, agent sockets/tokens and installer bytes are never journaled.
- A graceful Setup shutdown marks an active operation for reconciliation; on the next launch, the store also detects records left in `approved` or `running` state by an unclean process exit and marks them plus any running step as interrupted. The journal makes progress visible after relaunch; it does **not** reattach an SSH session, reload installer bytes, resume a step or perform rollback. The operator must inspect remote state before retrying.
- Acceptance for this slice: tests cover persistence across store instances, private permissions, rejection of credential-shaped unknown fields, durable state/step transitions and unclean-exit recovery; the UI lists persisted records after restart.

#### P1.5.2 Read-only inspection of existing deployments — implemented for the current Basic profile

- The workstation Setup UI now presents **Inspect deployment manifest (read-only)** when SSH inspection detects an existing Euryphos installation. The local token-protected `GET /api/deployment/manifest` endpoint invokes only a fixed read-only script over the already-verified SSH connection; it does not use the Master HTTPS endpoint and does not write files, install packages, restart services or modify the deployment.
- The Master manifest remains the sole source of truth at `/var/lib/euryphos/deployment/manifest.json`; no local cluster-layout file is required.
- Before reading, the remote script rejects symlinked/missing path components, non-regular files, a missing `euryphos` service identity, incorrect file/directory ownership, group/other access and invalid sizes. The expected current layout is `euryphos:euryphos`, manifest mode `0600`, and private `0700` data/deployment directories. The manifest is limited to 1 MiB.
- The workstation uses strict JSON decoding (unknown fields and trailing data are rejected) and validates schema version 1, UUID identities, timestamps, addresses, platform, profile, roles, management metadata and component state. This first inspection implementation supports the current single-node Debian 13 Master + embedded SQLite profile only; unknown roles/components, unsupported profiles and multi-node manifests are rejected before display.
- The UI displays deployment identity/profile/timestamps, Master node identity, host/FQDN/IP addresses, platform, roles, SSH management metadata, installed components and the protected file's owner/mode/size. It uses text-only DOM insertion for remote values and does not expose credentials or protected server configuration.
- An installation detected without a readable valid manifest remains blocked from clean install and reports a read-only inspection error; it is never repaired or overwritten automatically.
- Acceptance: tests cover a valid manifest, missing/symlink/non-regular paths, ownership/mode validation, unsupported schema/profile/roles/components/topology, bad IP/timestamps, unknown JSON fields, local API access guard and the script's non-mutating command allowlist. GitHub Actions passes Go tests, vet, server/Setup builds and Windows/macOS Setup cross-compiles.

#### P1.5.3 Existing-deployment plan and approval — implemented (approval only)

- The existing-deployment screen exposes **Inspect deployment manifest (read-only)** and, after successful inspection, **Prepare upgrade plan**. The local loopback/token-protected endpoints are `POST /api/deployment/plan` and `POST /api/deployment/approve`.
- Only the current single-node Debian 13 Master + embedded SQLite profile can be planned for upgrade. The pinned `scripts/install.sh` is checked for its existing upgrade contract: explicit maintenance-window confirmation, source-build mode, verified pre-upgrade SQLite backup, service/API/UI health checks, manifest staging and previous-release/database rollback. Repair, reinstall, reconfigure, node add/remove, component replacement and multi-node operations are not offered.
- Planning re-reads the protected manifest and inspects the active managed release, systemd state and SQLite path/size over verified SSH. It requires the live Master version to agree with the manifest, compatible Debian/architecture, verified HTTPS access to the pinned GitHub source and verified APT repository indexes/signatures.
- The 15-minute plan digest binds the deployment manifest and protected manifest metadata, the protected environment file SHA-256/size/private mode, target/verified SSH host-key identity, deployment/node IDs, current and proposed Master versions, service state, SQLite path/size, pinned source commit, installer SHA-256 and reviewed actions. The configuration directory must be a real root-owned directory (not a symlink), root-accessible and not group/world-writable; the environment file must be non-empty, root-owned and use mode 0400 or 0600. Duplicate database-path entries are rejected. The pinned installer is checked for the exact compatibility-edit markers shown in the plan.
- The UI shows the exact upgrade actions, database preservation/backup path, expected service outage or prior non-active state, rollback behavior and the fact that Debian package changes are not rolled back. It lists `ca-certificates`, `curl`, `jq`, `sqlite3`, `util-linux`, and `golang-go` for source builds (Go 1.23+) and pins the source-build environment flags to the reviewed commit. Transitioning systemd states block planning. It also describes the installer's bounded `/etc/euryphos/euryphos.env` compatibility edits (legacy defaults/tokens removed; missing API listener added) and states that these edits are not reversed by application/SQLite rollback. The plan never claims that the upgrade will reboot the Debian CT or Proxmox host.
- Before approval, Setup repeats the read-only manifest, service/release/database and source/APT checks. A changed manifest, release, database path/size, service state, SSH host identity, expired/tampered plan or installer checksum mismatch blocks approval. Approval is one-time and persisted as `approved_pending_execution` in the workstation journal.
- **Approval does not execute the upgrade.** No remote package installation, backup, file write, service stop/restart or other mutation occurs in P1.5.3. The pinned installer remains in memory only for this Setup process; the journal stores no credentials or installer bytes. The approved journal entry is an auditable hand-off for P1.5.4, not a resumable execution token.
- Acceptance tests cover service-status parsing and fail-closed metadata validation, read-only inspection-script command checks, installer-contract validation, supported-profile/version/architecture/network preflight, manifest/file digest binding, durable approval state/step metadata, unsupported-action rejection and refusal to approve without a connected target. CI must pass Go tests/vet, server and Setup builds, cross-compiles and installer shell checks. No live customer deployment has been used for end-to-end upgrade verification yet.

#### P1.5.4 Idempotent lifecycle executor, interruption reconciliation and recovery — implemented for the supported single-node upgrade

- Added token-protected loopback endpoints `POST /api/deployment/execute` and `POST /api/deployment/reconcile`. The existing-deployment UI shows execution only for a durable `approved_pending_execution` journal record and only when the live SSH host, port, username and verified host-key fingerprint match the approval.
- Execution requires fresh operator-provided SSH authentication. No password, private key, passphrase, SSH-agent token or installer bytes are retained in the workstation journal. The executor also compares target OS/version/architecture and requires root-capable access.
- Before any installer transfer, it re-reads the manifest and protected configuration, active release, systemd state, database path/size, listener ports, source archive access and APT indexes/signatures. Every value must still match the approved plan. A stale target or failed preflight stops before application mutation.
- Downloads the installer only from the exact approved GitHub commit, checks the workstation SHA-256 and supported upgrade-contract markers, transfers those exact bytes over the verified SSH channel, then verifies the remote file's SHA-256 and `bash -n` syntax before execution. A root-owned, mode-0600 per-operation `flock` lock under `/run/lock` prevents a second run and makes reconciliation wait while an installer process is still active.
- Before invoking the installer, creates and verifies a root-owned mode-0600 copy of `/etc/euryphos/euryphos.env` under `/var/backups/euryphos-setup/euryphos-config-<operation-id>.env`, outside the service account's writable data tree and protected by a root-owned mode-0700 directory. Checks non-symlink paths, data/backup directory owner and mode, config owner/mode/size/digest, and re-verifies the retained backup after execution. Backup identity/digest/size/mode are durably journaled.
- Executes the pinned installer once with `EURYPHOS_CONFIRM_UPGRADE=1`, `EURYPHOS_SOURCE_BUILD=1`, and `EURYPHOS_SOURCE_SHA=<approved-commit>`. The installer's existing maintenance approval covers activation; it is not prompted twice. Remote output is streamed to the Setup UI.
- Independently verifies deployment/node identity, manifest Master version, active release version, expected service active/non-active state, configured API `/api/health`, configured web `/login`, SQLite `PRAGMA integrity_check`, and retained protected-configuration backup before reporting success.
- If the workstation/SSH session disappears, the installer returns an uncertain result, or verification cannot establish the outcome, Setup moves the journal to `needs_reconciliation`. On startup, records left `running` or `reconciling` are converted to that state and in-flight steps to `interrupted`. Reconciliation first probes the per-operation remote lock and will not infer success/rollback while the installer still holds it. The operator reconnects with fresh SSH credentials to the same verified target and explicitly selects **Reconcile remote state**; Setup inspects the live release and never automatically reruns the installer.
- If the previous release/database are confirmed healthy after an installer rollback, reconciliation restores the original environment file only when the live bytes match exactly the installer's documented compatibility edits (legacy default values/tokens removed and missing API listener added). Any other config change, missing/corrupt backup, mismatched version/manifest, unhealthy service/database, or uncertain partial state remains blocked for manual review. The executor does not claim to roll back Debian package/toolchain changes.
- A P1.5.3 approval written by an older Setup version without the current target snapshot, listener binding and complete digest facts is retained in history but invalidated as `cancelled`; it cannot execute. The operator must inspect, plan and approve again.
- Tests cover strict service/listener metadata, read-only and recovery shell syntax, backup/restore/backup-verification parsing, legacy approval invalidation, plan/journal tampering, interruption recovery from execution and reconciliation, pending-approval preservation, no-target API rejection and shell-safe staging path validation. CI must pass Go tests/vet, shell checks, server/Setup builds and workstation cross-compiles.
- **Validation boundary:** CI uses deterministic fixtures; no live customer Debian deployment has yet been upgraded or failure-injected end to end. Run a disposable Debian 13 single-node SQLite upgrade/rollback drill before treating this workflow as production-validated.

#### P1.5.5 Multi-node dependency orchestration — in progress

##### P1.5.5.1 Component capability registry and dependency ordering — implemented (read-only foundation)

- cmd/euryphos-setup/topology_capabilities.go defines independent readiness gates for the distributed Master, remote SQL Server database and remote NATS components: runtime integration, component-specific installer, health verification and rollback contract.
- The registry also gates the overall rollout coordinator and P2 service identity/internal mTLS readiness. A component being present or running is never treated as proof that its lifecycle is safe.
- A deterministic topological sorter produces the candidate dependency order **remote database → NATS → Master** and rejects missing dependencies, duplicate component keys and dependency cycles.
- Existing-deployment manifest inspection now returns a read-only multi_node_readiness report. The Setup UI displays observed component nodes, candidate dependency order and every unmet gate. The report is advisory only: it cannot create an approval, schedule work or execute remote changes.
- All distributed runtime, installer, health and rollback gates remain false in the production capability catalog. The coordinator and P2 service-trust gates also remain false. The current single-node Master + embedded SQLite upgrade flow is unchanged.
- Tests cover stable dependency ordering, missing/cyclic/duplicate dependencies, a blocked Basic topology, the complete set of component gates, missing rollback readiness and the minimum node count.

##### Remaining P1.5.5 increments

- **P1.5.5.2 — Manifest topology support:** define and version the Custom topology manifest contract; validate unique node/component identities, node roles, component placement, database engine, NATS membership and management metadata. Add read-only per-node inspection before any Custom topology can be planned.
- **P1.5.5.3 — Per-node preflight and compatibility:** establish an independently verified SSH host identity and fresh authorization for every node; check platform, package sources, installed component versions, service state, available storage, listener conflicts and the supported component-version compatibility matrix before any mutation.
- **P1.5.5.4 — Digest-bound coordinated plan and approval:** bind all node facts, component order, target versions, installer hashes, maintenance window, backup requirements and operator decisions into one immutable plan. Require explicit approval and do not copy credentials or keys between nodes.
- **P1.5.5.5 — Bounded rollout coordinator:** journal each node/component step, cap concurrency, enforce dependency order, stop on unsafe partial state, and preserve per-node logs and outcomes. Interrupted execution must reconcile live state; it must never automatically replay an uncertain component upgrade.
- **P1.5.5.6 — Component rollback and qualification:** implement and verify remote database backup/restore, NATS configuration/state recovery and Master release rollback contracts; run success, partial failure, host loss, coordinator restart and rollback drills on disposable multi-node deployments.

**Hard dependencies:** P1.5.5 execution remains blocked until P2 service identity and mTLS trust, P3.1 NATS runtime/integration and installer, P3.2 external database abstraction/SQL Server backend and its backup contract, and the component compatibility/rollback contracts are complete. Multi-Master orchestration also requires the P3.3 shared-state/HA contract. Implementing the coordinator before those components are lifecycle-capable would create an unsafe shell around non-existent operations.

**Acceptance:** all target nodes and component versions pass preflight before the first mutation; dependency order is deterministic; credentials remain node-local; concurrency and stop conditions are enforced; every component has an independently verified health and rollback contract; interrupted and partial rollouts reconcile without blind retries; supported topologies pass end-to-end upgrade, failover and failure-injected rollback tests. Unsupported roles, OS/platform combinations, components and versions fail before mutation.

#### P1.5.6 Maintenance launch and lifecycle status

- Add an authorized Maintenance action to launch workstation Setup for an existing deployment only after P1.5.2–P1.5.4 pass their acceptance gates.
- Provide a controlled workstation handoff/launch mechanism; the always-running Main Server must not execute as root or expose a privileged remote shell.
- Show journal operation identity/state, target/node results and reconciliation requirements in Maintenance without moving fleet/server controls into the wrong navigation area.
- Acceptance: only authorized server administrators can invoke the launch path; the local Setup session remains loopback-only and exits after its selected operation.

**P1.5 ordering:** P1.5.1 (workstation journal), P1.5.2 (read-only existing-deployment inspection) and P1.5.3 (existing-deployment upgrade plan/approval) are implemented. P1.5.4 (single-node execution and recovery) is implemented. P1.5.5 multi-node orchestration is in progress: P1.5.5.1 (read-only capability registry and dependency ordering) is implemented, while P1.5.5.2–P1.5.5.6 remain blocked by the component, trust and rollback dependencies above. P1.5.6 (Maintenance integration) remains open. Four of six top-level P1.5 increments are complete (66.7%); P1.5.5 is not counted complete.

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
