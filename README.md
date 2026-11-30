# Euryphos

**Fleet visibility. Controlled operations.**

Euryphos is a Go-based systems-management platform for discovering, understanding and safely managing Linux and Windows endpoints.

> **Development status:** Early development; not production-ready. The server has been installed and health-checked in a Debian 13 Proxmox LXC test environment. A complete real-world server-to-agent deployment and the production security, recovery and scale requirements have not yet been qualified.

Repositories:
- [Euryphos server](https://github.com/gitarman94/Euryphos)
- [Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)

Project documents:
- [Project handoff and architecture decisions](docs/PROJECT_HANDOFF.md)
- [Implementation backlog — remaining work](docs/IMPLEMENTATION_BACKLOG.md)

## Product responsibilities

Euryphos has three deliberately separate operator experiences:

| Area | Responsibility |
| --- | --- |
| **Setup** | Initial installation, read-only inspection of existing deployments, and digest-bound upgrade planning/approval for the supported single-node Master + embedded SQLite profile. Upgrade execution, repair/reinstall, expansion and topology changes remain gated by later lifecycle work. |
| **Main Server → Maintenance** | Account administration and password recovery, SQLite health/integrity/optimization, verified backups and host-side restore, live device-presence/job-staleness settings, read-only deployment status and a separate Maintenance audit are implemented. Other persisted defaults are explicitly read-only until connected to runtime consumers. PKI/TLS lifecycle, privileged service controls and existing-deployment Setup launch remain dependency-gated. |
| **Main Console** | Fleet management: endpoint inventory, groups, policies, jobs, endpoint status, performance and fleet reporting. |

Setup is not the maintenance console and is not a permanent daemon. It runs on the administrator workstation for a specific deployment operation. Initial installation, read-only inspection and supported single-node upgrade planning/approval/execution are available from the workstation. Execution requires fresh SSH authentication to the same verified target, revalidates the approved plan, verifies a root-only configuration backup, and records remote steps in the local journal. Interrupted work is reconciled by inspecting the live deployment; Setup never blindly reruns the installer. Launching workstation Setup from Main Server → Maintenance remains a separate integration task.

The first primary administrator is created during initial Setup. Subsequent administrator creation, role/enablement changes, administrator-driven resets and authenticated self-service password changes belong in Main Server → Maintenance. Self-service changes require the current password, enforce the 15-character minimum, revoke all active sessions and require a new sign-in. When the primary administrator cannot sign in, the host administrator can run `scripts/install.sh reset-password` from an interactive root terminal; this changes the password in SQLite without restarting the service or removing customer data. Another active administrator can reset other accounts from Maintenance → Accounts.

## Deployment architecture

The server is designed around three logical roles. They may run together or be placed on separate hosts:

- **Master:** web/API, authentication and authorization, policies, orchestration, reporting and the operator interfaces.
- **Database:** durable application state, inventory, jobs, users, sessions, audit and telemetry.
- **NATS:** persistent endpoint connectivity and message routing.

The intended default is an all-in-one deployment: Master + embedded SQLite + local NATS. A custom deployment can separate supported components and specify remote hostnames/IP addresses, ports and trust settings. A role is not offered as operational until its implementation is available.

**Current implementation supports SQLite only.** SQLite is the embedded all-in-one database and must remain a local file; it is not a shared network database. Microsoft SQL Server is the leading candidate for a future customer-provided remote database backend, but that adapter is not implemented. NATS is the selected messaging direction, but it is not yet integrated into the server or agent runtime. Current agents use authenticated HTTP heartbeat and job polling.

For internal service trust, the target supports either customer-provided PKI or an Euryphos-generated private service CA. Each service has its own locally generated private key and unique role certificate; participating services trust the CA public certificate. Master↔NATS and NATS cluster links require appropriately configured mTLS and authorization. Browser HTTPS, internal service identity, agent identity and telemetry data-encryption certificates are separate purposes. Private keys must not be copied between hosts or exposed in the UI.

## Deployment readiness and operator checklist

The supported deployment target is a **Debian 13 server or Proxmox LXC container** using systemd and apt. The server can be installed on a conventional VM as well; Docker Compose is not required. The current executable profile is one Master with an embedded SQLite database on the same host.

### Before initial installation

- Run Setup from a trusted administrator workstation with Go 1.23 or later. Keep the local Setup process open for the entire operation; the browser UI binds only to loopback.
- Prepare a Debian 13 target with SSH reachable, systemd, apt, a working root login or non-interactive sudo, and persistent local storage for /var/lib/euryphos.
- Permit the target to reach the pinned GitHub source archive and the configured Debian APT repositories over verified HTTPS. Setup checks both before approval.
- Verify that the workstation can reach the target SSH address and that the SSH host-key fingerprint can be verified through a trusted, separate channel.
- Restrict inbound access to the current Master listeners (TCP 80 and 8080) to trusted management/application networks. Do not publish these HTTP listeners directly to the internet.

### After installation

- Confirm the euryphos.service systemd unit is active and the local API health endpoint reports healthy before onboarding agents.
- Create and securely record the first primary administrator during Setup. Use individual accounts thereafter; do not share operator credentials.
- Create a verified SQLite backup and copy it off the target host. A backup on the same CT/VM storage does not protect against storage loss.
- Record the server hostname/IP, SSH port, listener ports, deployment ID, current release version and backup location in the customer's operations records.

### Before upgrades or recovery

- Schedule a maintenance window and warn administrators that the Master service may restart and agent/job delivery may pause.
- Verify off-host copies of the SQLite database backup and protected server configuration, sufficient free disk space, working SSH/sudo access and signed APT repository availability.
- Use workstation Setup to inspect, plan, approve and execute only the supported single-node Master + embedded SQLite upgrade. Reconnect with fresh SSH authentication for execution or reconciliation after Setup is restarted.
- Never rerun an uncertain upgrade automatically. Reconcile the remote state first; unexpected configuration drift, backup problems or ambiguous health results require manual review.
- Test upgrades, restores and failure recovery on a disposable Debian 13 system before using them on a production server.

### Current deployment boundary

Native Master HTTPS/TLS, service certificates and internal mTLS, NATS runtime integration, remote SQL Server, multi-node orchestration and distributed Master/HA are not implemented. The current server does not offer a secure TLS listener by default. Keep it on a trusted private network or behind an independently secured network boundary until the certificate and trust work is complete. The multi-node capability report in Setup is informational only; it does not enable remote component changes.

## Technology and product constraints

- Go implementation; no Python or Rust runtime/dependency.
- Embedded SQLite by default, with a deliberate database abstraction and future external backend.
- Server and endpoint agent are separate repositories.
- Native systemd deployment on Debian 13 is the initial server target.
- No Docker Compose requirement.
- Euryphos itself is intended to be free. Optional customer-provided infrastructure and third-party software may have their own costs and licenses.
- Keep the product and documentation compact, preserve customer data across upgrades, and prioritize bounded resource use and truthful operational status.

## Workstation-driven Setup

A new deployment is started **from an administrator workstation**, not by browsing to an unconfigured Master. No Euryphos service, Master URL or HTTPS certificate needs to exist on the target yet.

From the repository root, run:

```bash
go run ./cmd/euryphos-setup
```

The local Go application (Go 1.23 or later on the workstation) starts a browser-based wizard on a random `127.0.0.1` port and opens the default browser. Use `go run ./cmd/euryphos-setup --no-browser` to print the URL without launching a browser. The local UI binds only to loopback and is not exposed on the LAN; keep the terminal running while Setup is open.

The wizard asks for the remote Debian server's hostname/IP, SSH port, username and authentication method (password, workstation private-key file or SSH agent). It connects directly over SSH, shows an unknown host-key fingerprint for out-of-band verification, and saves an explicitly approved key to the workstation's `~/.ssh/known_hosts`. A changed or mismatched key is rejected. The target account must be root or have non-interactive sudo access. AD-style usernames (UPN or `DOMAIN\\user`) are accepted when the target's SSH/PAM authentication is configured to validate them. GSSAPI/Kerberos and Microsoft Entra/Azure-specific SSH authentication are not implemented by this Setup client.

The target must be Debian 13 with an SSH server already installed, running and reachable, plus systemd, apt and root/non-interactive sudo. It does **not** need a desktop, browser, Go, Euryphos or a pre-existing HTTPS endpoint. The workstation and target need network access to GitHub/package repositories for this initial source-build path.

When SSH inspection detects an existing Euryphos installation, Setup offers **Inspect deployment manifest (read-only)** instead of the clean-install path. It reads `/var/lib/euryphos/deployment/manifest.json` over the verified SSH session without requiring Master HTTPS. Before displaying it, Setup checks for symlinks and non-regular paths, verifies the `euryphos:euryphos` ownership and private file/directory permissions, enforces a 1 MiB limit, and validates the versioned schema and supported Basic single-node Master + SQLite profile. The screen shows node identity, addresses, platform, roles, management metadata and installed components. Unsupported or malformed layouts fail closed. This is inspection only; it does not upgrade, repair, reconfigure or restart the server.

The current executable profile is **Basic: Master + embedded local SQLite**. Before installation, Setup measures cgroup-aware CPU/memory, `/var/lib` disk capacity, TCP 80/8080 availability and GitHub access. CPU/RAM/disk shortfalls are warnings using the installer's baselines; occupied service ports or no GitHub path block the operation. **Check package mirrors and generate plan** downloads the installer from a pinned commit, checks the exact source-archive endpoint on the target (HTTPS when `curl` is available; otherwise reports TCP-only reachability), and checks configured Debian APT repositories by downloading signed indexes into isolated temporary index/cache directories with APT update hooks disabled. This check does not install packages or modify the system APT index. Review then displays the target, planned actions, source commit and installer SHA-256 digest. Approval is tied to that exact plan, expires after 15 minutes, rechecks ports/source access/package mirrors, and executes the same installer bytes held in memory. This pins the Euryphos installer/source revision but does not snapshot-pin Debian package versions; the installer installs the versions offered by the configured repositories at execution time. Setup refuses to overwrite an existing Euryphos installation. The installer performs the actual package installation, builds the Master, creates/preserves the manifest at `/var/lib/euryphos/deployment/manifest.json`, and is health-checked over SSH. Setup then creates the first primary administrator through the Master’s localhost-only bootstrap API. The Main Server no longer hosts the initial administrator Setup page.

**Custom layout is disabled.** NATS, remote SQL Server, multi-Master and additional-node deployment remain unavailable until their runtime, installer, trust, health-check and rollback support exists. Certificate upload/self-signed certificate provisioning and the Master HTTPS/TLS listener are also not implemented yet. SSH protects the workstation-to-target bootstrap channel; it does not mean the installed Main Console has HTTPS. Do not expose the current HTTP listeners directly to an untrusted network.

## Main Server → Maintenance

The always-running Main Server has a separate **Maintenance** navigation area; server administration is not presented as a fleet **Access** page. Maintenance → Accounts supports local account listing and creation, administrator/enroller role changes, enable/disable, administrator-driven password resets and self-service password change. The primary administrator cannot be disabled or demoted. Role and password changes revoke the target's active browser sessions; account mutations are audited.

When the primary administrator is locked out, the host administrator can run the installer's `reset-password` action from an interactive root terminal. It securely prompts twice, updates the primary account's password verifier, revokes that account's sessions and audits the reset without restarting Euryphos or purging data. This recovery path is also explained on the login page.

Maintenance → Database displays SQLite storage/WAL details and row counts, runs quick/full integrity and foreign-key checks, runs `PRAGMA optimize` with a passive WAL checkpoint, and creates consistent SQLite snapshots. Backups are verified read-only, checked for required Euryphos tables and an active administrator, SHA-256 hashed, stored with private permissions and audited. They can be downloaded for off-host storage. Restore is a host-installer operation rather than an in-process web action: the installer stops the service, requires explicit typed confirmation, creates a verified pre-restore snapshot, validates the selected backup, replaces the database, checks health after restart and automatically restores the pre-restore snapshot if the local health probe fails. The UI gives the exact command for each backup. Keep another copy off-host; same-CT backups do not protect against host/storage loss.

Maintenance → Settings exposes the online/offline grace period and overdue-job stale threshold as live controls; validated changes apply immediately and are audited. Environment-variable overrides are shown as read-only. Persisted defaults for retention, scheduled database tasks, agent check-in, job timeouts and retry limits are labeled planned/read-only until their runtime consumers are implemented. Maintenance also has a read-only view of the Master-held deployment manifest and node/component inventory, and an audit view filtered to server-maintenance events. The existing fleet audit remains separate.

Still dependency-gated: certificate inventory/renewal and TLS status need the PKI/TLS runtime; privileged start/stop/restart controls need a narrowly scoped host helper and service allowlist; multi-node orchestration and authorized Maintenance launch remain P1.5.5–P1.5.6 work. P1.5.4 upgrade execution is limited to the supported single-node Master + embedded SQLite profile and has not yet been live-validated against a customer deployment. Repair, reinstall, reconfiguration and node operations remain unavailable. The UI does not offer arbitrary shell/SQL commands or pretend those unavailable operations exist.

## Master-held cluster manifest and remote updates

The Master is the source of truth for deployment layout. Its versioned manifest records deployment/node identity, hostnames and addresses, platform, roles, component state/version and non-secret remote-management metadata. It never stores passwords, SSH private keys, session cookies or reusable credentials.

The server also exposes an authenticated read-only endpoint, `GET /api/v1/deployment/manifest`, but the clean-install Setup flow does not depend on it or on Master HTTPS. The workstation connects to the host over SSH first. The manifest's initial schema/profile represents the currently implemented single-node Master + SQLite deployment.

`scripts/cluster-update.sh` remains an interim command-line helper for an **already-running** single-Master deployment. It currently retrieves the manifest through the Master HTTPS API and therefore requires a valid, workstation-trusted HTTPS certificate (or a correctly installed customer CA trust chain) before it can connect. It is not the clean-install bootstrap path and it does not provide multi-node updates. The workstation Setup application is the intended basis for later manifest-driven reconfiguration and cluster upgrades over authenticated host-management connections.

## Current server capabilities

The current server includes:
- Individual administrator/enroller accounts and password authentication.
- Device enrollment, approval, revocation and duplicate review/merge.
- Device inventory ingestion, latest state and history.
- Static and rule-based groups.
- Typed job queue, claim tracking, result reporting and overdue-job review.
- Audit logging and initial browser views for Overview, Devices, Groups, Jobs and Audit.
- SQLite-backed server configuration settings and initial retention/maintenance configuration defaults.
- Debian 13 systemd installer and upgrade path with SQLite backup and rollback safeguards.

The endpoint agent currently collects system, network, storage, service and software inventory on supported Linux and Windows platforms. It uses HTTP heartbeat and job polling and has an initial typed service-control executor.

## Important limitations

The following are not yet implemented or production-qualified:
- Existing-deployment planning/approval and the P1.5.4 single-node upgrade executor/reconciliation are implemented only for the supported Master + embedded SQLite profile. The executor requires fresh SSH authentication, checks the approved source/installer digest, verifies a separate root-only configuration backup, validates service/API/web/SQLite postconditions and journals each operation step. Interrupted runs require explicit reconciliation and are never blindly repeated. Old P1.5.3 approvals without the new target/listener/config binding are cancelled and require a new plan. No SSH credentials or installer bytes are stored in the workstation journal. A live customer upgrade/rollback drill remains necessary before production validation. Repair/reinstall, reconfiguration, node expansion, multi-component orchestration and multi-node upgrades remain unavailable.
- Remaining Main Server → Maintenance dependencies: certificate/PKI/TLS lifecycle, narrowly allowlisted systemd service controls and launching workstation Setup for existing-deployment lifecycle operations. Database checks/optimization/manual verified backups and host-side restore, validated settings, read-only deployment status and Maintenance audit filtering are implemented for the current SQLite single-Master profile.
- Certificate upload/generation/renewal, Master HTTPS/TLS, internal service mTLS and secure node enrollment.
- NATS integration and persistent agent connections.
- Remote SQL Server database backend.
- Scheduled SQLite maintenance, retention purge and archive/offload workflows (separate P4 work); current Maintenance exposes operator-triggered integrity checks, optimize/passive checkpoint and verified backups.
- Complete job execution/recovery safety and real end-to-end platform qualification.
- Patch discovery/deployment, software deployment and configuration enforcement.
- Performance telemetry ingestion, rollups and UI.
- Production-grade RBAC/MFA/SSO, security review, scale and failover qualification.
- Qualified Windows agent service/installer, signed release/update lifecycle and later native macOS agent.

Do not interpret a queued job as completed work, an agent heartbeat as proof of current inventory, or a process starting as proof that an upgrade succeeded.

## Documentation guide

Use [PROJECT_HANDOFF.md](docs/PROJECT_HANDOFF.md) for the canonical product context, architecture, current implementation facts and engineering constraints. Use [IMPLEMENTATION_BACKLOG.md](docs/IMPLEMENTATION_BACKLOG.md) for the consolidated list of work still required and its dependencies. A later implementation plan can select a bounded set of backlog items and deliver them in independently testable increments.
