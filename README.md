# Euryphos

**Fleet visibility. Controlled endpoint management.**

Euryphos is an enterprise-focused systems-management platform for discovering, monitoring and managing Linux and Windows endpoints from a central server.

> **Project status: Early development — not production-ready.** Features are being delivered in small, tested milestones. CI passing does not mean a feature or platform has been qualified for production use.

## What it is

Euryphos is being built to give administrators a reliable view of their endpoint fleet and a controlled way to perform operations across it. The project is split into two repositories:

- **[Euryphos Server](https://github.com/gitarman94/Euryphos)** — central services, database, APIs and administrator interfaces.
- **[Euryphos Agent](https://github.com/gitarman94/Euryphos-Agent)** — headless endpoint software that inventories devices and receives work from the server.

The browser interface is for administrators. Agents communicate directly with the server's machine API; they do not use browser sessions or the administrator console.

## How an administrator uses Euryphos

The intended day-to-day process has five steps:

1. **Install:** use Setup to install the server on the selected host.
2. **Secure:** provide a trusted HTTPS certificate during Setup, or have Setup generate a self-signed certificate. Establish trust before connecting clients.
3. **Connect:** install Agents on computers and approve their pending registrations in the Server Console.
4. **Manage:** use the Server Console to view inventory, organize devices and run supported management actions.
5. **Maintain:** use Server Maintenance for accounts, settings, certificate replacement, health checks and backups. Reopen Setup only for installation, repair or deployment-level upgrades.

The Agent is a background service. It communicates directly with the server over HTTPS and never depends on an administrator's browser session. The workstation Setup browser UI is also loopback-only HTTPS; verify its temporary certificate fingerprint before establishing browser trust.

## Current capabilities

The following foundations are present in the codebase. Their presence does not imply full production qualification.

- Endpoint enrollment, approval, revocation and duplicate-device review.
- Device inventory collection and storage, including system, network, storage, services and installed software.
- Device groups, including static and rule-based grouping.
- A typed job queue with assignment, claim tracking and result reporting.
- Initial endpoint service-control actions.
- Administrator and enroller accounts, session management and audit records.
- Setup and Maintenance workflows for deployment administration, database checks and verified backups.
- Initial PKI and device-identity certificate foundations, certificate inspection and renewal staging. Routine server HTTPS certificate replacement is not yet complete.
- Linux server installation and service-management foundations.

## In development

Major capabilities still required for the intended product include:

- Patch assessment and deployment.
- Software installation and removal.
- Configuration and desired-state management.
- Broader endpoint actions and safe offline/retry handling.
- Performance telemetry, fleet reporting and dashboards.
- HTTPS-only enforcement, guided initial server certificate provisioning (trusted import or self-signed generation), and routine server certificate replacement.
- Complete endpoint certificate rotation, revocation and device recovery workflows.
- Production-grade identity integration, MFA and fine-grained authorization.
- Signed Agent updates, rollback and complete Windows service lifecycle.
- macOS Agent support.
- High-availability and large-fleet performance qualification.

See the [implementation backlog](docs/IMPLEMENTATION_BACKLOG.md) for the current status and dependencies.

## Architecture at a glance

| Component | Responsibility |
| --- | --- |
| **Master server** | Administrator console, machine API, authentication, enrollment, inventory and job orchestration. |
| **SQLite** | Current embedded database for device state, inventory, jobs, accounts and audit records. |
| **Agent** | Headless endpoint inventory and execution of supported typed jobs. |
| **Setup** | On-demand workstation workflow for installation, repair and controlled deployment changes. |
| **Maintenance** | Server administration, account management, database health and backup operations. |

The currently implemented server deployment is a **single-node profile using SQLite**. SQLite is a local database file, not a shared network database. Multi-node, high-availability and million-endpoint operation are not currently qualified. NATS has server-side runtime foundations, but persistent NATS transport is **not** the current Agent communication path.

## Security and transport

Security is a core design requirement, but Euryphos is not currently certified against a government or industry compliance standard.

- The Agent is headless and connects directly to the server machine API.
- **HTTPS is mandatory from first launch for all application traffic**, including browser access, Agent APIs, enrollment and Setup-related endpoints.
- The dedicated Agent mTLS listener exists but remains disabled by default pending end-to-end host qualification.
- Port 80 and all plaintext HTTP listeners/fallbacks are prohibited. Server PR #51 implements the HTTPS-only ingress, certificate bootstrap and HTTPS Setup/health-check migration; CI fixes are being validated. The default branch is not production-compliant until the PR is merged and the Debian 13 deployment path is qualified.
- Initial Setup must use a customer-provided trusted certificate or generate a self-signed server certificate. Setup must also support routine server-certificate replacement and safe activation/rollback.
- Self-signed certificates still require explicit trust establishment. Clients must retain certificate-chain and hostname verification; certificate warnings must never be bypassed.
- Certificate, identity, recovery and platform-security workflows are still being completed and qualified.

Do not deploy this development version in a production or sensitive environment.

## Deployment

The server installer currently targets Debian 13 and has separate package/deployment paths for RHEL 9/10, Rocky Linux 9/10 and AlmaLinux 9/10. These paths still require real-host installation, upgrade, restore and reboot qualification. The reference deployment environment is a Debian 13 system container or host; Docker Compose is not required.

There is no production release or supported one-command installation flow yet. Do not treat a successful CI build as a published, verified release.

## Documentation

| Document | Contents |
| --- | --- |
| [System lifecycle and flow diagrams](docs/SYSTEM_LIFECYCLE_FLOWS.md) | Start with the five administrator workflows; engineering diagrams follow for implementation detail. |
| [Project handoff](docs/PROJECT_HANDOFF.md) | Product context, architecture, implementation facts and continuation notes. |
| [Implementation backlog](docs/IMPLEMENTATION_BACKLOG.md) | Remaining work, milestone status, dependencies and open decisions. |
| [Certificate lifecycle](docs/CERTIFICATE_RENEWAL_FLOW.md) | Explains the difference between the server HTTPS certificate and per-device identity certificates. |
| [Owner working agreement](docs/OWNER_WORKING_AGREEMENT.md) | Approval boundaries, engineering workflow and project decision rules. |

## Development

The server and Agent are Go projects. Consult each repository's current workflow files and documentation for build and test commands; the project is under active development and its developer workflow may change between milestones.

- [Server repository](https://github.com/gitarman94/Euryphos)
- [Agent repository](https://github.com/gitarman94/Euryphos-Agent)
- [Open an issue](https://github.com/gitarman94/Euryphos/issues)

## Licensing

The intended licensing model is free personal use with a commercial licence required for corporate use. Final licence terms are still being established; this statement is not a substitute for the repository's actual licence file.

---

**Euryphos is a work in progress.** Capabilities, supported platforms and deployment procedures should be treated as provisional until their implementation, security review and target-environment qualification are complete.
