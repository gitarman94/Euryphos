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
| **Main Server → Maintenance** | Persistent day-to-day administration of the running Euryphos server: administrator accounts and recovery, certificates, service health/controls, database operations, backups, operational settings and audit. |
| **Main Console** | Fleet management: endpoint inventory, groups, policies, jobs, endpoint status, performance and fleet reporting. |

Setup is not the maintenance console and is not a permanent daemon. It is invoked for a specific deployment lifecycle operation, performs validation and controlled changes, records the outcome, and exits. It can be launched during initial installation or explicitly from the Main Server's Maintenance area. The Main Server remains running and provides the persistent Maintenance experience.

The first primary administrator is created during initial Setup. Subsequent administrator creation, role/enablement changes and password resets belong in Main Server → Maintenance. A host-administrator break-glass recovery path must remain available if the Main Server cannot be accessed. Existing transitional account flows must not be removed until replacements are implemented and tested.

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

## Cluster manifest and remote updates

For an existing installation, first run the updated installer on the Master once so it installs the manifest API and creates the initial manifest; after that, the workstation updater can retrieve the manifest remotely. The server installer creates a versioned cluster manifest on the Master at `/var/lib/euryphos/deployment/manifest.json`. It records deployment identity, node addresses, logical roles, platform details, component versions and remote-management connection metadata. It contains **no passwords, SSH private keys, API tokens or reusable credentials**. The file is owned by the Euryphos service account and is not stored on the administrator workstation.

The authenticated, read-only API endpoint is `GET /api/v1/deployment/manifest`. Remote updater clients retrieve the current manifest from the Master over HTTPS; they do not require a local copy of the cluster layout.

A first remote updater client is available at `scripts/cluster-update.sh`. Run it from a Linux/macOS administrator workstation or WSL environment with Bash, curl, jq and OpenSSH:

```bash
bash scripts/cluster-update.sh --master-url https://euryphos.example.com --source-build --plan-only
bash scripts/cluster-update.sh --master-url https://euryphos.example.com --source-build
```

It authenticates with a current Euryphos administrator account, reads the Master manifest, shows the proposed target, requires explicit approval, and connects using the workstation's OpenSSH configuration/agent. SSH host-key verification is mandatory. The remote account must be able to perform the configured privileged operation (sudo or root). Configure SSH users, keys, proxy jumps and supported AD/Kerberos authentication in the workstation's normal SSH configuration. No remote password or private key is copied into the manifest.

**Current limitation:** this first updater supports one Debian 13 Master node only. Multi-Master/HA, NATS node upgrades, external database adapters, Windows remoting and coordinated multi-role upgrades are not yet supported and are rejected rather than partially executed. The current Master login is local-account authentication; AD/Entra ID federation and the browser-based remote Setup UI remain future work. The persistent Main Server Maintenance area is also not implemented yet.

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
- Setup lifecycle UI and deployment manifest/orchestration.
- Persistent Main Server → Maintenance area and the final separation of account-management routes.
- Certificate/PKI management, service mTLS and secure node enrollment.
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
