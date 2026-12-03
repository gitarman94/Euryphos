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

## How communication works

### Current code

This is the communication path that exists in the repositories today:

~~~mermaid
flowchart LR
    Admin["IT administrator browser"] -->|"Web requests"| Web["Server Console and API"]
    Web <-->|"Read and write device, job,
and audit records"| DB[("Local SQLite")]
    Agent["Agent on each endpoint"] -->|"HTTPS: enrollment, heartbeat,
inventory and job polling/results"| API["Server Agent API"]
    API <-->|"Read and write device,
job and result records"| DB
    NATS["Local NATS service"] ---|"Currently: Master health probe only"| Master["Server NATS health client"]
~~~

**Important:** Agents still use the legacy HTTPS API and job polling. NATS is present as an internal service, but endpoint commands and inventory are **not** being carried over NATS yet.

### Approved target: Agent messaging over NATS/TLS

This is the intended replacement for Agent polling. The arrows show the actual message direction and what each side sends:

~~~mermaid
flowchart TB
    Admin["IT administrator browser"] -->|"HTTPS requests"| API["Server Console and API"]
    API -->|"Authenticate, authorize,
create command or policy"| Service["Server device and job services"]
    Service -->|"One transaction: save job,
audit entry and outbound record"| DB[("Local SQLite")]
    DB -->|"Unsent outbound records"| Publisher["Server NATS publisher"]
    Publisher -->|"Publish command to that device's
permitted NATS subject"| Broker["NATS broker"]
    Agent["Agent on endpoint"] <-->|"One persistent outbound TLS connection;
receive only its authorized commands"| Broker
    Agent -->|"Heartbeat, inventory, telemetry,
acknowledgement, progress and result"| Broker
    Broker -->|"Route device events"| Consumer["Server NATS event consumer"]
    Consumer -->|"Verify device identity and subject;
reject duplicates; record outcome"| DB
    DB -->|"Current fleet state and job history"| API
~~~

The Server database is authoritative. A committed job must be recorded before it is published; the Agent must journal received work and its outcome locally. Acknowledgements, duplicate detection and replay after reconnect prevent transient broker or network failures from silently losing work or applying the same command twice.

**This target is not implemented yet.** The Agent-to-NATS connection, per-device credentials and subject permissions, Server message handlers, durable delivery/replay and reconnect recovery remain engineering work. The diagram describes the approved design, not current product capability.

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
