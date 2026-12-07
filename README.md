# Euryphos

**See the fleet. Understand the state. Make controlled changes.**

Euryphos is a self-hosted **enterprise endpoint-management platform** for Windows and Linux fleets. It brings endpoint information, investigation, policy enforcement and controlled management actions into one system.

**For IT teams that need control, not just reporting:** Euryphos is designed for environments from small labs to very large corporate fleets.

<sub>Early development · Not production-ready · Real-host qualification is still in progress</sub>

## Why Euryphos?

- **One fleet view** — device status, operating-system details, hardware, network, storage, services and installed software.
- **Optional device groups** — organize connected devices into collections to simplify targeting. Devices are part of the fleet whether or not they belong to a group.
- **Policy enforcement** — publish policies to selected devices or groups and continually enforce the required system state.
- **Fleet control** — query system facts, diagnose issues and push authorized changes through persistent Agent connections.
- **A record of change** — device history, policy/job outcomes and administrative audit events.
- **Self-hosted control** — run the Server on your own Debian 13 host or Proxmox container; no Docker Compose requirement.

## Manage the whole fleet

~~~mermaid
flowchart LR
    Admin["IT team"] --> Fleet["One fleet view"]
    Fleet --> Inventory["See devices, hardware,
OS, software and status"]
    Inventory --> Groups["Optionally collect devices
for easier targeting"]
    Groups --> Actions["Run controlled
management tasks"]
    Actions --> Results["Review results
and activity history"]
~~~

- **Know what you have** — see endpoint inventory and current status in one place.
- **Select the right targets** — use individual devices or optional groups to target policies, information queries, tasks and actions.
- **Take controlled action** — run supported management tasks and see which devices succeeded or failed.
- **Keep a record** — review device history, job outcomes and administrative activity.

## Product operating model

Devices connect to Euryphos and appear in the fleet as individual managed endpoints. Groups are optional collections used to make targeting easier; they can be based on explicit membership or device attributes. Administrators can target an individual device or a collection when working with policies, information queries, tasks and actions.

The Server provides the Console, Maintenance and Setup experiences. The separately installed Agent gathers endpoint information, receives authorized work and reports results. NATS provides the persistent Agent messaging tier, while the Server database retains authoritative device, policy, job and audit records.

## Deployment at a glance

| Role | Current direction |
|---|---|
| **Master** | Go application, Console, API, Setup/Maintenance and management services |
| **SQL database** | Authoritative application state. Current implementation is embedded SQLite on local persistent storage; remote SQL placement requires a supported client/server SQL backend and is not yet implemented |
| **Message broker** | NATS connects endpoint Agents with Master services; it can run locally or on separate nodes and can scale into a cluster |
| **External load balancer** | Optional. An SNI-aware L4 load balancer can route shared-IP TLS traffic and distribute new Agent connections across healthy NATS nodes |

Master, SQL and NATS are independent deployment components. They may all run on one server, each run on its own server, or use any supported combination of co-location and separation. This is determined by the deployment environment; Euryphos does not have separate fixed small-department and enterprise architectures. The current Setup implementation still installs Master + local SQLite and optionally one local NATS node; arbitrary role placement and clustered NATS are target capabilities, not completed installer features.

## Install the Server

**Reference target:** Debian 13 with systemd. Minimum starting point: 2 vCPU and 2 GiB RAM; 4 vCPU and 4 GiB RAM recommended.

The current source installer is for **development and disposable testing only**:

~~~bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | sudo env EURYPHOS_SOURCE_BUILD=1 bash -s -- install
~~~

**Do not use this build in production.** Mandatory HTTPS-only ingress and first-run TLS are now implemented on `main`; Go tests, vet and installer/deployment checks passed in CI run [47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868), including packaging, NATS integration, server/PKI/Setup builds and Setup cross-build checks. Debian 13 clean-install/upgrade qualification and a signed production release remain. Agent-to-NATS messaging is also not yet implemented.

The Server does not install endpoint Agents. Deploy the [Euryphos Agent](https://github.com/gitarman94/Euryphos-Agent) separately through Group Policy, Intune, software distribution, Ansible or your existing endpoint-management process.

## Supply-chain validation

CI generates SPDX JSON and CycloneDX JSON SBOMs with pinned FOSS Syft, checks Go module licenses with pinned FOSS Grant, and runs govulncheck at an exact version. Scanner releases and their published SBOM assets are checksum-verified. License checks fail closed on missing, unknown or unapproved licenses. Vulnerability findings are retained as reports pending baseline triage; a successful build is not a claim that the dependency graph is vulnerability-free. SBOM, license and vulnerability reports are retained as workflow artifacts.

## Is Euryphos a fit?

Euryphos is aimed at environments that need **centralized endpoint visibility, code-based policy enforcement and fleet-wide management**, while keeping the platform self-hosted. Its design spans home labs, corporate IT environments and high-assurance government and defense-contractor estates. The current development status and safe-use boundaries are stated in the installation guidance.

## Explore the project

| Start here | What you'll find |
|---|---|
| [Product Manual](PROJECT_HANDOFF.md#consolidated-product-manual) | What the Console, Maintenance and Setup screens do |
| [Component Lifecycle Reference](PROJECT_HANDOFF.md#consolidated-system-lifecycle-reference) | Separate diagrams for Agent messaging, database, broker, HTTPS, PKI, jobs and deployment |
| [Implementation Backlog](docs/IMPLEMENTATION_BACKLOG.md) | P0 codebase rework, then prioritized implementation work |
| [Project Handoff](docs/PROJECT_HANDOFF.md) | Engineering context, decisions, source map and continuation notes |
| [Certificate Lifecycles](PROJECT_HANDOFF.md#consolidated-certificate-renewal-reference) | Server and endpoint certificate flows |
| [Owner Working Agreement](PROJECT_HANDOFF.md#consolidated-owner-working-agreement) | Approved decisions and development boundaries |
| [Owner Decisions and Open Questions](PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions) | Numbered answers, confirmed requirements and remaining design questions |

**Separate repositories:** [Euryphos Server](https://github.com/gitarman94/Euryphos) · [Euryphos Agent](https://github.com/gitarman94/Euryphos-Agent)

## Development and licence

Both projects are written in Go. See each repository's workflow and build instructions before contributing.

**Intended licensing:** free for personal use; corporate use requires a commercial licence. Final terms are pending. See [LICENSE](LICENSE).


NATS remains the persistent Agent connection hub. Agents connect outbound using NATS over WSS/TLS on TCP 443 under DEC-085; private Server-to-broker and broker-cluster links use native NATS/TLS. WSS starts with an HTTPS-style WebSocket upgrade and then carries the NATS protocol over a persistent connection; it is not ordinary HTTPS request/response traffic. Agents trust the provisioned NATS root CA and validate certificate chain, validity and server-authentication purpose without DNS hostname/SAN matching. Core NATS handles transient events, JetStream durable instructions/acknowledgements/results, and JetStream Object Store chunked packages. Browser, administrator API and Setup HTTP surfaces use HTTPS under DEC-052 with normal HTTPS hostname validation. The current Agent still uses transitional HTTP polling; Agent WSS transport and JetStream business messaging are not yet implemented.
