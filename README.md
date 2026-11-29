<div align="center">

# Euryphos

### Fleet visibility. Controlled operations.

A Go-based systems-management platform for discovering, understanding, and safely managing Linux and Windows endpoints.

[![Server CI](https://github.com/gitarman94/Euryphos/actions/workflows/go.yml/badge.svg?branch=main)](https://github.com/gitarman94/Euryphos/actions/workflows/go.yml)

[Server](https://github.com/gitarman94/Euryphos) · [Endpoint agent](https://github.com/gitarman94/Euryphos-Agent) · [Engineering handoff](docs/PROJECT_HANDOFF.md)

</div>

> [!WARNING]
> **Early development — not production-ready.** The server has been installed and health-checked in a Debian 13 Proxmox LXC test container. The endpoint agent has not yet completed a real server-to-agent deployment test. Do not use Euryphos for unattended patching or security-critical fleet operations.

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

- Individual administrator and enrollment-only user accounts, with salted one-way password hashes.
- One-time initial setup/recovery codes; only a token hash is stored and the code is consumed after one successful use.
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

The first deployment target is a **Debian 13 Proxmox LXC container** with systemd. The installer supports Linux amd64 and arm64.

Run inside the container as root. The installer builds the Go server from the current public source and preserves the SQLite database during an upgrade:

```bash
apt-get update && apt-get install -y ca-certificates curl && curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- install
```

On first installation, the installer prints a **one-time setup code** at the end. Until an administrator exists, requests to `/login` redirect to the dedicated `/setup` page. Choose **Create administrator** and enter the code to create the primary administrator username and password. After creation, `/setup` redirects to `/login`; initial setup is no longer available from the web UI. The code expires after 60 minutes and is consumed when used; only its hash is stored in SQLite. Passwords are salted and hashed, not encrypted or stored in recoverable form. An administrator can reset another user's password from Access.

The installer supports `upgrade`, `reset-password`, data-preserving `uninstall`, destructive `uninstall --purge`, and `reinstall --preserve-data`. Run `reset-password` inside the CT to set a new primary administrator password interactively. It does not restart the service; the primary administrator's active sessions are revoked and the reset is recorded in the audit log. The `reinstall --preserve-data` command reinstalls the server software and issues a fresh one-time recovery code while preserving accounts, device records, inventory, jobs, and audit history. Use it only when the web recovery flow is needed or all administrators have lost access. `reinstall --purge` remains destructive and permanently deletes the local database, configuration, and backups. See the [server deployment and recovery instructions](docs/PROJECT_HANDOFF.md#11-server-deployment-configuration-reference).

Reset the primary administrator password without reinstalling or interrupting the service:
```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- reset-password
```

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

The installed default is `EURYPHOS_COOKIE_SECURE=true`. Authenticated browser sessions require HTTPS. Configure a trusted HTTPS reverse proxy before normal use or external exposure. For temporary isolated-LAN testing only, `EURYPHOS_COOKIE_SECURE=false` permits HTTP cookies; do not expose that configuration to untrusted networks. Do not expose either raw HTTP listener directly to the public internet.

## Enrolling computers

The server does not discover or install agents automatically. Each endpoint needs a separately installed Euryphos-Agent and an account with the `admin` or `enroller` role. An administrator can create reusable enrollment-only accounts from **Access**. Agent enrollment creates a pending device; an administrator must approve it before the endpoint's normal heartbeat and inventory operations are accepted.

The [agent repository is public](https://github.com/gitarman94/Euryphos-Agent). Its Linux installer prompts for the API URL, username, and hidden password. Credentials are used only for the enrollment request and are not written to the endpoint configuration. The server issues a unique per-device credential, and only that device credential is retained. Repository CI passes, but the installer and agent have not yet been qualified on a real endpoint; no versioned release has been published, and there is no Windows installer/service yet. See the agent [README](https://github.com/gitarman94/Euryphos-Agent) and [project handoff](https://github.com/gitarman94/Euryphos-Agent/blob/main/docs/PROJECT_HANDOFF.md) for current installation steps and limitations.

## Project status and next work

The next integration milestone is to enroll a real Linux endpoint, approve it, verify all five inventory categories in the server and browser console, and exercise one safe typed job. Repeat the workflow on Windows before claiming platform support.

After that, priorities include reliable job recovery, read-only patch discovery, endpoint installers, and the separate performance-telemetry pipeline. Performance charts will be added only after the agent collects timestamped samples and the server stores and serves them with bounded retention.

For verified source state, architecture decisions, validation evidence, and the prioritized implementation sequence, see the **[Project Context and Continuation Handoff](docs/PROJECT_HANDOFF.md)**.
