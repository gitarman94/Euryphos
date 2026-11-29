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
| **Setup** | On-demand deployment lifecycle: initial installation, reinstall/repair, expansion, topology/configuration changes and coordinated Euryphos component upgrades. |
| **Main Server → Maintenance** | Persistent administration of the running Euryphos server. Account creation, role/enablement, administrator-driven password resets, authenticated self-service password changes and audit navigation are implemented; forgotten-password recovery, certificates, service controls, database/backup operations and Setup launch remain future work. |
| **Main Console** | Fleet management: endpoint inventory, groups, policies, jobs, endpoint status, performance and fleet reporting. |

Setup is not the maintenance console and is not a permanent daemon. It is invoked for a specific deployment lifecycle operation, performs validation and controlled changes, records the outcome, and exits. It can be launched during initial installation or explicitly from the Main Server's Maintenance area. The Main Server remains running and provides the persistent Maintenance experience.

The first primary administrator is created during initial Setup. Subsequent administrator creation, role/enablement changes, administrator-driven resets and authenticated self-service password changes belong in Main Server → Maintenance. Self-service changes require the current password, enforce the 15-character minimum, revoke all active sessions and require a new sign-in. Forgotten-password recovery is not implemented; the host-administrator `reset-primary-password` CLI remains the break-glass path when the browser session is unavailable.

## Deployment architecture

The server is designed around three logical roles. They may run together or be placed on separate hosts:

- **Master:** web/API, authentication and authorization, policies, orchestration, reporting and the operator interfaces.
- **Database:** durable application state, inventory, jobs, users, sessions, audit and telemetry.
- **NATS:** persistent endpoint connectivity and message routing.

The intended default is an all-in-one deployment: Master + embedded SQLite + local NATS. A custom deployment can separate supported components and specify remote hostnames/IP addresses, ports and trust settings. A role is not offered as operational until its implementation is available.

**Current implementation supports SQLite only.** SQLite is the embedded all-in-one database and must remain a local file; it is not a shared network database. Microsoft SQL Server is the leading candidate for a future customer-provided remote database backend, but that adapter is not implemented. NATS is the selected messaging direction, but it is not yet integrated into the server or agent runtime. Current agents use authenticated HTTP heartbeat and job polling.

For internal service trust, the target supports either customer-provided PKI or an Euryphos-generated private service CA. Each service has its own locally generated private key and unique role certificate; participating services trust the CA public certificate. Master↔NATS and NATS cluster links require appropriately configured mTLS and authorization. Browser HTTPS, internal service identity, agent identity and telemetry data-encryption certificates are separate purposes. Private keys must not be copied between hosts or exposed in the UI.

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

The current executable profile is **Basic: Master + embedded local SQLite**. Before installation, Setup measures cgroup-aware CPU/memory, `/var/lib` disk capacity, TCP 80/8080 availability and GitHub access. CPU/RAM/disk shortfalls are warnings using the installer's baselines; occupied service ports or no GitHub path block the operation. **Check package mirrors and generate plan** downloads the installer from a pinned commit, checks the exact source-archive endpoint on the target (HTTPS when `curl` is available; otherwise reports TCP-only reachability), and checks configured Debian APT repositories by downloading signed indexes into isolated temporary index/cache directories with APT update hooks disabled. This check does not install packages or modify the system APT index. Review then displays the target, planned actions, source commit and installer SHA-256 digest. Approval is tied to that exact plan, expires after 15 minutes, rechecks ports/source access/package mirrors, and executes the same installer bytes held in memory. This pins the Euryphos installer/source revision but does not snapshot-pin Debian package versions; the installer installs the versions offered by the configured repositories at execution time. Setup refuses to overwrite an existing Euryphos installation. The installer performs the actual package installation, builds the Master, creates/preserves the manifest at `/var/lib/euryphos/deployment/manifest.json`, and is health-checked over SSH. Setup then creates the first primary administrator through the Master’s localhost-only bootstrap API. The Main Server no longer hosts the initial administrator Setup page.

**Custom layout is disabled.** NATS, remote SQL Server, multi-Master and additional-node deployment remain unavailable until their runtime, installer, trust, health-check and rollback support exists. Certificate upload/self-signed certificate provisioning and the Master HTTPS/TLS listener are also not implemented yet. SSH protects the workstation-to-target bootstrap channel; it does not mean the installed Main Console has HTTPS. Do not expose the current HTTP listeners directly to an untrusted network.

## Main Server → Maintenance

The always-running Main Server now has a separate **Maintenance** navigation area; account management is no longer presented as a fleet **Access** page. Maintenance → Accounts supports local account listing and creation, administrator/enroller role changes, enable/disable, and administrator-driven password reset. The primary administrator cannot be disabled or demoted. Role changes, password resets and disablement revoke the target's active browser sessions; account mutations are audited.

The Maintenance landing page also links to the audit log. The remaining Maintenance work is not implemented yet: self-service/forgotten-password recovery, certificate/PKI lifecycle, TLS status, Euryphos service health and controls, database maintenance, backup/restore, operational settings, and deployment status/launching workstation Setup. The existing host-administrator `reset-primary-password` CLI remains the break-glass recovery path.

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
- Full Setup lifecycle workflows for existing deployments (reinstall/repair, node expansion, topology changes and multi-component orchestration), plus a durable operation journal with resume/rollback (the Basic first-install preflight, pinned plan, single approval and bootstrap path are implemented).
- Complete Main Server → Maintenance scope beyond implemented account administration and audit entry points: self-service/forgotten-password recovery, certificate/PKI management, service controls, database maintenance, backup/restore, operational settings and deployment/Setup launch.
- Certificate upload/generation/renewal, Master HTTPS/TLS, internal service mTLS and secure node enrollment.
- NATS integration and persistent agent connections.
- Remote SQL Server database backend.
- Automated database maintenance, retention purge and archive/offload workflows.
- Complete job execution/recovery safety and real end-to-end platform qualification.
- Patch discovery/deployment, software deployment and configuration enforcement.
- Performance telemetry ingestion, rollups and UI.
- Production-grade RBAC/MFA/SSO, security review, scale and failover qualification.
- Qualified Windows agent service/installer, signed release/update lifecycle and later native macOS agent.

Do not interpret a queued job as completed work, an agent heartbeat as proof of current inventory, or a process starting as proof that an upgrade succeeded.

## Documentation guide

Use [PROJECT_HANDOFF.md](docs/PROJECT_HANDOFF.md) for the canonical product context, architecture, current implementation facts and engineering constraints. Use [IMPLEMENTATION_BACKLOG.md](docs/IMPLEMENTATION_BACKLOG.md) for the consolidated list of work still required and its dependencies. A later implementation plan can select a bounded set of backlog items and deliver them in independently testable increments.
