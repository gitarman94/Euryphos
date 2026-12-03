# Euryphos

**See the fleet. Understand the state. Make controlled changes.**

Euryphos is a self-hosted systems-management platform for **Linux and Windows endpoint fleets**. It brings device inventory, grouping, operational visibility and controlled management jobs into one place.

**For IT teams that need more than a dashboard:** Euryphos is being built to show what is deployed, help target the right machines, and make endpoint changes traceable.

<sub>Early development · Not production-ready · Real-host qualification is still in progress</sub>

## Why Euryphos?

- **One fleet view** — device status, operating-system details, hardware, network, storage, services and installed software.
- **Useful grouping** — organize machines manually or by rules, then target a known device set.
- **Controlled operations** — run supported, typed actions and track each device's result. Not an unrestricted remote shell.
- **A record of change** — device history, job outcomes and administrative audit events.
- **Self-hosted control** — run the Server on your own Debian 13 host or Proxmox container; no Docker Compose requirement.

## How it fits together

~~~mermaid
flowchart LR
    People["IT administrators"] -->|"HTTPS"| Console["Euryphos Server<br/>Console and API"]
    Console <-->|"Durable state"| DB[("SQLite<br/>local database")]
    Agent["Euryphos Agent<br/>on each endpoint"] -.->|"Target: outbound NATS/TLS"| Broker["NATS broker tier"]
    Broker -.->|"Commands, policies,<br/>events and results"| Console
~~~

**The intended connection model:** administrators use HTTPS; endpoint Agents connect outbound to the NATS broker tier. The database remains the system of record. The Agent-to-NATS message transport is an approved design, **not implemented yet**; current Agent builds still use the legacy HTTP polling path.

## What is available today?

- Device enrollment and identity foundations, inventory and history.
- Static and rule-based groups.
- Typed jobs, service-control actions, execution results and reconciliation.
- Administrator accounts, browser sessions and audit records.
- SQLite backup/restore and maintenance foundations.
- Protected PKI and certificate issuance/renewal foundations.

**Still being built:** reliable Agent push messaging, complete certificate rotation and recovery, patch and software deployment, desired-state configuration, performance telemetry, expanded Windows lifecycle, macOS support and production qualification.

## Deployment at a glance

| Role | Current direction |
|---|---|
| **Server** | Go application on Debian 13; reference deployment is a Proxmox container or host |
| **Database** | Local SQLite today; never share the database file over a network or between Masters |
| **Agent** | Separate Go service, installed through your endpoint deployment tooling |
| **Message broker** | NATS is the approved Agent message tier; remote and clustered operation is future work |

Small deployments are intended to co-locate Master, SQLite and NATS. Larger deployments can separate the broker tier so it can scale independently. That larger topology has not yet been implemented or load-qualified.

## Install the Server

**Reference target:** Debian 13 with systemd. Minimum starting point: 2 vCPU and 2 GiB RAM; 4 vCPU and 4 GiB RAM recommended.

The current source installer is for **development and disposable testing only**:

~~~bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | sudo env EURYPHOS_SOURCE_BUILD=1 bash -s -- install
~~~

**Do not use this build in production.** The main branch still has HTTPS-ingress work outstanding. [PR #51](https://github.com/gitarman94/Euryphos/pull/51) contains the administrator/Setup HTTPS changes; both checked CI jobs passed on its current checked head, but GitHub reports the branch non-mergeable against `main`. Debian 13 clean-install/upgrade qualification and a signed production release are still outstanding.

The Server does not install endpoint Agents. Deploy the [Euryphos Agent](https://github.com/gitarman94/Euryphos-Agent) separately through Group Policy, Intune, software distribution, Ansible or your existing endpoint-management process.

## Is Euryphos a fit?

Euryphos is aimed at environments that want **centralized fleet visibility and controlled endpoint operations**, while keeping the management platform self-hosted. It is not yet a production replacement for a mature enterprise endpoint-management suite; the missing capabilities and qualification work are listed above and in the backlog.

## Explore the project

| Start here | What you'll find |
|---|---|
| [Product Manual](docs/PRODUCT_MANUAL.md) | What the Console, Maintenance and Setup screens do |
| [Component Lifecycle Reference](docs/SYSTEM_LIFECYCLE_FLOWS.md) | Separate diagrams for Agent messaging, database, broker, HTTPS, PKI, jobs and deployment |
| [Implementation Backlog](docs/IMPLEMENTATION_BACKLOG.md) | What's done, what's missing and the next milestones |
| [Project Handoff](docs/PROJECT_HANDOFF.md) | Engineering context, decisions, source map and continuation notes |
| [Certificate Lifecycles](docs/CERTIFICATE_RENEWAL_FLOW.md) | Server and endpoint certificate flows |
| [Owner Working Agreement](docs/OWNER_WORKING_AGREEMENT.md) | Approved decisions and development boundaries |

**Separate repositories:** [Euryphos Server](https://github.com/gitarman94/Euryphos) · [Euryphos Agent](https://github.com/gitarman94/Euryphos-Agent)

## Development and licence

Both projects are written in Go. See each repository's workflow and build instructions before contributing.

**Intended licensing:** free for personal use; corporate use requires a commercial licence. Final terms are pending. See [LICENSE](LICENSE).
