<div align="center">

# Euryphos

### Fleet visibility. Controlled operations.

A Go-based systems-management platform for discovering, understanding, and safely managing Linux and Windows endpoints.

[![Server CI](https://github.com/gitarman94/Euryphos/actions/workflows/go.yml/badge.svg?branch=main)](https://github.com/gitarman94/Euryphos/actions/workflows/go.yml)

[Server](https://github.com/gitarman94/Euryphos) · [Endpoint agent](https://github.com/gitarman94/Euryphos-Agent) · [Engineering handoff](docs/PROJECT_HANDOFF.md)

</div>

> [!WARNING]
> **Early development — not production-ready.** The server has been installed and health-checked in a Debian 13 Proxmox LXC test container. The endpoint agent has not yet completed a real server-to-agent deployment test. Do not use Euryphos for unattended patching or security-critical fleet operations.

## Server installer experience and inter-service trust

The planned installer launches a temporary browser-based **Setup UI** for granular initial installation and deployment configuration. It works in headless environments: the installer prints a setup URL for access through the Proxmox console or an SSH tunnel. The Setup UI closes after initial setup. Ongoing administration is provided separately by Server → Maintenance in the always-running Main Server UI. Equivalent command-line options remain available for unattended automation; a desktop GUI on the server itself is not required.

- **Basic / all-in-one:** installs Master + local SQLite + local NATS on one host.
- **Custom:** lets the customer place Master, NATS and the database independently. It asks for the hostname/FQDN or IP and port of every remote service, verifies DNS/connectivity/TLS before activation, and writes protected service configuration. Each remote role is installed/configured on its own host; the Master installer does not silently SSH into other machines or copy private keys to them.
- **External database:** the customer installs and licenses the selected database. SQL Server is the leading candidate, but remote database support is not available until a non-SQLite backend is implemented. The installer must not present it as operational before then.
- **NATS placement:** local on the Master host or remote/clustered, with the customer-facing connection URL, internal cluster routes and TLS settings configured separately.

For custom deployments, Euryphos will establish a private service trust domain. The public CA certificate is distributed to participating service nodes, but the CA private key stays protected at the designated trust authority. Each Master/NATS/database service receives its own private key and role-specific certificate; private keys are never shared between hosts. Internal Master↔NATS and NATS cluster connections require mutually authenticated TLS. Database connections require TLS with server certificate/hostname validation and separate least-privilege database authentication. SQL Server's TLS setup is not assumed to provide mutual client-certificate authentication.

Agent/device identity uses a separate device trust domain from server-to-server service certificates. The Euryphos data-encryption certificate is separate again. This prevents one shared server certificate from becoming a fleet-wide credential and separates the consequences of certificate compromise.

**Implementation status:** the current installer still installs only the all-in-one SQLite-based Master. The temporary Setup UI, persistent Server → Maintenance area, Basic/Custom browser wizard, remote NATS configuration, external database adapter, service CA issuance/join/renewal, and role-specific installation are planned work and must not be advertised as available yet.

## Modular deployment profiles

Euryphos is designed as three independently configurable roles: **Master** (web/API, authorization, policies and job orchestration), **Database** (durable system state), and **NATS** (live agent connections and message routing). They are logical modules/services, not three mandatory physical servers.

- **All-in-one:** Master + embedded SQLite + NATS on one VM. This is the default and simplest installation; no separate database server is required.
- **Split database:** Master + NATS on one host, with a customer-provided network database engine on a separate database VM. SQLite remains a local-file database and must not be placed on a shared network filesystem. Microsoft SQL Server is the leading external-backend candidate; it is not currently implemented or bundled, and the customer supplies, installs, secures and licenses it.
- **Separated scale/HA:** Master application instances, NATS cluster nodes and the database run independently on appropriately sized hosts/services. This requires an external network database, distributed-safe scheduling/locking, shared durable state and tested failover. The current SQLite-only implementation cannot run multiple active masters against one database.

The Euryphos product remains free; optional external database software is not bundled or licensed by Euryphos. Customer-installed database licensing and infrastructure are the customer's responsibility. The server must expose a consistent data-access layer so the all-in-one SQLite mode and future external database mode use the same application services. Database connection credentials, TLS material and bootstrap connection settings belong in protected server deployment configuration, not the `server_config` table, because the application must connect before it can read that table.

The current code supports SQLite only. Although it uses Go's `database/sql` package, its schema and many queries use SQLite-specific syntax. External database support requires a deliberate dialect-aware schema/query implementation, integration tests and backup/restore procedures; changing only the connection string or driver is not sufficient.

## Setup UI and Main Server Maintenance

Euryphos separates deployment lifecycle operations from ongoing server operations. **Setup is invoked when the deployment itself must be installed, reinstalled, expanded, reconfigured or upgraded. Main Server → Maintenance is always available while the Main Server is running.** Neither belongs inside the endpoint/fleet workflows.

### Setup UI — deployment lifecycle

Setup is an on-demand browser-based workflow launched by the installer or explicitly by an authorized operator. It is used for:
- Initial installation and Basic or Custom deployment selection.
- Reinstalling or repairing Euryphos-managed server components.
- Adding/removing server nodes, expanding capacity, changing cluster membership or role placement.
- Changing deployment configuration, network endpoints, trust relationships and component topology.
- Coordinating upgrades of Euryphos server components and dependencies, including Master and NATS when integrated and supported.
- Importing customer certificates or generating an internal self-signed Euryphos service CA and initial role certificates.
- Validating component compatibility, dependencies, connectivity and certificate trust before activating changes.
- Creating the first primary server administrator on a new installation.

Setup is not a continuously running service. The installer or Main Server → Maintenance launches a temporary Setup workflow for the selected lifecycle operation. It runs only for the duration of that operation and closes when complete. Re-entering it requires an explicit, authorized action. A deployment change must never silently overwrite existing configuration.

For upgrades, Setup must inspect the current deployment and selected target versions; check the compatibility of the Master, messaging, database adapter/schema and other affected components; identify required backups, ordering and downtime; show a review/approval plan; stage compatible components; perform coordinated upgrades; run health and connectivity checks; and roll back safely when activation checks fail. The workflow must support upgrading one component or a coordinated set while preventing unsupported version combinations. Customer-managed external database engine upgrades remain under the customer's database change process; Euryphos Setup may coordinate only Euryphos-owned schema/adapter compatibility work that is actually implemented.

Setup works in headless environments: the installer prints a local setup URL for access through the Proxmox console or an SSH tunnel. When launched from Server → Maintenance, it opens a temporary, scoped setup session. The temporary listener is stopped after the operation. It must not be exposed as an unauthenticated public service.

### Main Server — ongoing maintenance

The always-running Euryphos Main Server provides a persistent **Server → Maintenance** area in its normal web UI. It is the day-to-day place for managing the running Euryphos installation:
- Server certificate inventory, upload/replacement, renewal, expiry monitoring and trust status.
- Ongoing server administrator/enroller account creation, disablement, role changes and password reset/recovery.
- Server service health and approved start/stop/restart/reload operations.
- Database health, backup/restore, integrity checks, retention and routine maintenance.
- Server settings, operational status, component connectivity and audit history.
- Launching a Setup workflow for reinstall, repair, cluster expansion, topology changes or coordinated component upgrades.

These functions remain available through the Main Server while it is running. The Maintenance UI does not itself replace Setup's deployment orchestration. It can initiate a lifecycle operation and hand it to the temporary Setup workflow.

Password recovery must also have a documented host-administrator break-glass path for cases where the web session cannot be authenticated. Certificate replacement and renewal are handled in Maintenance; Setup handles initial trust creation and topology-level trust changes. Certificate workflows must validate key/chain match, SAN/EKU, trust and expiry, stage replacements safely, test affected services and roll back if verification fails. Private keys must never be displayed or exported.

### Main Console — fleet management

The ordinary Main Console remains focused on the managed environment:
- Device inventory, discovery, groups and policies.
- Fleet jobs, command dispatch, execution results and approvals.
- Endpoint connection status, performance and operational reporting.
- Device lifecycle and fleet audit.

The Main Console must not mix server maintenance operations into device pages or fleet workflows. Server management belongs in its own clearly separated Server → Maintenance area, served by the always-running Main Server.

**Current implementation is transitional:** first administrator setup is currently served by the main server's /setup route; ongoing user creation/reset controls currently exist under Access; and the installer has a CLI password-reset action. The temporary Setup lifecycle workflow, persistent Server → Maintenance area, coordinated component upgrade/reconfiguration orchestration and certificate-management UI are not yet implemented as described here.

## What it is

Euryphos is being built to provide one reliable view of an organization's managed computers, followed by controlled, auditable operations across individual devices, groups, or the fleet.

The product is designed around a simple lifecycle:

**Discover → Inventory → Search → Target → Approve → Dispatch → Execute → Verify → Audit**

A queued job is not a completed action. Euryphos must distinguish delivery, execution, verification, and failure instead of presenting optimistic status.

## Architecture

Euryphos is intentionally split into two small Go projects:

| Component | Responsibility |
| --- | --- |
| **[Euryphos server](https://github.com/gitarman94/Euryphos)** | Central API, SQLite persistence, browser console, fleet and job control |
| **[Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)** | Separately installed endpoint client, native inventory providers, typed endpoint actions |

The server does not need to open inbound management ports on every computer. Agents initiate authenticated outbound connections to the server.

**Technology decisions:** Go for both components; embedded SQLite on the server; native systemd service in the Debian 13 Proxmox LXC deployment. No PostgreSQL, Docker, Compose, Python, or Rust runtime is required.

## Current capabilities

### Server

- Individual administrator and enrollment-only user accounts, with salted Argon2id password verifiers. Existing PBKDF2 verifiers are upgraded after successful authentication.
- Current transitional code serves first-run administrator creation from the main server's `/setup` route while the account database is empty. Target: first primary administrator creation moves to Setup during initial deployment; ongoing account provisioning and password reset/recovery move to the persistent Server → Maintenance area.
- Per-device enrollment credentials; the server stores only each device token hash.
- Pending device approval, identity, revocation, and duplicate review.
- Device inventory API with latest snapshots and change history.
- Normalized system, network, storage, service, and software records.
- Static and rule-based device groups.
- Typed job queue, delivery claims, result reporting, and overdue-job review.
- Initial service-control workflow and operational audit log.
- Browser views for Overview, Devices, Groups, Jobs, and Audit.

### Endpoint agent

The agent currently collects and uploads five inventory categories:

| Category | Current collection |
| --- | --- |
| **System** | OS and host identity, hardware/BIOS, CPU model and core counts, memory facts where exposed, uptime where exposed, root-volume capacity, timezone, and selected platform facts |
| **Network** | Interfaces, addresses, MAC addresses, DNS, gateway, and available DHCP details |
| **Storage** | Physical disks and mounted volumes, capacity, free space, model/serial data where available |
| **Services** | Linux systemd services or Windows services and their current/configured state |
| **Software** | Linux DPKG/RPM/pacman packages or Windows machine uninstall-registry entries |

Full inventory is sent after enrollment/approval and then on a 15-minute default interval. A server-requested `inventory.refresh` triggers an immediate upload. A lightweight heartbeat and job poll run every 30 seconds by default.

The current agent has an initial typed service-control executor. Most other management actions are not implemented.

## Configurable operation and scale direction

Server-wide operating settings are persisted in SQLite's `server_config` table and exposed through the authenticated administrator settings API. The initial default for historical-data retention is 90 days; administrators can change it (for example, to 45 or 60 days). Services and scheduled tasks must consume settings through one validated Go configuration service rather than hard-coded values. Defaults are seeded on schema initialization, and upgrades preserve customer overrides.

Retention applies to historical records, not current device identity or current inventory. Open alerts and active jobs are retained. Customers may define archive/offload jobs for older records; purge must wait until an archive has been written and verified when an offload workflow is configured. Without an offload workflow, expired historical records are purged in bounded batches.

The long-term scale design uses NATS Server as the endpoint connection and message-routing tier rather than building a custom socket-gateway farm. Agents initiate persistent outbound authenticated NATS connections (TLS or secure WebSocket) to the customer-facing connection service, normally on TCP 443. A single NATS process can start alongside the Euryphos master on the same host; larger installations can expand to a NATS cluster. Euryphos stores jobs and policies durably in its database; NATS Core messages notify connected agents, while reconnect synchronization recovers work missed during disconnection. NATS Server is Apache-2.0 licensed. The 300,000-connection target requires measured sizing and failover tests; it is not a current capacity claim.

Built-in database maintenance and health monitoring will cover query-planner optimization, WAL/checkpoint monitoring, bounded retention cleanup, integrity checks, database-size and write-contention metrics, and conditional space reclamation. These capabilities are being implemented incrementally and are not all available today.

## Important limitations

The five inventory categories above are real agent collection and upload paths, but they are not a complete inventory of every system fact. Provider coverage varies by operating system and permissions. Missing, unsupported, or unavailable facts must not be interpreted as zero or as a successful empty result.

**Performance monitoring is not implemented yet.** The current system inventory includes hardware capacity facts such as CPU model/core counts and total/available memory; it does not provide CPU utilization history, memory pressure trends, disk I/O rates, network throughput, or process-level monitoring. A separate, bounded telemetry pipeline and Performance UI are planned.

Also not production-ready:

- Real Linux agent install/upgrade/uninstall qualification; Windows installer and native service integration; signed, versioned releases.
- Real-platform server/agent end-to-end qualification.
- Patch discovery and installation.
- Software deployment and configuration enforcement.
- Enterprise identity controls such as RBAC, MFA, and SSO.
- Full security review, scale testing, and operational recovery qualification.

A server action being accepted or displayed does not prove that an agent executor exists. Unsupported actions must report that they are not implemented.

## Server installation

The first deployment target is a **Debian 13 Proxmox LXC container** with systemd. The installer supports Linux amd64 and arm64. The target setup experience is a separate browser UI launched by the installer and kept available as a separate service after installation.

Run inside the container as root. The installer builds the Go server from the current public source and preserves the SQLite database during an upgrade:

```bash
apt-get update && apt-get install -y ca-certificates curl && curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- install
```

Current implementation note: first-run administrator creation is still served by the main server's `/setup` route and administrator passwords can currently be reset from Access or the installer CLI. The target design replaces these transitional paths with an install-only Setup UI and a persistent Server → Maintenance area in the always-running Main Server. Setup provisions the first primary administrator and then closes; subsequent administrator account creation and password resets/recovery belong to Server → Maintenance. New passwords remain salted Argon2id verifiers, never reversible encryption.

The installer supports the following command-line actions. Run all commands inside the Debian 13 CT as `root`. The installer requires an interactive terminal for password reset, destructive purge confirmation, and normal upgrade approvals.

| Command | Purpose | Data impact |
| --- | --- | --- |
| `install` | First installation. This is also the default action if no action is supplied. | Creates the service, configuration, and SQLite database location. |
| `upgrade` | Stage and activate a newer server build. | Preserves the existing configuration, accounts, sessions, devices, inventory, jobs, and audit history. Creates a verified SQLite backup before activating the new release. |
| `reset-password` | Interactively replace the primary administrator password. | Preserves all data. Revokes that administrator's active browser sessions; does not restart the service. |
| `uninstall` | Remove the server binaries and systemd service. | Preserves configuration, accounts, device credentials, database, backups, and the service account. |
| `uninstall --purge` | Remove the server and all local Euryphos data. | Deletes the configuration, SQLite database, backups, and service account after an explicit typed confirmation. |
| `reinstall --preserve-data` | Reinstall/upgrade the server software without resetting the database. | Preserves all existing data and accounts. Does not issue a recovery code or reset passwords. |
| `reinstall --purge` | Delete the existing installation and perform a clean install. | Destructive: removes the configuration, database, backups, and service account before installing. Requires explicit typed confirmation. |

#### Installation commands

For the current untagged development build, build from GitHub source:

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- install
```

For a published release (once release assets are available), omit `EURYPHOS_SOURCE_BUILD=1`:

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- install
```

Upgrade an existing installation using the current source:

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- upgrade
```

Reset the primary administrator password if it is forgotten:

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- reset-password
```

Remove only the application and service while retaining its data:

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- uninstall
```

Completely remove Euryphos and its local data (irreversible):

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- uninstall --purge
```

Reinstall the software while preserving the existing database and configuration:

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- reinstall --preserve-data
```

Completely erase the existing installation and perform a clean install:

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- reinstall --purge
```

#### Installer environment switches

| Variable | Accepted value / default | Effect |
| --- | --- | --- |
| `EURYPHOS_SOURCE_BUILD` | `1` / default `0` | Builds the server from the current public GitHub `main` source. Requires Go 1.23 or later. Without this switch, the installer downloads a published GitHub release and its checksum assets. |
| `EURYPHOS_VERSION` | Release tag / unset | Selects a specific published release tag instead of the latest release. Applies to release-download mode; it is not used to select a source commit. |
| `EURYPHOS_CONFIRM_UPGRADE` | `1` / default `0` | For controlled non-interactive automation, approves both upgrade confirmation stages. Use only when the maintenance window and brief service interruption are already authorized. |
| `GITHUB_TOKEN` | Token / unset | Optional GitHub token used for API and release/source downloads, for example when authenticated access or higher API limits are needed. Do not place the token directly in a shared command or commit it to a file. |

Environment variables are set before the installer command, as shown in the source-build examples. The action and its flags are passed after `bash -s --`.

**Current password recovery:** there is no main-console password recovery flow. An operator with root access to the Debian CT can currently run `reset-password`; it prompts twice without echo and updates the primary admin without restarting the service. This CLI recovery path is transitional. The target browser-based reset/recovery function belongs in the persistent Server → Maintenance area, with host-administrator authorization for break-glass recovery. It must not be mixed into the fleet-management pages.

**First administrator:** current builds still use the main server's `/setup` page. The target installer will launch the temporary Setup workflow, where the first trusted operator creates the primary administrator. Bootstrap account creation is available only while no administrator exists and closes after successful creation.

The installer runs a read-only operating-system and resource pre-flight before package changes. The pre-flight reports CPU, memory, and disk capacity; warnings do not automatically block a small test deployment. The installer targets Debian 13 with systemd on Linux amd64 or arm64.



**Enterprise upgrade maintenance:** an existing-server upgrade has two approvals at distinct stages. First, the maintenance impact review approves pre-flight, dependency installation, download, build, and staging. After the release is built and verified, a second prompt appears immediately before service interruption; approving it authorizes the final SQLite backup, release activation, and restart of only `euryphos.service`. Declining the second prompt leaves the current service running and the verified release staged for a later maintenance window. The API and web UI are briefly unavailable during the one service restart. The installer never reboots the Debian container or Proxmox host; if Debian reports that a reboot is required, it displays the reason and the manual `systemctl reboot` command for a separately scheduled maintenance window. Browser sessions are stored in SQLite and should survive a service restart. For explicitly approved unattended change control, set `EURYPHOS_CONFIRM_UPGRADE=1`; this acknowledges both approval stages.

### Initial sizing guidance

| Resource | Small test baseline | Recommended starting point |
| --- | ---: | ---: |
| CPU | 2 vCPU | 4 vCPU |
| RAM | 2 GiB for source-build testing | 4 GiB |
| Disk | 10 GB total / 5 GB free | 20 GB total / 10 GB free |

These are initial test figures, not a fleet-capacity guarantee. Actual requirements depend on endpoint count, inventory volume, collection cadence, history retention, and job concurrency. The installer uses decimal GB for disk thresholds, matching Proxmox disk allocations. If the LXC memory cgroup limit is not exposed, visible RAM is reported as informational rather than counted as a resource warning; minimum CPU, RAM, and disk shortfalls remain warnings.

### Secure access

The server uses two **IPv4-only** listeners: **web UI on TCP 8080** and **agent/API on TCP 80**. It does not bind the IPv6 stack or print IPv6 access URLs. Agents should use `http://<server-host>` as their server URL; `/api/health` is available on the API listener. The browser console at `http://<server-host>:8080` sends authenticated API requests to port 80, with credentialed CORS restricted to the same hostname and configured UI port.

### Password storage and database protection

Euryphos stores account password verifiers in the SQLite `users.password_hash` column. New passwords use **Argon2id** with a unique 16-byte cryptographically random salt, a 32-byte derived verifier, and the OWASP baseline parameters of 19 MiB memory, 2 passes, and 1 lane. The stored PHC string includes the algorithm, version, parameters, salt, and derived verifier. Passwords are never stored in plaintext or encrypted reversibly. Existing PBKDF2-HMAC-SHA256 verifiers (600,000 iterations) remain valid; after a successful sign-in or enrollment authentication, Euryphos upgrades that account's verifier to Argon2id without requiring a password reset.

New and reset passwords require at least 15 characters, supporting long passphrases without composition rules. This follows the NIST SP 800-63B-4 minimum for single-factor passwords. Existing accounts are not locked out by this policy change; their stored PBKDF2 verifier is upgraded when they next authenticate.

**The SQLite database is not encrypted by the application.** On Unix, Euryphos creates the data directory with mode `0700`, the database file with mode `0600`, and the systemd service runs with `UMask=0077`. These controls restrict local access but do not encrypt a powered-off disk or copied backup. For deployments requiring encryption at rest, use encrypted Proxmox host storage (for example, LUKS-backed storage) and an encrypted, access-controlled backup destination. Keep encryption keys separate from the data they protect.

Argon2id is selected in line with OWASP's general recommendation. This implementation is **not FIPS 140 validated** and must not be represented as FIPS compliant. A deployment with a formal FIPS requirement needs a separately validated cryptographic module and an approved password-hashing configuration before production use. Euryphos is still early development and has not completed a full security or compliance assessment.

The installed default is `EURYPHOS_COOKIE_SECURE=true`. Authenticated browser sessions require HTTPS. Configure a trusted HTTPS reverse proxy before normal use or external exposure. For temporary isolated-LAN testing only, `EURYPHOS_COOKIE_SECURE=false` permits HTTP cookies; do not expose that configuration to untrusted networks. Do not expose either raw HTTP listener directly to the public internet.

## Enrolling computers

The server does not discover or install agents automatically. Each endpoint needs a separately installed Euryphos-Agent and an account with the `admin` or `enroller` role. Current builds create reusable enrollment-only accounts from Access; target separation moves ongoing server account provisioning to Server → Maintenance, leaving fleet pages focused on device management. Agent enrollment creates a pending device; an administrator must approve it before the endpoint's normal heartbeat and inventory operations are accepted.

The [agent repository is public](https://github.com/gitarman94/Euryphos-Agent). Its Linux installer prompts for the API URL, username, and hidden password. Credentials are used only for the enrollment request and are not written to the endpoint configuration. The server issues a unique per-device credential, and only that device credential is retained. Repository CI passes, but the installer and agent have not yet been qualified on a real endpoint; no versioned release has been published, and there is no Windows installer/service yet. See the agent [README](https://github.com/gitarman94/Euryphos-Agent) and [project handoff](https://github.com/gitarman94/Euryphos-Agent/blob/main/docs/PROJECT_HANDOFF.md) for current installation steps and limitations.

## Project status and next work

The next integration milestone is to enroll a real Linux endpoint, approve it, verify all five inventory categories in the server and browser console, and exercise one safe typed job. Repeat the workflow on Windows before claiming platform support.

After that, priorities include reliable job recovery, read-only patch discovery, endpoint installers, and the separate performance-telemetry pipeline. Performance charts will be added only after the agent collects timestamped samples and the server stores and serves them with bounded retention.

For verified source state, architecture decisions, validation evidence, and the prioritized implementation sequence, see the **[Project Context and Continuation Handoff](docs/PROJECT_HANDOFF.md)**.
