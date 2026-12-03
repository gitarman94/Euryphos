# Euryphos

**See the fleet. Understand the state. Make controlled changes.**

Euryphos is a self-hosted **enterprise endpoint-management platform** for Windows and Linux fleets. It is being built to combine deep system visibility with fleet-wide control: query endpoint facts, investigate issues, deploy changes and continuously enforce group-targeted policies.

**For IT teams that need control, not just reporting:** Euryphos is intended to manage an entire estate from one place, from a small lab to very large corporate environments. The full policy engine and real-time fleet messaging are still under development.

<sub>Early development · Not production-ready · Real-host qualification is still in progress</sub>

## Why Euryphos?

- **One fleet view** — device status, operating-system details, hardware, network, storage, services and installed software.
- **Useful grouping** — organize machines manually or by rules, then target a known device set.
- **Policy enforcement** — the target product lets administrators publish code-based policies to groups and continually enforce the required system state.
- **Fleet control** — query system facts, diagnose issues and push authorized changes through persistent Agent connections.
- **A record of change** — device history, policy/job outcomes and administrative audit events.
- **Self-hosted control** — run the Server on your own Debian 13 host or Proxmox container; no Docker Compose requirement.

## Manage the whole fleet

~~~mermaid
flowchart LR
    Admin["IT team"] --> Fleet["One fleet view"]
    Fleet --> Inventory["See devices, hardware,
OS, software and status"]
    Inventory --> Groups["Group and target
the right computers"]
    Groups --> Actions["Run controlled
management tasks"]
    Actions --> Results["Review results
and activity history"]
~~~

- **Know what you have** — see endpoint inventory and current status in one place.
- **Find the right devices** — organize systems into groups and target the machines that need attention.
- **Take controlled action** — run supported management tasks and see which devices succeeded or failed.
- **Keep a record** — review device history, job outcomes and administrative activity.

## What is available today?

- Device enrollment and identity foundations, inventory and history.
- Static and rule-based groups.
- Typed jobs, service-control actions, execution results and reconciliation.
- Administrator accounts, browser sessions and audit records.
- SQLite backup/restore and maintenance foundations.
- Protected PKI and certificate issuance/renewal foundations.

**Still being built:** persistent NATS Agent messaging, the code-based policy authoring/runtime and event-monitoring engine, continuous enforcement, patch/software lifecycle, complete certificate rotation and recovery, performance data paths, Windows service lifecycle, macOS support and production qualification.

## Deployment at a glance

| Role | Current direction |
|---|---|
| **Server** | Go application on Debian 13; reference deployment is a Proxmox container or host |
| **Database** | Local SQLite today; never share the database file over a network or between Masters |
| **Agent** | Separate Go service, installed through your endpoint deployment tooling; target service runs as Linux root / Windows SYSTEM without user prompts |
| **Message broker** | NATS is the approved Agent message tier; remote and clustered operation is future work |

Small deployments are intended to co-locate Master, SQLite and NATS. Larger deployments can separate the broker tier so it can scale independently. The design target spans home labs through fleets exceeding one million endpoints; this is not a measured capacity claim, and larger topologies have not yet been implemented or load-qualified.

## Install the Server

**Reference target:** Debian 13 with systemd. Minimum starting point: 2 vCPU and 2 GiB RAM; 4 vCPU and 4 GiB RAM recommended.

The current source installer is for **development and disposable testing only**:

~~~bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | sudo env EURYPHOS_SOURCE_BUILD=1 bash -s -- install
~~~

**Do not use this build in production.** The main branch still has HTTPS-ingress work outstanding. [PR #51](https://github.com/gitarman94/Euryphos/pull/51) contains the administrator/Setup HTTPS changes; both checked CI jobs passed on its current checked head, but GitHub reports the branch non-mergeable against `main`. Debian 13 clean-install/upgrade qualification and a signed production release are still outstanding.

The Server does not install endpoint Agents. Deploy the [Euryphos Agent](https://github.com/gitarman94/Euryphos-Agent) separately through Group Policy, Intune, software distribution, Ansible or your existing endpoint-management process.

## Is Euryphos a fit?

Euryphos is aimed at environments that need **centralized endpoint visibility, code-based policy enforcement and fleet-wide management**, while keeping the platform self-hosted. The product is intended for environments ranging from home labs to government and defense-contractor estates, but it is not yet production-ready or qualified for those environments. The missing capabilities and qualification work are listed above and in the backlog.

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
