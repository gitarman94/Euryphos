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

This is the approved target communication model. NATS is a required broker in every supported deployment profile, not an optional enterprise add-on. A small installation co-locates NATS with the Master and SQLite; larger installations may separate and scale the broker tier.

```mermaid
flowchart TB
    Admin["Administrator"] -->|"HTTPS"| Console["Euryphos Master · Console/API"]

    subgraph Server["Self-hosted Euryphos Server"]
        Console
        DB[("SQLite")]
        Console <--> DB
    end

    subgraph BrokerTier["Messaging tier"]
        NATS[["NATS broker"]]
    end

    subgraph Endpoints["Managed endpoints"]
        AgentA["Agent A"]
        AgentB["Agent B"]
    end

    Console <-->|"Master · native NATS/TLS"| NATS
    NATS <-->|"Agent · WSS/TLS · TCP 443"| AgentA
    NATS <-->|"Agent · WSS/TLS · TCP 443"| AgentB

    classDef human fill:#e8eefc,stroke:#526da8,color:#182b50,stroke-width:1.5px
    classDef server fill:#e6f4ee,stroke:#43846a,color:#183d30,stroke-width:1.5px
    classDef broker fill:#fff1db,stroke:#b47a2c,color:#4a2d08,stroke-width:1.5px
    classDef endpoint fill:#f0eafa,stroke:#8166a8,color:#35234d,stroke-width:1.5px
    class Admin human
    class Console,DB server
    class NATS broker
    class AgentA,AgentB endpoint
```

**What the diagram means:** administrators use HTTPS for the Console/API and Setup. The Master stores durable business state in SQLite and connects to the mandatory NATS broker over native NATS/TLS. Every Agent connects outbound to that broker over WSS/TLS on TCP 443 using its own device certificate and narrowly scoped NATS permissions. Agent enrollment, inventory, liveness, claim/start, signer trust, policy/check-in, actions, progress and results belong on the broker path. There is no normal Agent-to-Master HTTPS data-plane path and no inbound Agent listener.

**Current implementation gap:** the installer still defaults to HTTPS enrollment, the Master can still be configured to start with NATS disabled, and some Agent operations (including claim/start, presence, inventory and device-mTLS trust/API requests) still use transitional HTTPS. These are unfinished migrations, not approved alternate paths. Server issues [#22](https://github.com/gitarman94/Euryphos/issues/22) and [#53](https://github.com/gitarman94/Euryphos/issues/53), plus P3.1.1e in the backlog, track the required broker activation, NATS-first enrollment and removal of Agent HTTPS bypasses.

## What is implemented today

| Area | Current state |
|---|---|
| **Server and Console** | Go Server, HTTPS administrator Console/API, local SQLite storage, administrator accounts and session controls |
| **Device inventory** | Device records, hardware/OS/network inventory foundations, inventory history and device detail views; full field and platform parity is still being validated |
| **Groups and targeting** | Static and rule-based groups; individual-device and group-targeted job creation |
| **Jobs and results** | Device-targeted jobs, claim identity, execution state, progress/result records, alerts, audit foundations and the transitional durable Force Cancel workflow with per-device outcomes |
| **Agent identity and messaging** | Device certificates and scoped NATS authorization; persistent outbound WSS/TLS sessions, work notifications, results, progress and lease messages are implemented and tested against pinned NATS. NATS bootstrap installer default and the remaining Agent HTTPS-to-NATS migrations are still open |
| **Linux patch actions** | Patch scan and patch installation foundations for apt-get, DNF and pacman |
| **Maintenance and Setup** | Database checks/backups, certificate administration and deployment/install lifecycle foundations |

## What is still being built

Euryphos is an active development project. The current implementation should not be mistaken for a production-qualified fleet-management release.

- **Instruction and policy model:** the Console currently uses the existing jobs model. The fuller Questions, Actions, Tasks and Policies model, policy revisioning and desired-state enforcement remain to be implemented.
- **Cancellation and expiry:** durable Force Cancel delivery, per-device outcomes and Agent process-tree termination are implemented; natural-completion races, Agent restart/offline reconnect and full Windows cross-repository qualification remain. Claim-bound durable acceptance and signed absolute delivery expiry are implemented and paired boundary/restart/replay qualification is complete ([Server #95 closed](https://github.com/gitarman94/Euryphos/issues/95)). Remaining signer revocation/Setup qualification and the offline-trust-age owner decision are tracked in [Server #96](https://github.com/gitarman94/Euryphos/issues/96).
- **Agent synchronization:** all Agent operational communication is intended to use NATS. Logical check-in, policy synchronization, certificate-trust refresh, inventory/liveness reconciliation and removal of the remaining device-HTTPS endpoints are still in progress.
- **Platform qualification:** Linux and Windows Agent foundations exist, but installer, service lifecycle and runtime behavior must be validated on actual supported operating-system versions. Linux patch execution is currently implemented; Windows patch execution is not. macOS is deferred.
- **Deployment qualification:** disposable Debian 13 install, upgrade, backup/restore, interruption and rollback drills remain necessary. Source-level support for other Linux families is not the same as target qualification.
- **Scale and distributed deployment:** NATS is required at every deployment size. The all-in-one profile co-locates Master, SQLite and NATS on one server; larger profiles may separate/scale the broker tier when Setup supports the full lifecycle. The current installer still leaves the Master NATS client disabled by default, so the implementation does not yet meet this requirement. Remote SQL, broker clustering/orchestration and measured large-fleet capacity are not complete.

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

**Reference environment:** Debian 13 with systemd. The installer performs a resource pre-flight; its starting baseline is 2 vCPU, 2 GiB RAM, 10 GB disk and 5 GB free. More capacity is recommended as device count and retained inventory grow.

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
| [Project Handoff](PROJECT_HANDOFF.md) | Consolidated product manual, operating model, implementation context and decisions |
| [Implementation Backlog](docs/IMPLEMENTATION_BACKLOG.md) | Prioritized engineering work, acceptance criteria and current checkpoint |
| [Server source](https://github.com/gitarman94/Euryphos) | Master application, Console, API, Setup and Maintenance |
| [Agent source](https://github.com/gitarman94/Euryphos-Agent) | Endpoint service, inventory providers, execution and device communication |

---

**Euryphos is guided by a simple standard: know the endpoint, know the intended change, and know what actually happened.**
