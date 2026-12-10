# Euryphos

**Self-hosted systems management built around visibility, deliberate change, and verifiable results.**

Euryphos is a systems-management platform for keeping an accurate view of managed computers and carrying out controlled work across a fleet. A central Server brings device information, targeting, administration and activity records together. A separately installed Agent runs on each endpoint and reports information or performs the work assigned to that device.

**<u>The guiding idea: understand the state of a system before changing it—and be able to see what happened afterward.</u>**

<sub>Active development · Not production-ready · See the status and qualification boundaries below.</sub>

## Why Euryphos exists

Managing a fleet is not just collecting device records or sending remote commands. Operators need to know which devices exist, whether their information is current, what a proposed action will affect, and what actually happened on each endpoint.

Euryphos is being built around that complete management loop:

- **See the fleet clearly.** Keep device identity, hardware, operating-system, network, storage and software information in one place, with device history and connection state.
- **Treat devices as individual systems.** Every endpoint has its own identity and record. **Groups are optional targeting tools**, not a requirement for a device to belong to the fleet.
- **Make targeting explicit.** Work can be directed at an individual device or at a selected group. Group membership is expanded when a job is created, so the intended target set is recorded.
- **Keep changes accountable.** Track job state and per-device results alongside administrator and system activity.
- **Prefer evidence over assumptions.** A queued request is not a completed action. A message acknowledgement is not proof that an endpoint changed. Euryphos is designed to preserve uncertain outcomes as uncertain rather than present them as success.
- **Keep the management plane under operator control.** The Server and its data are self-hosted. Agents initiate outbound connections; the platform is not designed around opening inbound management ports on every endpoint.

## The design philosophy

**Visibility before intervention.** Inventory is the basis for decisions, not decoration on a dashboard. Values should carry their freshness and collection context; unavailable information should remain unknown rather than be guessed.

**Individual identity, flexible organization.** A device remains independently manageable whether it belongs to no groups, one group or several. Static and rule-based groups make fleet-wide targeting easier without replacing device identity.

**Deliberate action, not opaque automation.** An operator should be able to understand the target, action, progress and result. Higher-impact operations need stronger authorization and approval controls as those capabilities are implemented.

**Recovery is part of the feature.** Durable state, retry boundaries, audit records and honest handling of interrupted work matter as much as the normal success path.

**Security belongs in the architecture.** Device-specific identity, scoped messaging permissions, encrypted transport, protected local state and auditable administration are design requirements—not optional hardening to add later.

## How the system fits together

This is the current communication model, not a promise that every planned management feature is already complete.

```mermaid
flowchart TB
    Admin["Administrator"] -->|"HTTPS"| Master["Master Server / Console API"]

    subgraph Server["Self-hosted Euryphos Master"]
        Master
        DB[("SQLite")]
        Master <--> DB
    end

    subgraph BrokerTier["Messaging tier"]
        NATS[["NATS broker"]]
    end

    subgraph Endpoints["Managed endpoints"]
        AgentA["Agent A"]
        AgentB["Agent B"]
    end

    Master <-->|"NATS messaging"| NATS
    NATS <-->|"WSS/TLS over TCP 443"| AgentA
    NATS <-->|"WSS/TLS over TCP 443"| AgentB

    classDef human fill:#e8eefc,stroke:#526da8,color:#182b50,stroke-width:1.5px
    classDef server fill:#e6f4ee,stroke:#43846a,color:#183d30,stroke-width:1.5px
    classDef broker fill:#fff1db,stroke:#b47a2c,color:#4a2d08,stroke-width:1.5px
    classDef endpoint fill:#f0eafa,stroke:#8166a8,color:#35234d,stroke-width:1.5px
    class Admin human
    class Master,DB server
    class NATS broker
    class AgentA,AgentB endpoint
```

**What the diagram means:** this depicts the currently implemented single-node topology, not the final scale-out design. Administrators access the Master Console/API over HTTPS. The current Master stores device records, groups, jobs, results and audit activity in local SQLite and exchanges Agent messages with its co-located NATS broker. Each Agent authenticates to NATS with its device-specific identity and opens an outbound WSS/TLS connection over TCP 443. **All Agent-to-Master and Master-to-Agent communication is relayed through NATS**, including inventory, heartbeat, job lifecycle messages, work notifications and correlated results. There is no direct Agent-to-Master HTTPS/API connection, and endpoints do not accept inbound management connections.

### Deployment profiles and scale

The product is intended to scale from a compact self-hosted installation to distributed enterprise infrastructure. The current implementation and intended deployment profiles must not be confused:

| Profile | Intended use | Current status |
|---|---|---|
| **Full-system single node** | Primary reference: full Debian 13 systemd VM or bare-metal host. The same host profile can run on-premises or as a customer-controlled AWS/Azure Debian VM. | Current single-node Master + local SQLite + NATS implementation; full-system host qualification is the priority and remains open. |
| **Proxmox LXC** | Compact option for home and small-business deployments. | Compatibility target, qualified separately. It is not the primary reference architecture and CT tests do not replace full-system tests. |
| **Distributed enterprise** | Multiple application nodes, shared transactional data, clustered NATS/JetStream, supported ingress/load balancing and shared durable object content. | Strategic scale-out target, not yet a supported selectable Setup profile. |

Cloud hosting is an infrastructure choice, not a different application architecture: an AWS or Azure VM running the supported full Debian system profile uses the same application services, identities and NATS contracts. Provider-specific networking, DNS, firewall/security groups, persistent storage, backups and recovery still require their own qualification. **Important current limitation:** the NATS Agent WSS listener is presently loopback-only, and public DNS/SAN/external WSS ingress is not qualified. Installing the Server on a full cloud VM therefore does not by itself enable remote Agent enrollment. Public WSS ingress/proxying, certificate identity, network exposure, health and recovery are separate acceptance gates tracked by #171.

The current local SQLite deployment is a single-node profile. Multi-node Master operation requires a deliberate shared database backend and coordination model; SQLite must not be placed on NFS or treated as a shared multi-writer database. No external database vendor, Kubernetes requirement or cloud-managed dependency is selected by this profile definition. Distributed mode must remain unavailable in Setup until its data, NATS, ingress, identity, health, upgrade, rollback, failover and recovery contracts are implemented and tested. The >1M endpoint objective remains an engineering target, not a capacity claim.

## What is implemented today

| Area | Current state |
|---|---|
| **Server and Console** | Go Server, HTTPS administrator Console/API, local SQLite storage, administrator accounts and session controls |
| **Device inventory** | Device records, hardware/OS/network inventory foundations, inventory history and device detail views; full field and platform parity is still being validated |
| **Groups and targeting** | Static and rule-based groups; individual-device and group-targeted job creation |
| **Jobs and results** | Device-targeted jobs, claim identity, execution state, progress/result records, alerts, audit foundations and the transitional durable Force Cancel workflow with per-device outcomes |
| **Agent identity and messaging** | Device-specific identity and scoped NATS authorization; persistent outbound NATS WSS/TLS; NATS work notifications, device presence, Job claim/acceptance/start, inventory upload/history, progress, lease heartbeats, terminal results, Force Cancel, revision-pinned Policy snapshots and assignment/withdrawal wakes. Implemented paths have passed pinned-broker integration tests |
| **Linux patch actions** | Patch scan and patch installation foundations for apt-get, DNF and pacman |
| **Maintenance and Setup** | Database checks/backups, certificate administration and deployment/install lifecycle foundations |

## What is still being built

Euryphos is an active development project. The current implementation should not be mistaken for a production-qualified fleet-management release.

- **Unified instruction model:** the Console has distinct first-class Questions (collect/evaluate information), Actions (perform operations), Tasks (ordered Question/Action workflows) and persistent Policies (desired-state definitions), with Deployments pinning revisions/targets and Results recording outcomes. Every one-time Question/query, Action or Task step is intended to use the same device-scoped instruction lifecycle: authorization, frozen targeting, durable NATS delivery, claim/acceptance/start, progress, results, cancellation, audit and recovery. Bounded inventory Questions, Action Deployments, Task steps and generic Instructions already converge on the same Job-backed NATS execution substrate; `jobs/job_targets` remains transitional. Current Server authoring/activation is still type-specific, and the generic `Instruction` resource is Action-shaped. Merged Server PR #165 (`83a47b52`, schema v38) adds an immutable per-device execution index and shared admin Results API across generic Instruction, direct Question, Action/Question Deployment, Task-step and legacy direct Job paths; Jobs/job_targets remain the current status/result source. Merged Server PR #166 (`ddae9aa1`) centralizes transactional Job/target/provenance/execution-index materialization across those paths while preserving caller-owned typed links, Question answer capture, Task progression, audit and NATS outbox behavior. PR-head Go/vet/package/build/supply-chain validation and live pinned-NATS enrollment passed. Typed authoring/validation normalization, broader Question evaluators and independent durable Results remain unfinished. Persistent Policy assignment/snapshot synchronization is a separate long-lived configuration lifecycle, not a one-time Job. The Agent executes only registered, validated handlers—never arbitrary UI-supplied executable code.
- **Cancellation and expiry:** durable Force Cancel control delivery, per-device outcomes and Agent process-tree termination are merged. Linux active-process end-to-end, native Windows process-tree and local natural-exit race tests pass; end-to-end natural-completion races, Agent restart/offline-reconnect and full Windows cross-repository qualification remain. **Durable claim acceptance is implemented**: the Agent persists the exact payload and stable receipt in encrypted SQLite before calling Server; Server audits it idempotently and protects accepted work from receive-lease requeue ([Server PR #97](https://github.com/gitarman94/Euryphos/pull/97), [Agent PR #40](https://github.com/gitarman94/Euryphos-Agent/pull/40)). Optional instruction delivery TTL is a plain Server-owned deadline configured with `jobs.delivery_ttl_seconds`. The Server persists the deadline with the claim and uses its own clock to reject first acceptance after expiry. An acceptance already recorded before the deadline remains valid and idempotent after expiry. No delivery-expiry signature or additional trust key is used.
- **Agent synchronization:** NATS device-presence check-in, revision-pinned Policy snapshot synchronization and assignment/withdrawal wake notifications are implemented. Broader device-fact and queued-result reconciliation, Policy evaluation/event-triggered enforcement, final XML Agent configuration and remaining selected control/device-event contracts are still in progress.
- **Platform qualification:** Linux and Windows Agent foundations exist, but installer, service lifecycle and runtime behavior must be validated on actual supported operating-system versions. Linux patch execution is currently implemented; Windows patch execution is not. macOS is deferred.
- **Deployment qualification:** the primary reference host is a full Debian 13 systemd VM or bare-metal system. First-install, broker activation, upgrade, backup/restore, interruption, rollback and reboot recovery must be qualified there. Proxmox LXC is a separate secondary compatibility target; AWS/Azure VM qualification adds provider-specific networking, DNS, storage and recovery checks. CI or CT qualification does not replace full-system evidence.
- **Scale and distributed deployment:** the current implemented topology is one Master with local SQLite and co-located NATS. A shared external database backend, multi-Master coordination, clustered NATS/JetStream, load balancing, shared object storage, HA and measured large-fleet capacity remain unimplemented. The scale-out target is tracked in [Server issue #171](https://github.com/gitarman94/Euryphos/issues/171); unsupported topologies must not appear as selectable Setup options.

**Do not use the current development build to manage production systems.** Passing Go tests, static checks or cross-builds does not replace live endpoint, recovery and security qualification.

## Getting started

### Build and test the Server

The Server is written in Go. To check out the source and run its automated test suite:

```bash
git clone https://github.com/gitarman94/Euryphos.git
cd Euryphos
go test ./...
go vet ./...
mkdir -p bin
go build -o bin/euryphos-server ./cmd/euryphos-server
```

### Try a disposable Server installation

**Primary reference environment:** a full Debian 13 systemd VM or bare-metal host. A customer-controlled AWS/Azure Debian VM follows the same full-system profile, with provider-specific network, DNS, firewall/security-group, persistent-volume and backup checks. Proxmox LXC remains a secondary compact option and is qualified separately. The installer performs a resource pre-flight; its starting baseline is 2 vCPU, 2 GiB RAM, 10 GB disk and 5 GB free. This is an installation floor, not a scale recommendation; size larger deployments from measured workload and retention.

The following source-build path is for development and disposable testing only. It is not a production installation method:

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | sudo env EURYPHOS_SOURCE_BUILD=1 bash -s -- install
```

A verified, signed release installation path and real-target upgrade/recovery qualification are release requirements. Check the current development status before exposing a test instance to a network or enrolling endpoints.

### Agent

The Agent is maintained in a separate repository and must be installed separately on each managed endpoint. Its installers, device identity settings and platform-specific qualification are documented there:

[Euryphos Agent repository](https://github.com/gitarman94/Euryphos-Agent)

## Licensing and use

**Free personal use** is granted to an individual for that individual's own devices, household, home lab, hobby or self-directed learning under the **Euryphos Personal Use License (EPUL) 1.0**.

**Corporate or business use requires a separate written commercial license**, including internal management of company systems or use by someone acting on behalf of a business. Institutional, nonprofit and other organizational use is not automatically included in the personal-use grant.

The license is source-available and is **not an OSI-approved open-source license**. Read [LICENSE](LICENSE) for the exact grant, restrictions, third-party-license treatment and exceptions for previously licensed material.

## Project references

| Document | Purpose |
|---|---|
| [Project Handoff](docs/PROJECT_HANDOFF.md) | Consolidated product manual, operating model, implementation context and decisions |
| [Implementation Backlog](docs/IMPLEMENTATION_BACKLOG.md) | Prioritized engineering work, acceptance criteria and current checkpoint |
| [Server source](https://github.com/gitarman94/Euryphos) | Master application, Console, API, Setup and Maintenance |
| [Agent source](https://github.com/gitarman94/Euryphos-Agent) | Endpoint service, inventory providers, execution and device communication |

---

**Euryphos is guided by a simple standard: know the endpoint, know the intended change, and know what actually happened.**
