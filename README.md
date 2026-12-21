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

**Installer status:** there is not yet a complete operator-ready release/install path. The workstation Setup application is the intended remote-install workflow, but its tested operator runbook and downloadable release package are not yet available. The shell command below is only a low-level development source-build path: it installs the base Master service and NATS runtime but leaves NATS disabled/stopped. It does **not** finish the mandatory NATS service identity/configuration, NATS activation, Master mTLS activation or primary-administrator readiness gate. Do not treat its exit code as a complete Euryphos deployment or use it for Gate 0 host acceptance. Installer/Setup readiness has been promoted to the top implementation priority.

**Reference environment:** Debian 13 with systemd. The installer performs a resource pre-flight; its starting baseline is 2 vCPU, 2 GiB RAM, 10 GB disk and 5 GB free. More capacity is recommended as device count and retained inventory grow.

The following source-build path is for development and disposable testing only. It is not a production installation method. Replace the example IPv4 address with an address actually assigned to the target host, and use the exact DNS name or IP that appears in the Master HTTPS certificate SAN:

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | sudo env \
  EURYPHOS_SOURCE_BUILD=1 \
  EURYPHOS_HTTPS_LISTEN="192.0.2.10:443" \
  EURYPHOS_HTTPS_SERVER_NAME="master.example.test" \
  bash -s -- install
```

The current Master HTTPS service binds using TCP4 and requires an explicit numeric IPv4 address and TCP port; wildcard and hostname bind addresses are rejected. TCP port 80 is not used. The installer validates that the selected IPv4 address is assigned to the target. Agent NATS WSS ingress is a separate direct broker listener on TCP 443. When both services use TCP 443, they must use different IPv4 addresses; alternatively, place Master HTTPS on a different non-80 TCP port. The Setup application collects and validates the Master HTTPS bind automatically.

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
| [Installer / First-Install Qualification Runbook](docs/INSTALLER_OPERATOR_RUNBOOK.md) | Draft operator procedure for the disposable single-node Debian 13 first-install; not yet cleared for execution |
| [Implementation Backlog](docs/IMPLEMENTATION_BACKLOG.md) | Prioritized engineering work, acceptance criteria and current checkpoint |
| [Server source](https://github.com/gitarman94/Euryphos) | Master application, Console, API, Setup and Maintenance |
| [Agent source](https://github.com/gitarman94/Euryphos-Agent) | Endpoint service, inventory providers, execution and device communication |

---

**Euryphos is guided by a simple standard: know the endpoint, know the intended change, and know what actually happened.**

## Certificate Recovery Safe Mode

Certificate failure must not permanently orphan an otherwise enrolled endpoint. An Agent whose device certificate is expired, confirmed revoked, or otherwise unusable for normal authentication must be denied normal management authority but retain a narrowly scoped, independently authenticated recovery path.

In **Certificate Recovery Safe Mode**, the Agent may report identity and health, submit certificate/client diagnostics, receive and install replacement identity material, and perform explicitly authorized fixed-purpose recovery operations. It must not receive normal policies or instructions, run jobs, execute scripts or arbitrary commands, use ordinary device subjects, or access other devices. The Server must expose the device's Safe Mode reason, certificate identity/status, last check-in, recovery attempts, automated remediation outcome and administrator-remediation state.

Recovery authentication must not rely solely on the failed/revoked certificate. Recovery operations are separately authorized, bounded, replay-resistant and audited. A revoked certificate is never reinstated. Normal privileges return only after the Server verifies successful replacement identity and a fresh normal authenticated session. Safe Mode does not claim to control an endpoint whose OS or Agent runtime is fully compromised; it limits the authority granted by Euryphos.

## Security, PKI and post-quantum cryptography blueprint

This is a mandatory architectural direction, not a claim of current compliance or implementation. Euryphos must be designed for a NIST/FIPS-aligned government deployment profile and crypto-agility from the outset. The exact compliance target is deployment-specific: before claiming compliance, identify the governing agency/contract, system classification, authorization framework, required control baseline, cryptographic-module validation requirements and applicable national-security profile. NIST alignment alone is not certification.

### Cryptographic standards and migration

- Track and implement the applicable current NIST/FIPS standards, including FIPS 203 (ML-KEM) for post-quantum key establishment, FIPS 204 (ML-DSA) and FIPS 205 (SLH-DSA) for post-quantum signatures, plus current NIST key-management, algorithm-transition and TLS guidance (including SP 800-57, SP 800-131A and the applicable revision of SP 800-52).
- Provide a separately governed CNSA 2.0 profile for National Security Systems or deployments whose authority requires it. Do not equate general FIPS alignment with CNSA 2.0 compliance.
- Build crypto-agility into protocol negotiation, certificate profiles, trust stores, key identifiers, persisted metadata, enrollment, renewal, revocation, signed updates and recovery. Algorithms and parameter sets must be versioned and replaceable through controlled upgrades; no algorithm assumptions may be embedded in database schemas or wire contracts.
- Prioritize quantum-resistant key establishment for TLS/NATS and other interactive channels to reduce harvest-now/decrypt-later exposure. Support standards-based hybrid classical/PQC key establishment during approved migration periods, then allow policy profiles to require PQC-only operation when the applicable standards and ecosystem support it. Never invent or implement proprietary cryptography.
- Use only standardized, approved algorithms and vetted implementations. Define minimum security strengths and algorithm allow/deny lists by policy profile, with explicit deprecation dates, downgrade prevention, negotiation transcript protection and telemetry for legacy use. Do not silently fall back to classical-only cryptography when a required PQC mode is unavailable.
- Treat PQ signatures and PQ key establishment as separate capabilities. Validate certificate/PKI, TLS, NATS, code-signing, package-signing, boot/update and platform-library interoperability independently; a standardized algorithm does not imply that every protocol or platform already supports its use.
- Maintain a cryptographic inventory and migration register covering every key, certificate, protocol, cipher, signature, hash, random-number generator, library, hardware module, third-party dependency and data-at-rest encryption boundary. Include owners, purpose, algorithm/strength, key location, lifetime, dependency, quantum exposure, replacement path and validation evidence.

### PKI, recovery trust and key custody

- Preserve the existing baseline: every Agent generates its own unique private key and CSR; the Server issues a unique device certificate under the normal trusted issuing hierarchy. A single device certificate compromise/revocation affects that device. Compromise or revocation of the normal issuing intermediate is a separate, fleet-impacting incident.
- Keep exceptional recovery authentication independent of the normal device certificate and its issuing intermediate. Design a separate recovery trust hierarchy with a separately protected trust anchor and tightly constrained recovery issuance. The recovery anchor and signing keys must not share the normal intermediate's compromise domain or operational credentials. Define offline/HSM custody, dual control or quorum approval, key ceremonies, issuance constraints, rotation, revocation, backup, disaster recovery and emergency trust-anchor replacement.
- Do not assume a second CA alone solves compromise: explicitly model compromise of the recovery CA, recovery trust anchor, Server, Agent OS/root, enrollment authority and administrator accounts. Define out-of-band trust-anchor distribution and recovery if either PKI hierarchy is compromised.
- Generate device private keys on the endpoint. Prefer non-exportable TPM/platform-backed keys where available and qualified; document a hardened software-protected fallback for systems without suitable hardware. Never describe TPM as protection against an attacker controlling a live OS. Protect keys with least privilege, OS key stores, access controls, anti-rollback and auditable use.
- Separate key roles and trust domains (device identity, recovery identity, Server/broker identity, code/package signing, firmware/boot trust and data encryption). No cross-purpose key reuse. Define validity, renewal, overlap, revocation, destruction, backup and compromise response for every role.
- Use cryptographic modules validated to the required FIPS 140-3 level when the selected government profile requires it. Validation applies to the actual module/version/configuration and operational boundary, not merely to an algorithm name or a product's marketing claim. Keep module certificates, security policies and configuration evidence.
- Protect CA and signing private keys outside the ordinary Server application process. Use appropriately validated HSMs or equivalent approved key-protection services where required; enforce separation of duties, dual authorization, immutable audit and controlled ceremonies.

### Protocol, endpoint and operational controls

- Enforce modern TLS configurations and mutual authentication for Agent, broker and Server links; disable obsolete protocol versions, weak algorithms, insecure renegotiation and downgrade paths according to the selected profile. PQ/hybrid TLS must be enabled only with standards-based, interoperable implementations and explicit profile policy.
- Bind certificate identity to device identity and authorized NATS subjects; validate chain, purpose, name/identity, validity, revocation and policy on every relevant authentication path. Maintain a complete consumer inventory and define established-session termination/revalidation behavior on revocation or trust changes.
- Sign and verify Agent updates, packages, configuration artifacts and recovery operation catalogs. Protect update metadata against rollback, replay and substitution. Code-signing keys are separate from device and recovery PKI.
- Encrypt sensitive Server and Agent data at rest using approved cryptography; define key derivation, storage, rotation, backup, recovery and deletion. Minimize retained sensitive data and protect audit records from alteration.
- Apply least privilege, role separation, MFA for administrators, scoped short-lived authorization, approval for high-impact actions, secure defaults, tamper-evident audit, rate limits, replay protection, secure boot/platform protections where available, vulnerability management, SBOM and dependency provenance.
- Certificate Recovery Safe Mode remains distinct from Device Protective Mode. Safe Mode allows only independently authenticated, fixed-purpose recovery. Protective Mode is administrator-directed containment, with separately authorized restricted-network and lockdown levels. Both require persistent state, explicit authorization, audit and a tested escape/recovery path; OS firewall and firmware controls are platform-specific and cannot be represented as universal protection against root compromise.
- Threat-model stolen/lost devices, malicious administrators, Server compromise, broker compromise, CA/intermediate compromise, recovery hierarchy compromise, endpoint root compromise, supply-chain compromise, quantum attacks, offline devices and denial-of-service. Document residual risks and compensating controls.

### Compliance and qualification gates

- Map the product and deployment guide to the selected NIST SP 800-53 control baseline and applicable agency overlays; use FIPS 140-3 validation evidence where mandated. Add identity/PIV or other agency-specific requirements only where the target profile requires them.
- Maintain a control-to-design-to-test-to-evidence matrix. A passing unit test, Go build, algorithm implementation or use of a FIPS-approved algorithm is not proof of FIPS 140-3 module validation, NIST 800-53 authorization, FedRAMP authorization or CNSA 2.0 compliance.
- Require independent cryptographic design review, threat modeling, protocol interoperability tests, negative/downgrade tests, key lifecycle and compromise drills, certificate/CRL/session tests, PQ/hybrid migration tests, cross-platform key-storage tests, recovery hierarchy compromise exercises and external security assessment before production/security-level claims.
- Keep compliance profiles versioned and deployment-specific. The default development profile must not weaken a stricter deployment profile, and unsupported mandatory controls must cause a clear qualification failure rather than a silent downgrade.

The authoritative standards register must be reviewed at each release. Initial references: NIST FIPS 203/204/205; NIST IR 8547; NIST SP 800-57; SP 800-131A; SP 800-52; FIPS 140-3; NIST SP 800-53; and NSA CNSA 2.0 where applicable. Standards revisions and agency deadlines can change; validate the exact current editions and contractual profile before implementation or compliance claims.

## Owner decision: PQC-first architecture

**Decision: Euryphos is to be designed and implemented as a post-quantum-first system from the development stage.** PQC is the target architecture for new cryptographic capabilities, not an optional future enhancement and not something deferred until production.

- Use standardized NIST post-quantum algorithms as the primary target: FIPS 203 ML-KEM for key establishment and FIPS 204 ML-DSA / FIPS 205 SLH-DSA for signatures, selecting parameter sets and signature schemes by the applicable security profile and interoperability requirements. Track NIST's ongoing evaluation and standards updates; do not assume today's standards will never change.
- Design TLS, NATS, device PKI, recovery PKI, enrollment, certificate renewal/revocation, code/package signing, update verification and stored-data key management around PQC capability from the outset. New protocol and storage designs must not hard-wire RSA/ECDSA-only assumptions.
- Prefer PQC-capable operation as the normal target. Classical public-key cryptography is permitted only as a documented, time-bounded interoperability transition or exception where a required dependency cannot yet support the selected PQC profile. Such exceptions require explicit policy, inventory, risk owner, compensating controls and a retirement milestone. No silent downgrade or automatic classical-only fallback.
- Where interoperability requires it, use standards-based hybrid classical-plus-PQC key establishment during transition. Hybrid mode must be explicitly negotiated, downgrade-resistant, tested and observable. It is a migration bridge, not a reason to postpone PQC deployment.
- For new Euryphos-controlled trust and signing components, require PQC-ready certificate/key formats and signing/verification architecture. Deploy PQ signatures when supported by the actual PKI, certificate profile, protocol, libraries and target platforms; where not yet interoperable, preserve crypto-agile interfaces and record the exact blocker and migration gate. Do not invent proprietary certificate formats or algorithms.
- Treat cryptographic agility as mandatory: algorithm identifiers, parameter sets, key sizes, certificate profiles, trust anchors, protocol capabilities and persisted metadata must be versioned and replaceable. Define minimum strengths, allowed/denied algorithms, downgrade prevention, deprecation and emergency algorithm replacement.
- Target the strictest intended deployment profile, including a separately governed NSA CNSA 2.0 profile for National Security Systems where required. CNSA 2.0 is not interchangeable with a generic NIST/FIPS profile; verify exact algorithm, protocol, product and validation requirements for the deployment.
- PQC does not replace conventional security engineering. Retain defense in depth, secure randomness, key custody, validated cryptographic modules where mandated, certificate identity and revocation checks, least privilege, signed updates, audit integrity, threat modeling and independent review.
- Do not claim FIPS 140-3 validation, NIST SP 800-53 compliance, FedRAMP authorization or CNSA 2.0 compliance without the required exact module/product/deployment evidence. Algorithm selection alone is not validation or authorization.

**Implementation gate:** before production, demonstrate PQC-capable TLS/NATS and PKI interoperability on every supported platform; PQ/hybrid negotiation and downgrade rejection; device and recovery key lifecycle; PQ-capable signing and update verification; performance/resource behavior at fleet scale; rotation and emergency algorithm replacement; and a documented exception register for every remaining classical dependency. If a mandatory PQC path is not available in a dependency, mark that capability as a release/security qualification blocker rather than silently weakening the profile.

**Threat context:** AI-assisted cryptanalysis and quantum computing increase the urgency to migrate, but public claims about an immediately practical break of deployed RSA/ECC or standardized PQC must be evaluated against independently reviewed evidence. NIST's 2026 statement reports confidence in its PQC standards while calling for accelerated migration and continued reassessment. The architecture must be adaptable as evidence and standards evolve.

