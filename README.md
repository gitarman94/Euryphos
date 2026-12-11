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

The diagram shows the approved target communication model. The current implementation is not yet fully NATS-only; transitional Agent device-mTLS paths are identified immediately below and tracked as release-blocking work in Server issue #173.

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

**What the diagram means:** administrators access the Master Console/API over HTTPS. The Master stores device records, groups, jobs, results and audit activity in SQLite and exchanges Agent messages with the NATS broker. Each Agent authenticates to NATS with its device-specific identity and opens an outbound WSS/TLS connection over TCP 443. **Approved target:** every Agent-to-Master management operation uses authenticated NATS; Agent HTTPS is not an allowed primary, compatibility or fallback transport. **Current implementation:** NATS already carries enrollment, device presence, work notifications and receipts, Job claim/acceptance/start, inventory upload/history, implemented progress/result paths, Force Cancel, and Policy snapshot/wake operations. Old-claim/tombstone recovery now uses the paired NATS claim-resolution contract with Server-authoritative SQL retirement decisions. Renewal staging is NATS-only in merged paired Server #177 / Agent #74. Activation/rollback/finalization are implemented in merged paired Server #178 / Agent #75 with proof-of-possession; signed Server CRL bootstrap/refresh now use authenticated per-device NATS in paired Server #180 / Agent #77, and the HTTPS CRL endpoint/client are removed. Ordinary Job progress, terminal results and running-claim heartbeats now require correlated NATS acknowledgements and retain encrypted Agent journal records for NATS retry; no HTTPS fallback remains for those operations. These are release-blocking migration gaps under [Server issue #173](https://github.com/gitarman94/Euryphos/issues/173), not an approved second control plane. When NATS is unavailable, Agent-originated state must be journaled and retried over NATS; it must never fall back to HTTPS. HTTPS remains for browser, administrator API and Setup ingress. Endpoints do not accept inbound management connections.

## What is implemented today

| Area | Current state |
|---|---|
| **Server and Console** | Go Server, HTTPS administrator Console/API, local SQLite storage, administrator accounts and session controls |
| **Device inventory** | Device records, hardware/OS/network inventory foundations, inventory history and device detail views; full field and platform parity is still being validated |
| **Groups and targeting** | Static and rule-based groups; individual-device and group-targeted job creation |
| **Jobs and results** | Device-targeted jobs, claim identity, execution state, progress/result records, alerts, audit foundations and the durable NATS Force Cancel control/outcome workflow with per-device acknowledgements |
| **Agent identity and messaging** | Device-specific identity and scoped NATS authorization; persistent outbound NATS WSS/TLS; NATS work notifications, device presence, Job claim/acceptance/start, inventory upload/history, progress, lease heartbeats, terminal results, Force Cancel, revision-pinned Policy snapshots and assignment/withdrawal wakes. Work-notification receipts use correlated request/reply; the Server commits the SQL outbox acknowledgement before replying, and the Agent retains its encrypted inbox entry until that ACK. Implemented paths have passed pinned-broker integration tests |
| **Linux patch actions** | Patch scan and patch installation foundations for apt-get, DNF and pacman |
| **Maintenance and Setup** | Database checks/backups, certificate administration and deployment/install lifecycle foundations |

## What is still being built

Euryphos is an active development project. The current implementation should not be mistaken for a production-qualified fleet-management release.

- **Unified instruction model:** the Console has distinct first-class Questions (collect/evaluate information), Actions (perform operations), Tasks (ordered Question/Action workflows) and persistent Policies (desired-state definitions), with Deployments pinning revisions/targets and Results recording outcomes. Every one-time Question/query, Action or Task step is intended to use the same device-scoped instruction lifecycle: authorization, frozen targeting, durable NATS delivery, claim/acceptance/start, progress, results, cancellation, audit and recovery. Bounded inventory Questions, Action Deployments, Task steps and generic Instructions already converge on the same Job-backed NATS execution substrate; `jobs/job_targets` remains transitional. Current Server authoring/activation is still type-specific, and the generic `Instruction` resource is Action-shaped. Merged Server PR #165 (`83a47b52`, schema v38) adds an immutable per-device execution index and shared admin Results API across generic Instruction, direct Question, Action/Question Deployment, Task-step and legacy direct Job paths; Jobs/job_targets remain the current status/result source. Merged Server PR #166 (`ddae9aa1`) centralizes transactional Job/target/provenance/execution-index materialization across those paths while preserving caller-owned typed links, Question answer capture, Task progression, audit and NATS outbox behavior. PR-head Go/vet/package/build/supply-chain validation and live pinned-NATS enrollment passed. Typed authoring/validation normalization, broader Question evaluators and independent durable Results remain unfinished. Persistent Policy assignment/snapshot synchronization is a separate long-lived configuration lifecycle, not a one-time Job. The Agent executes only registered, validated handlers—never arbitrary UI-supplied executable code.
- **Cancellation and expiry:** durable Force Cancel control delivery, per-device outcomes and Agent process-tree termination are merged. Linux active-process end-to-end, native Windows process-tree and local natural-exit race tests pass; end-to-end natural-completion races, Agent restart/offline-reconnect and full Windows cross-repository qualification remain. **Durable claim acceptance is implemented**: the Agent persists the exact payload and stable receipt in encrypted SQLite before calling Server; Server audits it idempotently and protects accepted work from receive-lease requeue ([Server PR #97](https://github.com/gitarman94/Euryphos/pull/97), [Agent PR #40](https://github.com/gitarman94/Euryphos-Agent/pull/40)). Optional instruction delivery TTL is a plain Server-owned deadline configured with `jobs.delivery_ttl_seconds`. The Server persists the deadline with the claim and uses its own clock to reject first acceptance after expiry. An acceptance already recorded before the deadline remains valid and idempotent after expiry. No delivery-expiry signature or additional trust key is used.
- **Agent synchronization and transport:** NATS device-presence check-in, revision-pinned Policy snapshot synchronization and assignment/withdrawal wake notifications are implemented. The Agent now enrolls only over NATS; the legacy HTTPS enrollment route is removed in the paired code change. Force Cancel queue/reconciliation/outcomes now use device-scoped NATS only; the Agent-facing HTTPS queue and outcome routes were removed in merged paired PRs #175/#72; exact-head Go/Windows/supply-chain and pinned-NATS checks passed. Work notifications likewise use a correlated NATS receipt ACK after the SQL outbox update commits. Old-claim/tombstone recovery is now a correlated per-device NATS request/reply operation; renewal staging is NATS-only in merged paired PRs #177/#74; activation/rollback/finalization are merged in paired PRs #178/#75 with proof-of-possession, with signed Server CRL bootstrap/refresh now also using authenticated per-device NATS and the HTTPS CRL route/client removed. Ordinary Job progress, terminal results and running-claim heartbeats are NATS-only and retry from encrypted Agent state. #173 remains for retiring legacy Agent HTTP/config compatibility and the unused device-mTLS listener/routes after shared handler dependencies are removed, then the final source audit. Broader device-fact and queued-result reconciliation, Policy evaluation/event-triggered enforcement and final XML Agent configuration are also unfinished.
- **Platform qualification:** Linux and Windows Agent foundations exist, but installer, service lifecycle and runtime behavior must be validated on actual supported operating-system versions. Linux patch execution is currently implemented; Windows patch execution is not. macOS is deferred.
- **Deployment qualification:** disposable full Debian 13 systemd VM/bare-metal install, upgrade, backup/restore, interruption and rollback drills remain necessary; Proxmox LXC is a separately qualified compact profile. Source-level support for other Linux families is not the same as target qualification.
- **Scale and distributed deployment:** the current supported single-node reference deployment is one Master with local SQLite and a required co-located NATS broker. NATS is mandatory at every supported deployment size. Remote SQL, full multi-node orchestration, broker clustering and measured large-fleet capacity are not complete.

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
| [Project Handoff](docs/PROJECT_HANDOFF.md) | Consolidated product manual, operating model, implementation context and decisions |
| [Implementation Backlog](docs/IMPLEMENTATION_BACKLOG.md) | Prioritized engineering work, acceptance criteria and current checkpoint |
| [Server source](https://github.com/gitarman94/Euryphos) | Master application, Console, API, Setup and Maintenance |
| [Agent source](https://github.com/gitarman94/Euryphos-Agent) | Endpoint service, inventory providers, execution and device communication |

---

**Euryphos is guided by a simple standard: know the endpoint, know the intended change, and know what actually happened.**

## Certificate Recovery Safe Mode

Certificate failure must not permanently orphan an otherwise enrolled endpoint. An Agent whose device certificate is expired, confirmed revoked, or otherwise unusable for normal authentication must be denied normal management authority but retain a narrowly scoped, independently authenticated recovery path.

In **Certificate Recovery Safe Mode**, the Agent may report identity and health, submit certificate/client diagnostics, receive and install replacement identity material, and perform explicitly authorized fixed-purpose recovery operations. It must not receive normal policies or instructions, run jobs, execute scripts or arbitrary commands, use ordinary device subjects, or access other devices. The Server must expose the device's Safe Mode reason, certificate identity/status, last check-in, recovery attempts, automated remediation outcome and administrator-remediation state.

Recovery authentication must not rely solely on the failed/revoked certificate. Recovery operations are separately authorized, bounded, replay-resistant and audited. A revoked certificate is never reinstated. Normal privileges return only after the Server verifies successful replacement identity and a fresh normal authenticated session. Safe Mode does not claim to control an endpoint whose OS or Agent runtime is fully compromised; it limits the authority granted by Euryphos.
