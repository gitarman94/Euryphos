# Euryphos — Project Context and Continuation Handoff

**Snapshot:** 2026-12-07  
**Repository:** `gitarman94/Euryphos` — central server  
**Companion:** [Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Status:** Early development; not production-ready.

This is the detailed continuation reference for architecture decisions, implementation facts, API contracts, validation evidence and remaining work. The README is the public overview; the backlog is the active work list.

## Read this first — current project position

**Latest work (2026-12-07):** Server PR [#85](https://github.com/gitarman94/Euryphos/pull/85) merged as `f7199f92e37e0ebcd9e8f0a61a3931529e67e740`; Agent PR [#31](https://github.com/gitarman94/Euryphos-Agent/pull/31) merged as `b5449596d75f8b572fd68251e64302af1b228c70`; Agent PR [#32](https://github.com/gitarman94/Euryphos-Agent/pull/32) merged as `ed4878188a2f35a0847bdf75957f05baed6638e0`. Building on P3.1.1c's opt-in persistent device-certificate-authenticated WSS session, the Master now writes one versioned `work_available` event per job target into a SQL outbox in the same transaction as job creation, publishes with bounded retry/backoff, and records exact matching application receipts. The Agent stores the event in its encrypted SQLite inbox with atomic message-ID deduplication before sending `work_received`, then wakes its existing job-claim loop. The paired live-broker test on pinned NATS Server 2.15.3 verified receive, durable receipt, broker restart, duplicate replay and re-acknowledgement. Agent/Server Go validation and FOSS scans passed. The outbox event is a wake-up only; SQL job/claim state remains authoritative and the existing HTTPS claim/start/heartbeat/final-result API remains in use. Next: P3.1.1d continuation for durable progress/final-result delivery and Server acknowledgements/reconciliation; P3.1.1e check-in/policy sync/event delivery and P3.1.1f load/failure qualification remain later work.

Earlier merged milestones remain: PR #57 adds the topology-aware Master-to-NATS client; PR #58 extracts inventory/group handling and fixes dynamic-membership cleanup; PR #61 adds atomic last-administrator protection. These do **not** mean remote NATS listener provisioning, Agent WSS, NATS clustering, JetStream business messaging, remote SQL or arbitrary Setup placement are implemented.

The former DEC-085 no-DNS broker trust conflict is superseded by DEC-088. The required model is standard TLS DNS SAN verification plus exact SPIFFE URI verification, with `InsecureSkipVerify=false`; Agent PR #13's custom verifier using `InsecureSkipVerify=true` remains rejected and must not be merged. The product now has a mandatory PQC/CNSA 2.0-aligned engineering target and CMMC Level 2/Level 3 control-mapping target; see [SECURITY_BASELINE.md](SECURITY_BASELINE.md). Current Go 1.23 binaries are not PQC-qualified.

| Topic | Snapshot |
|---|---|
| **Product maturity** | Early development. No production release or full real-host qualification |
| **Core direction** | Self-hosted endpoint management: fleet inventory, groups, controlled jobs and audit |
| **Runtime roles** | Master, SQL database and NATS are independent deployment components; each may be co-located or placed on its own host in any supported combination |
| **Approved Agent transport** | Persistent outbound NATS over WSS/TLS on TCP 443 (DEC-085); NATS remains the message switch; no polling or inbound Agent connections in the target |
| **Current Agent code** | The normal service maintains an opt-in device-certificate-authenticated persistent NATS WSS session. Server SQL outbox publishes per-device work-available wake-ups; Agent encrypts/deduplicates inbox entries before returning application receipts and wakes the existing HTTP claim loop. HTTP claim/start/heartbeat/final-result remains authoritative; progress/final-result NATS delivery is not yet implemented |
| **Enrollment status** | Two-stage restricted NATS bootstrap creates the Server-assigned device UUID/token, retains the private key and CSR locally, and returns an idempotently issued public certificate chain after Server-side device/token validation and audit. Device certificate, issuer, CRL, per-device subject and per-session inbox isolation are live-qualified |
| **HTTPS work** | Mandatory HTTPS-only browser/API/Setup ingress and first-run TLS are committed to `main`; Debian 13 installation/recovery qualification remains |
| **Immediate engineering focus** | Continue P3.1.1d: add durable Agent progress/final-result delivery and Server ack/reconciliation over the existing claim IDs, backed by the encrypted pending-job journal and SQL state. Keep the HTTPS result path as a fallback until paired duplicate/restart tests pass. |

**Choose the right reference:**

- **Want the product explained?** Read the [Product Manual](PRODUCT_MANUAL.md).
- **Want to understand a system flow?** Read the [Component Lifecycle Reference](SYSTEM_LIFECYCLE_FLOWS.md).
- **Want the next work and acceptance criteria?** Read the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md).
- **Need full implementation facts, source paths and historical evidence?** Continue in this handoff.

This handoff is intentionally detailed. Use the summary and section headings to find the relevant part; do not read it cover to cover for a routine status check.

### Navigate this handoff

| Need | Section |
|---|---|
| Owner-approved decisions and open choices | [Decision register](#owner-decision-register) |
| Current cross-repository readiness | [Readiness checkpoint](#current-cross-repository-readiness-checkpoint) |
| Product purpose and constraints | [Mission and project constraints](#1-mission-and-product-direction) |
| Source layout and architecture | [Repository map](#3-repository-ownership-and-source-map) · [Architecture baseline](#4-architecture-baseline) |
| What the Server currently implements | [Implemented server capabilities](#5-implemented-server-capabilities-source-baseline) |
| What has actually passed validation | [Validation status](#7-validation-status-do-not-overstate-it) |
| Remaining work and sequencing | [Prioritized remaining work](#9-prioritized-remaining-work) · [Immediate next task](#immediate-next-task) |
| Deployment and local-state reference | [Server deployment](#11-server-deployment-configuration-reference) · [Data and Agent state](#15-server-configuration-retention-and-database-operations) |

## Owner approval and decision-status rules

This document set distinguishes project-owner decisions from observed code and assistant proposals. Use these labels consistently:

- **OWNER-APPROVED** — explicitly directed or confirmed by the project owner. Preserve the wording and scope; do not silently widen it.
- **CURRENT IMPLEMENTATION — NOT PRODUCT APPROVAL** — factual description of code/configuration that exists today. Its existence does not mean the owner approved it as the final design or policy.
- **PROPOSED — NOT APPROVED** — an assistant recommendation or design option. It must not be implemented as a product decision until the owner approves it.
- **OPEN OWNER DECISION** — a material choice that requires an answer from the owner before implementation or rollout.
- **SUPERSEDED** — a previous assumption or implementation choice that no longer represents the agreed direction.

No assistant-created default, security policy, architecture choice, protocol, port, retention period, platform support claim, licensing interpretation, or customer-visible behavior becomes approved merely because it was coded, merged, documented, or passed CI. Existing implementation is evidence of current behavior, not evidence of owner approval. Ask before crossing a material decision boundary. Do not infer approval from silence or from a request to continue with unrelated work.

For every material decision, record: a short ID; status; the owner's answer (or the proposal and why it is proposed); affected server/Agent components; resulting defaults and permitted overrides; security/operational consequences; and the milestone that implements and qualifies it. If the decision is open, keep the implementation or production rollout blocked at that boundary while continuing unrelated dependency-ready work.

## Owner decision register

**Updated:** 2026-12-03

The following records separate confirmed direction from current implementation and unresolved choices. This register is authoritative for scope control; detailed flows remain in the handoff and lifecycle documents.

### Confirmed by the project owner

| ID | Status | Direction |
|---|---|---|
| DEC-001 | **SUPERSEDED by DEC-053** | Agents are headless clients and do not use the browser, browser sessions or administrator login. Their transport is the NATS broker, not direct Master HTTP APIs. |
| DEC-002 | **SUPERSEDED by DEC-053/DEC-085** | Agents use persistent NATS over WSS/TLS on TCP 443. WSS is a WebSocket upgrade followed by the NATS protocol, not ordinary HTTPS request/response. Browser/administrator and Setup web endpoints continue to use HTTPS. |
| DEC-003 | **OWNER-APPROVED** | Endpoint leaf certificates use a 365-day default lifetime, and renewal eligibility begins 90 days before expiry by default. Both values must be customer-configurable through server-side settings. A device already inside the configured renewal window should become eligible promptly. |
| DEC-004 | **OWNER-APPROVED** | High-assurance security is a product objective. The formal assurance baseline and any certification requirements remain open. |
| DEC-052 | **OWNER-APPROVED** | All HTTP-based Euryphos application endpoints (browser console, administrator APIs and Setup web UI) use HTTPS from first launch. Port 80 and plaintext HTTP listeners/fallbacks are prohibited. Initial Setup uses a customer-provided trusted server certificate when available; otherwise Setup generates and installs a self-signed server certificate. Setup must support routine certificate replacement/updates. Invalid certificate material blocks startup; no HTTP fallback. Agent messaging uses NATS over WSS/TLS on TCP 443 under DEC-085; private Server-to-broker and broker-cluster links use native NATS/TLS. |
| DEC-053 | **OWNER-APPROVED; Agent edge transport refined by DEC-085/DEC-088** | NATS is the persistent message switch between Agents and Master services. Normal Agent traffic uses NATS; Agents do not poll the Master API or accept inbound connections. Agent-facing transport is NATS over WSS/TLS on TCP 443; private links use native NATS/TLS. Each Agent presents its individual device certificate for mTLS and verifies broker PKIX/DNS SAN plus exact SPIFFE URI with `InsecureSkipVerify=false`. Core NATS is live routing; JetStream/Object Store provide durable messaging and chunked package transfer; SQLite remains authoritative. |
| DEC-054 | **OWNER-APPROVED PRODUCT SCOPE** | Euryphos is an overarching corporate endpoint-management platform for fleet-wide, low-latency information gathering, system insight, issue remediation and controlled changes. It must query broad OS-specific facts (examples include installed software, system time, Windows registry and Linux kernel data) and support policies that continually enforce desired state. “Unlimited clients instantly” is the scale and responsiveness ambition, not a literal infinite-capacity or zero-latency claim; measurable service objectives and capacity must be established. |
| DEC-055 | **OWNER-APPROVED AGENT DEPLOYMENT** | Agents are installed independently through the organization's existing deployment method (for example Configuration Manager/SCCM, manual installation or Linux automation). Installation must provision the required trust-root material. The Server does not install Agents or acquire endpoint privileges remotely. |
| DEC-056 | **OWNER-APPROVED AGENT PRIVILEGE** | The Agent service must run with root-level privileges on Linux and SYSTEM-level privileges on Windows, without prompting an interactive endpoint user, so it can inspect and manage the operating system and hardware. Exact service identity, platform implementation and protection against misuse remain engineering/security design work; do not quietly replace this requirement with an unprivileged service model. |
| DEC-057 | **OWNER-APPROVED ADMINISTRATOR AUTHORIZATION** | The management Console must use fine-grained RBAC. Every management capability/sub-capability must have its own permission so rights can be assigned to individual administrators and groups. The authorization model must integrate with Active Directory. Exact federation/directory protocol, group mapping, MFA and break-glass behavior remain open. |
| DEC-058 | **OWNER-APPROVED SETUP RESPONSIBILITY** | The Setup application/tool must manage the Euryphos Server stack across its servers: server-to-server certificates, service control/restarts, shared stack settings, coordinated software updates and server reboots. Exact cluster topology, orchestration order, availability model and recovery workflows remain to be specified. |
| DEC-059 | **OWNER-APPROVED INVENTORY STORAGE BOUNDARY** | The `devices` table stores the core current system/hardware/OS/network identity facts for each computer. Installed-software inventory and performance data are not stored as the `devices` row's core fields; they belong in their own records/data paths. Preserve the previously captured detailed device-field requirements and turn them into explicit collection/acceptance criteria. |
| DEC-060 | **OWNER-APPROVED POLICY BEHAVIOR** | Policies are authored and maintained on the Server, contain executable/code-based logic, and can target an individual device or an optional device group. They are delivered to Agents and persist locally in the Agent's encrypted database file(s). Policies support ongoing desired-state enforcement, periodic evaluation and event-triggered evaluation using system-level monitoring. Group membership selects targets; it does not grant permissions. Policy runtime/language, signing, author permissions, resource limits and conflict/rollback behavior remain open. |
| DEC-061 | **OWNER-APPROVED SECURITY OBJECTIVE** | Euryphos is intended to be deployable from home labs through very large defense contractors and government environments. Security must be designed for that high-assurance use. This is a product objective, not a claim of current certification or compliance; the named baseline, assessment level and evidence requirements remain open. |
| DEC-062 | **OWNER-APPROVED SCALE DIRECTION** | The product must suit small deployments of roughly a dozen endpoints with Master, database and NATS co-located, and scale out to organizations managing more than one million endpoints. Avoid arbitrary built-in fleet ceilings and size server roles to load. Exact throughput, latency, availability and tested capacity are open and must be measured. |
| DEC-063 | **OWNER-APPROVED AGENT PLATFORM SCOPE** | Agent endpoint support is required for Windows 10 and later, Windows Server 2016 and later, and Linux distributions in the Debian, Arch and Fedora families, including their derivatives. macOS is explicitly deferred for now. Exact distribution releases, architectures and support/qualification matrix remain open. |
| DEC-064 | **OWNER-APPROVED AGENT DATA AT REST** | Data that the Agent collects or exchanges with the Server must be stored locally in encrypted database file(s). Encryption format, key protection per operating system, crash-safe writes, backup/recovery and data lifecycle remain open implementation decisions. |
| DEC-065 | **OWNER-APPROVED DEVICE CERTIFICATE LIFECYCLE** | Installation supplies the public Euryphos NATS trust chain, XML Agent configuration and the reusable shared bootstrap credential defined by DEC-071. After restricted bootstrap authorization, the Server creates a new permanent Euryphos device UUID and issues a unique X.509 device certificate signed by the Euryphos issuing CA. The certificate contains the UUID as its cryptographic identity, the reported hardware serial or best available hardware/VM identifier as a signed attribute, and its own separate CA-assigned certificate serial. Subsequent Agent-to-NATS WSS/TLS authentication uses this individual certificate. Server UI/database controls lifetime and renewal window; Agent checks at least daily and on a new Server connection, stages renewal, proves possession, establishes/verifies a new NATS WSS/TLS connection and only then retires the old identity. |
| DEC-066 | **OWNER-APPROVED AGENT XML CONFIGURATION AND CHECK-IN** | Agent installation provisions an XML configuration file containing the variables required for operation, including the Server address and logical check-in interval. Its exact schema and migration from the current JSON implementation remain to be defined. Logical check-ins travel over the persistent NATS WSS/TLS connection; they are not HTTP polling. |
| DEC-067 | **OWNER-APPROVED CHECK-IN RESPONSIBILITIES AND CHANGE REPORTING** | A logical Agent check-in synchronizes pending Server requests, policy updates, certificate-renewal status, current default device information and other pending work/results. The Agent reports its default device-information payload at check-in and when relevant device facts change. Requested collection and task output is persisted locally and transmitted to the Server when communication is available. |
| DEC-068 | **OWNER-APPROVED LOCAL POLICY/DATA STORE** | The Agent uses a local encrypted SQLite database file (or files) for policy tables/state and persisted information collected or exchanged with the Server. Policy code must be able to query the local tables; the exact database encryption implementation remains open. |
| DEC-069 | **OWNER-APPROVED POLICY TRIGGERS** | Each policy has a service-start trigger, one or more system-event triggers, or both. Policies are evaluated at the configured trigger(s); the policy may explicitly skip evaluation on Agent service start. Policies remain capable of ongoing desired-state enforcement. |
| DEC-070 | **OWNER-APPROVED POLICY EXECUTION CONTEXTS** | The Agent's policy/action execution must support running as the privileged Agent service identity and as the currently logged-in user, as appropriate to the action. The exact per-policy context selection, behavior with multiple/no logged-in sessions, and OS-specific implementation remain open. |
| DEC-085 | **ENGINEERING SELECTION — Agent edge transport** | Keep NATS as the fleet connection switch. Agents use persistent outbound NATS over WSS/TLS on TCP 443 with per-device mTLS. The Agent validates the broker chain, validity, ServerAuth EKU and exact provisioned SPIFFE URI against the dedicated NATS trust bundle; it does not use DNS/IP SAN matching as broker identity. A configured DNS hostname is still sent as TLS SNI solely for routing and is not used for certificate-name verification. An optional external L4 load balancer may inspect SNI and distribute new connections across healthy NATS nodes while passing the TLS session through unchanged. The Agent keeps one stable public NATS URL; backend NATS nodes have distinct provisioned SPIFFE identities that must be explicitly allowed for that deployment. The load balancer must not terminate Agent TLS or replace the broker identity. Private Master-to-NATS and broker-cluster links use native NATS/TLS. WSS carries the NATS protocol after the WebSocket upgrade, not ordinary HTTPS REST. Reconnect, health checks, WebSocket ping/idle behavior, SNI routing and backend-node identity rotation require integration qualification. |
| DEC-086 | **OWNER-APPROVED FOSS REQUIREMENT — SBOM tooling** | Externally developed SBOM and analysis tools must be FOSS. Baseline CI/release tools: Syft (Apache-2.0), Grant (Apache-2.0), and govulncheck (BSD-3-Clause). Generate SPDX/CycloneDX artifacts; pin and verify releases; inspect transitive licenses; unknown license data requires review. Go vulnerability database records are CC-BY 4.0 and require attribution. Grype (Apache-2.0) is conditional on auditing and excluding any incompatible upstream data feeds; do not assume the combined database has the scanner's license. Tools are not product runtime dependencies; endpoint-side scanning requires separate coverage/performance qualification. |
| DEC-087 | **OWNER-APPROVED DEPLOYMENT TOPOLOGY** | Euryphos consists of three independently deployable server-side components: Master, SQL database and NATS. They may all run on one host, each run on a separate host, or use any supported combination of co-location and separation. This is a deployment choice based on the environment, not separate product architectures or fixed small/enterprise profiles. Master connects to configured SQL and NATS endpoints. SQL remains authoritative application state; NATS is the messaging layer, not the system of record. An external SNI-aware load balancer is optional infrastructure for shared-IP ingress and/or distributing new Agent connections across multiple NATS nodes; it is not required for a single NATS node. The NATS load-balancing path uses TLS passthrough so Agent-to-broker TLS and SPIFFE verification remain end-to-end. The current SQLite implementation is local-file based and must not be placed on a network share; remote SQL deployment requires a supported client/server SQL backend and is not yet implemented or selected. |

### Current implementation facts — not approval

- The Agent supports HTTPS by default, but a persisted explicit HTTP test exception still exists.
- **RESOLVED IN CURRENT MAIN:** DEC-052 mandatory HTTPS-only browser/API/Setup ingress is implemented. The Server requires its Master HTTPS identity and server name before startup, serves application routes from the TLS listener (default TCP 443), rejects port-80 listener addresses, and does not start a plaintext compatibility listener. CI passed; Debian 13 clean-install/upgrade and certificate-recovery qualification remain.
- Device mTLS support exists in both repositories, but the dedicated server listener is disabled by default and the Agent uses it only when explicitly configured. The current default path still permits bearer-authenticated device requests.
- The current PKI code has a hard-coded 90-day endpoint leaf lifetime; the server renewal-staging endpoint has a hard-coded 30-day eligibility window. These are implementation values, not the approved customer policy in DEC-003.
- NATS broker/Master health-probe foundations exist. Persistent NATS Agent transport is not implemented.

### Proposed, not approved
- The exact scope of the reusable shared bootstrap credential (per Euryphos Server deployment versus another scope), package/config generation, rotation and abuse-control settings remain open under DEC-071. The bootstrap-only model itself is owner-approved.
- Group targeting is owner-defined under DEC-084: connected devices exist independently, and groups are optional collections for selecting targets. Define membership management and rule/directory synchronization without making group membership an enrollment prerequisite.
- The remote database backend and partitioning model remain unselected. Do not infer that SQLite can be shared between hosts.
- Exact NATS cluster sizes, gateways, leaf-node placement and broker capacity remain subject to measured workload tests.
- NATS bootstrap account mechanics, exact subject names, inbox/reply isolation, message schema and rate-limit thresholds require engineering design and testing; they must preserve bootstrap-only permissions and per-device identity isolation.
### Open owner decisions — block dependent implementation

| ID | Decision required | Why it matters | Status |
|---|---|---|---|
| DEC-005 | **RESOLVED — OWNER-APPROVED BY DEC-065/072** | Normal Agent NATS authentication uses a unique Server-issued per-device X.509 client certificate. The permanent Euryphos device UUID is its cryptographic identity; hardware serial is a signed attribute, not the identity key. | Bootstrap credential lifecycle is DEC-071; lost-identity recovery remains open under DEC-044. |
| DEC-006 | **SUPERSEDED by DEC-053** | A separate Agent HTTP API hostname/listener/certificate is no longer the target. Agents use assigned NATS broker endpoints; administrator/Setup HTTPS is covered separately by DEC-018. | **RESOLVED — SUPERSEDED** |
| DEC-007 | **SUPERSEDED by DEC-053** | The legacy Agent HTTP test exception is not an intended product transport. Normal Agent management uses NATS over WSS/TLS under DEC-085; retire legacy Agent HTTP routes. Browser, administrator and Setup HTTP surfaces remain HTTPS under DEC-052. | **RESOLVED — SUPERSEDED** |
| DEC-008 | What formal assurance baseline applies: for example, CMMC 2.0 / NIST SP 800-171, NIST SP 800-53 controls, FIPS 140-3 validated cryptography, a customer-specific overlay, or a hardening target without a certification claim? | Drives crypto modules, evidence, access control, logging, development and release qualification. | **OPEN OWNER DECISION** |
| DEC-009 | Administrator authentication and directory integration | Active Directory compatibility is owner-required; fine-grained capability-level RBAC for individuals/groups is owner-approved under DEC-057. | Select AD DS integration method, Entra/hybrid support, OIDC/SAML, MFA, smart-card/PIV/CAC, session lifetime and break-glass recovery. |
| DEC-010 | **RESOLVED — OWNER-APPROVED BY DEC-056** | Agent service runs as Linux root / Windows SYSTEM without interactive prompts so it can perform full endpoint and hardware management. | Platform-specific service configuration and safeguards remain engineering work; do not re-open the product privilege requirement. |
| DEC-011 | **RESOLVED — OWNER-APPROVED AUTOMATIC RENEWAL BY DEC-065** | Server settings define endpoint certificate lifetime and renewal window. Agent checks at least daily and on a new Server connection and automatically renews when eligible. | Safe staging, cutover, overlap, recovery and revocation must still be implemented and qualified; no per-device approval is specified for routine renewal. |
| DEC-012 | **SUPERSEDED by DEC-053** | NATS is the approved Agent message switch, not merely an optional health probe. The current runtime still implements only the local Master health probe. | Implement the message contracts, subject permissions, broker topology, remote placement and recovery. |
| DEC-013 | What customer control is required for inventory/telemetry retention, audit retention, data deletion/export and backup cadence? | Determines database growth, legal hold, reporting and restore behavior. | **OPEN OWNER DECISION** |
| DEC-014 | What initial fleet size and availability target must be supported? | SQLite remains current embedded storage. The owner wants database and broker roles deployable on the Master or on dedicated nodes according to load; this does not yet set a scale or HA target. | **SCALE AND AVAILABILITY TARGET OPEN** |



### Additional major decisions requiring owner review

The "current" column records implementation facts, not approval.

| ID | Area | Current implementation / prior assistant proposal | Owner decision required |
|---|---|---|---|
| DEC-015 | Enrollment identity recovery (initial bootstrap is decided by DEC-071) | The current legacy HTTPS flow submits administrator/enroller credentials and creates a pending device; it is transitional and conflicts with DEC-053/DEC-016. The approved first-enrollment method is the reusable shared package bootstrap credential in DEC-071. | Define how an existing device may safely recover/reclaim its identity when its private key/certificate or local state is lost, corrupted, expired, revoked or replaced (reinstall, VM rollback/clone, disk loss or hardware change). Decide the proof required to reclaim the existing UUID rather than registering a new device, whether operator approval or a separate one-time recovery credential is required, and the audit/revocation consequences. |
| DEC-016 | **OWNER-DIRECTED — NO MANUAL DEVICE APPROVAL** | Agents are installed on endpoints through external deployment tooling with local root/Administrator privileges. The Agent initiates authenticated outbound enrollment through NATS over WSS/TLS on TCP 443 under DEC-085. The Server must not install the Agent or require a second human approval after a valid, authorized enrollment request. Current code still creates pending devices and exposes an Approve action; that is an implementation mismatch to remove. | No manual device-approval policy is needed. Enrollment authorization and bootstrap/recovery remain governed by DEC-015. |
| DEC-017 | Duplicate and volatile-device reconciliation | Owner direction: Server/database maintenance jobs must identify duplicate device records using hostname and/or serial number and reconcile their information. Volatile VMs can be created and destroyed frequently, so duplicate/stale records can accumulate. Current SMBIOS UUID and serial/manufacturer/model matching is implementation, not final approval. | Define matching hierarchy and confidence, hostname reuse/renames, missing or duplicated serials, VM/hypervisor identity, ephemeral-device expiry, automatic merge versus review, canonical-record selection, and preservation of history/jobs/audit when merging. |
| DEC-018 | **IMPLEMENTED — target qualification pending** | Current main requires a Master HTTPS identity and configured server name, serves browser/admin/API/Setup routes from the TLS listener, rejects port 80 and has no plaintext compatibility listener. Agent API/mTLS routes remain transitional pending the approved NATS WSS transport. | Complete Debian 13 clean-install/upgrade, certificate replacement/recovery and reverse-proxy qualification. No HTTP surface may use plaintext. |
| DEC-019 | **RESOLVED — OWNER-APPROVED BY DEC-065/072** | After authorized bootstrap, normal Agent-to-NATS communications authenticate with the individual Server-issued X.509 client certificate bound to its permanent Euryphos device UUID. Hardware serial is a signed device attribute. | Implement NATS client-cert validation, strict per-device subject authorization, revocation and rotation. Lost-identity recovery remains open under DEC-044. |
| DEC-020 | **RESOLVED — IMPLEMENTED under DEC-052** | Browser, administrator APIs and Setup use the mandatory HTTPS listener; port 80 and HTTP fallbacks are prohibited. Legacy Agent HTTP/mTLS routes remain transitional until NATS/WSS is available. | **RESOLVED — Debian 13 deployment qualification remains** |
| DEC-021 | **SUPERSEDED by DEC-053** | Current Agent polls the HTTP(S) JSON API roughly every 30 seconds; persistent push is not implemented. | Replace polling with persistent outbound NATS over WSS/TLS and server-published commands/events. Implement reconnect, acknowledgements, replay, backpressure and recovery. |
| DEC-022 | NATS broker topology | Current NATS v2.15.3 is loopback-only; the Master has a restricted mTLS health probe. | Independently scale broker nodes/clusters. Use gateways between clusters rather than one giant flat cluster; leaf nodes are optional site-level bridges. Implement identity, trust, ACLs, HA and recovery. |
| DEC-023 | **SUPERSEDED by DEC-053** | Persistent Agent connections, per-device identities and scoped subjects are now approved target requirements; they are not implemented. | Implement and qualify broker authentication/authorization, bootstrap, delivery, reconnect, proxy/firewall compatibility and scale. |
| DEC-024 | Server-authored executable policies | Owner-approved behavior: policies are maintained on the Server, contain code-based logic, can target individual devices or optional groups, arrive over NATS and persist in encrypted Agent DB file(s). They support continuous desired-state enforcement and periodic/event-triggered evaluation. | Define policy language/runtime and packaging, signing and publishing authority, versioning, precedence, expiry, offline behavior, execution limits, rollback, conflict handling and reporting. |
| DEC-025 | Offline policy execution | Target policies persist locally and may continue enforcing desired state when disconnected, subject to the final policy and authorization rules. | Define which policy actions may execute offline, how long authorization remains valid, how revocation/expiry is enforced, and how local drift/results reconcile after reconnect. |
| DEC-026 | Agent timing defaults | Current code uses a 30-second heartbeat/job-poll cycle and 15-minute full inventory cycle. Polling is superseded; NATS protocol keepalive is separate from business heartbeat. | Define heartbeat/presence cadence, inventory refresh, metrics sampling, retry/backoff and maintenance windows. |
| DEC-027 | Job timeouts and recovery | Current Agent job deadline defaults to four hours (configurable 60 seconds–24 hours in the handoff); a server receive lease is ten minutes. Agent journals in-flight jobs and does not blindly replay uncertain work. | Are these values acceptable? Define per-action timeout policy, job expiry, cancellation, retry limits, pause/resume, offline duration, and how an operator resolves an indeterminate outcome. |
| DEC-028 | Agent configuration authority | Current Agent config is a local JSON file with server URL, device identity/credential, intervals, job timeout, CA trust file, optional mTLS API URL, HTTP test exception, GPS privacy setting and pending-job state. There is no general remote configuration-policy engine. | Which settings must be local-only, server-managed, or locally overridable? Define precedence, audit, config versioning, secret rotation and behavior if the server sends a value that conflicts with local security/privacy restrictions. |
| DEC-029 | Local configuration storage | Linux config is documented at `/etc/euryphos/agent.json`; Windows uses ProgramData. Linux credentials/key files use restrictive permissions. Windows DPAPI/ACL-protected key storage and macOS Keychain are incomplete. | Confirm config paths, encryption-at-rest requirements, key protection per OS, tamper detection, backup/restore and whether local administrators can inspect or change configuration. |
| DEC-030 | **OWNER-APPROVED — PRIVILEGED AGENT SERVICE** | The Agent must run as Linux root / Windows LocalSystem (SYSTEM) without interactive user prompts to inspect and manage the endpoint. | Define the exact service accounts/privileges and platform mechanisms, protected helper boundaries if any, service sandboxing that does not defeat required management access, and installer/update/recovery behavior. Do not substitute an unprivileged service as the product requirement. |
| DEC-031 | Policy execution and management actions | Owner direction requires code-based policies capable of carrying out the required system changes; this goes beyond the currently implemented typed inventory/service-control actions. | Decide supported policy languages/runtimes (for example native Go modules, PowerShell, shell or another portable runtime), signed bundle format, publisher trust, authoring/publishing rights, parameterization, audit/output capture, limits and whether standalone ad-hoc scripts are also supported. |
| DEC-032 | Patch lifecycle | Patch scan/install is not implemented. Roadmap text proposes OS/package-manager-aware discovery, approval, staged deployment, verification and rollback. | Define patch sources and behavior for Windows Update, apt, dnf, pacman and atomic systems; patch rings, approval levels, deadlines, reboot rules, maintenance windows, rollback and emergency security updates. |
| DEC-033 | Software deployment | Install/uninstall executors and software catalog are not implemented. Prior design text proposes signed artifacts and hash/provenance validation. | Define catalog ownership, supported package types, approved repositories, internal artifact hosting, signature/hash requirements, install context, uninstall rules, detection and rollback. |
| DEC-034 | Configuration management | Desired-state configuration, drift detection and remediation are not implemented. Prior proposal describes versioned signed policies and conflict/precedence handling. | Define what configuration domains are controlled, how profiles/policies are assigned, precedence, exceptions, compliance reporting, remediation cadence and whether users can override settings locally. |
| DEC-035 | Core device inventory | Owner-approved boundary: the `devices` table contains major current system facts; installed software and performance data are stored separately. Earlier detailed field requests cover identity, FQDN/hostname/domain/OU, serial/SMBIOS, OS, hardware, CPU/memory, BIOS, battery, boot, time zone, network interfaces/configuration and connection state. | Confirm the final field-by-field schema, platform collection source, freshness/unsupported states, privacy exclusions, and which fields are current-only versus historical. Preserve the separate software and performance data paths. |
| DEC-036 | Performance telemetry | Performance data is separate from the core `devices` row. The overall product may collect broad system facts, but no sampling/retention/alerting policy has been approved for time-series performance telemetry. | Define counters, event sources, sampling triggers/cadence, local buffering, server retention/rollups, query/graph/alert needs and strict CPU/memory/disk/network overhead budgets. |
| DEC-037 | GPS and privacy boundaries | GPS is not currently collected. Agent configuration defaults it off and the docs say a remote policy cannot override local disablement. Your requirement confirms a client-level ability to disable GPS; the default and remote-override rule were assistant-selected. | Confirm default state, whether the local Agent setting is an absolute opt-out, whether an administrator can request/enable collection, accuracy limits, retention, audit, and which platforms can provide coordinates. |
| DEC-038 | Data lifecycle and retention | Owner direction requires Agent-collected and Agent-exchanged data to reside in encrypted local database file(s). Server SQLite remains the current single-host durable store. | Define which data categories are retained locally and centrally, current versus historical state, retention periods, export/deletion, archival, legal hold, backup cadence, restore objectives and encryption/key management for server-side storage. |
| DEC-039 | Audit assurance | Audit entries exist for user, job and Setup/PKI operations. A tamper-evident/immutable audit architecture, external SIEM export and retention/alerting requirements are not fully defined. | Define mandatory event fields, actor/target/authorization/target snapshot/correlation IDs, tamper evidence, write access, retention, export/SIEM, alerting and audit access controls. |
| DEC-040 | Administrator authentication and directory integration | Owner-approved requirement: administrative access is RBAC-controlled and must be Active Directory-compatible. Current local `admin`/`enroller` accounts are implementation only. | Select AD DS integration method (for example LDAP/Kerberos or a federation layer), Entra/hybrid support, OIDC/SAML, MFA, smart-card/PIV/CAC, session lifetime, group synchronization and break-glass recovery. |
| DEC-041 | **OWNER-APPROVED — GRANULAR RBAC** | Each management capability and sub-capability requires a distinct permission that can be assigned to individual administrators and groups, with Active Directory group compatibility. | Define resource scope (whole fleet, site, group, device), role/group mapping, delegated administration, separation of duties, sensitive-operation controls, multi-customer boundaries if needed and permission-change audit. |
| DEC-042 | PKI hierarchy and crypto profile | Current implementation includes an Euryphos two-tier CA (offline root/online issuing intermediate), role-specific certificates, P-256 Agent keys/CSRs, certificate-purpose/EKU/SAN checks, CRL validation and protected key slots. Some details were selected during implementation. | Approve or replace the CA model, algorithms/key sizes, certificate profiles, key custody/HSM expectations, CA lifetime/rotation, customer-CA integration, CRL/OCSP strategy, backup/recovery and FIPS requirements. |
| DEC-043 | Automatic certificate renewal workflow | Owner-approved DEC-065: Server-configured certificate lifetime and renewal window; Agent checks daily and on a new Server connection and automatically renews when eligible. Current implementation still has staging/activation gaps. | Implement proof-of-possession, overlap, safe activation/rollback, revocation/CRL enforcement, offline/expired-device recovery, failure retry behavior, fleet visibility and audit. Routine per-device renewal approval is not required by the current direction. |
| DEC-044 | Certificate recovery and revocation | Current device revocation blocks identity through server-side device/certificate state; endpoint rotation does not yet publish a complete new device CRL lifecycle. Expired/lost Agent identity recovery is not complete. | Define lost key, expired cert, cloned device, compromised endpoint and CA compromise procedures; who may re-enroll, whether a one-time recovery credential exists, required approval, CRL publication and recovery audit. |
| DEC-045 | Server, database, broker and Setup topology | Small deployments may co-locate Master, database and NATS; larger deployments separate roles according to load. Owner-approved Setup responsibility includes server-to-server certificates, service restarts/control, stack settings, coordinated updates and server reboots. | Define cluster membership/discovery, supported node roles, remote database choice, HA/failover, rolling maintenance order, quorum/consistency, backup/restore, node replacement and recovery. SQLite remains local to one host and must not be shared. |
| DEC-046 | **OWNER-APPROVED SCALE DIRECTION** | Home-lab deployments may have roughly a dozen endpoints; the architecture must also scale to organizations with more than one million endpoints, with no arbitrary built-in fleet ceiling. “Unlimited instantly” is an ambition for broad low-latency fleet communication, not a literal infinite-capacity or zero-latency guarantee. | Define measurable latency/throughput SLOs, availability/failover goals, workload profiles, tested fleet sizes, reconnect-storm behavior and capacity per Master/database/broker topology. |
| DEC-047 | Network boundaries | Agents initiate outbound connections; target transport is NATS over WSS/TLS on TCP 443 to assigned brokers, not inbound access to endpoints. | Define reachable broker seeds, client port, L4 load balancing, outbound-only firewall rules, proxies, gateway/leaf routing and certificate trust distribution. |
| DEC-048 | Server/Agent update model | Server has tagged-release/provenance verification foundations; Agent has no complete signed self-update/rollback lifecycle. The Agent Linux bootstrap currently downloads source from GitHub and builds locally. | Decide release cadence, update rings, automatic vs operator-approved upgrades, signed artifacts/provenance, offline repos, rollback, compatibility matrix, pinning and emergency patch process. |
| DEC-049 | **OWNER-APPROVED SETUP STACK MANAGEMENT** | Setup is responsible for managing the Euryphos server stack across its constituent servers, including certificates, service lifecycle, stack-wide settings, coordinated upgrades and reboots. | Define Setup's supported node topology, authentication/authorization, discovery, staged/rolling operation, maintenance windows, progress reporting and recovery from partial cluster upgrades. |
| DEC-050 | Server-side configuration defaults | Defaults for online/offline grace, stale-job alerts, certificate expiry bands, Setup handoff and other time windows exist in implementation. They are not all recorded as owner-approved product defaults. | Review each customer-visible timeout/threshold and decide defaults, allowed ranges, configurability, per-customer overrides and audit behavior. |
| DEC-051 | High-assurance product baseline | Owner confirms the target environments include home labs, major defense contractors and government use, with security suitable for high-assurance deployments. This is not a certification claim. | Select actual required controls/assessments (for example CMMC level, NIST 800-53/800-171, FIPS 140-3 validated cryptography, STIG or customer-specific overlays), validation evidence and release claims. |
| DEC-071 | **OWNER-APPROVED: REUSABLE SHARED PACKAGE BOOTSTRAP CREDENTIAL; SCOPE OPEN** | Agent installation uses a reusable shared bootstrap credential distributed with the Euryphos Agent installer/package or its install-time configuration. The same credential may be used by Configuration Manager deployment, manual installation and non-domain-joined devices; enrollment does not depend on a Configuration Manager-to-Euryphos API integration or a unique per-machine secret delivery channel. Treat the credential as extractable by anyone who obtains the package. It authorizes only creation of a new device identity and issuance of that device's certificate; it is never a normal NATS credential and grants no access to existing devices, fleet data or other device subjects. | Define package/config generation and delivery, credential scope (recommended: specific to one Euryphos Server deployment, not a universal product-wide secret; owner confirmation pending), rotation/revocation and overlap, optional enrollment profile/group scope, rate limiting/abuse monitoring, audit, and behavior for duplicate hardware identifiers. A person with the package can simulate enrollment and create a bogus new device; strict identity binding and NATS ACLs must prevent impersonation or lateral access. |
| DEC-072 | **OWNER-APPROVED CERTIFICATE IDENTITY STRUCTURE; HARDWARE FALLBACK OPEN** | Every device certificate contains the permanent Euryphos device UUID as its cryptographic identity, the hardware serial number as a signed device attribute, and the certificate's separate CA-assigned serial number. Hardware identifiers help discovery and duplicate reconciliation; they are not the permanent cryptographic identity. | Define fallback hierarchy when serial is absent/generic/duplicated, especially VMs: SMBIOS/system UUID, motherboard/product identifiers, hypervisor/cloud instance ID and other stable platform IDs. Treat MAC address as a supporting last-resort signal, not sole identity, because it can change or be cloned. Define hardware replacement and VM clone/snapshot behavior. |
| DEC-073 | XML configuration schema and authority | XML is the owner-specified on-disk format; current Agent implementation uses JSON and must migrate. The target endpoint is the NATS broker address/seed list, not the browser Console URL. | Define the XML schema, broker endpoint discovery/seeds, check-in interval, required/optional values, local-only versus Server-managed settings, secret/trust material handling, authenticated updates/reload, precedence, versioning and compatibility. |
| DEC-080 | PKI purpose separation and trust distribution | Agent install supplies public CA trust material, and device certificates are signed by the Euryphos issuing CA. Broker server authentication and Agent client authentication are different certificate purposes. | Should one offline root issue separate purpose-specific intermediates for NATS server certificates and endpoint-device certificates, or should one intermediate issue both with strict EKU/profiles? Define trust anchors distributed to Agents, CA rotation/overlap and ensure no CA private key is ever distributed to endpoints. |
| DEC-081 | **OWNER-APPROVED CLIENT-SIDE CHECK-IN STAGGERING** | Agent XML configuration must include a configurable stagger range/window so scheduled check-ins and startup/reconnect activity are spread across time instead of synchronizing a large fleet. The stagger should be unique and stable per Agent where practical, with extra jitter on startup/reconnect. | Define exact XML fields, bounds, deterministic phase calculation, install-time seed before the Euryphos UUID exists, behavior after clone/restore, and defaults only after fleet load testing. The configured check-in interval determines average work rate; staggering reduces peaks, not total work. |
| DEC-082 | Bulk policy rollout and server-side admission control | Immediate NATS notifications are owner-approved, but one million Agents may receive the same policy change or urgent request. Client staggering alone cannot prevent server/broker/database overload. | Design wave/ring rollout, bounded downloads, per-broker/server concurrency and queue limits, backpressure, retry-after guidance, priority/urgent bypass and progress visibility. Preserve prompt notification; pace the expensive fetch/apply/execute work for non-urgent bulk changes. |
| DEC-083 | Policy execution context and check-in loop | Owner direction: newly downloaded/activated policy runs immediately; when no policy changes, Agent loops its local policies. Policies have service-start and/or system-event triggers and can execute as Agent service or logged-in user. | Decide whether existing-policy loop executes every policy each check-in or evaluates triggers and runs only policies due. Define whether check-in itself is a trigger, how immediate first-run interacts with `skip on service start`, and how duplicate/concurrent executions are suppressed. |
| DEC-084 | **OWNER-APPROVED: PER-DEVICE SECURITY AND OPTIONAL GROUP TARGETING** | Each connected device is a first-class fleet device, independent of group membership. Groups are optional collections used to select targets for policies, information queries/questions and tasks/actions. Static membership and rule-based membership organize targeting; membership itself does not grant permissions. Every Agent reports its own data and acts only on work authorized for its own Server-assigned UUID and individual certificate. Strict NATS subject permissions prevent access to other devices, fleet data, Agent-to-Agent communication and relay/proxy use. | Define consistent group membership management and target resolution across static/manual membership, dynamic rules and directory-derived attributes (AD on Windows and equivalent Linux identity/directory facts). Define target snapshot/history behavior for queries, policies and tasks. Maintain separate RBAC and per-device authorization. Duplicate hardware identifiers must never cause another UUID/certificate to be claimed or reused. |
| DEC-074 | **RESOLVED — OWNER-APPROVED IMMEDIATE NATS PUSH** | Newly assigned policies, administrator information requests and urgent commands are pushed to connected Agents over NATS when published; Agents do not wait for the next scheduled check-in to learn about new work. Scheduled check-in remains a reconciliation/synchronization cycle. | Define bulk rollout pacing, policy-download/activation staggering, urgent bypass, broker/Server rate limits and check-in interval/jitter settings so mass updates do not overload the fleet control plane. |
| DEC-075 | Default inventory and change triggers | Agent reports core default device information at check-in and when relevant device details change. | Finalize the core payload fields, change-detection sources/debounce rules and how changes are distinguished from stale/unavailable collection. Preserve the `devices` versus software/performance data separation. |
| DEC-076 | System-event monitoring | Policies can fire on system events and may also run at service start. | Define the initial Windows/Linux event catalogue (e.g. service state, registry/configuration, process, file, network, boot/logon, package/kernel changes), subscription mechanism, filtering, durability while offline and overhead limits. |
| DEC-077 | Policy execution identity | Agent must execute policy/action code either as its privileged service identity or as the logged-in user where appropriate. | Does each policy/action explicitly select `Agent service` or `logged-in user` context? What should happen with no logged-in user, multiple concurrent sessions, disconnected sessions, privilege elevation and user session changes? |
| DEC-078 | Local SQLite encryption/key management | Encrypted SQLite is owner-approved for local Agent policy and collected/exchanged data. | Choose the encryption implementation and keys per OS, protection against offline disk theft, key rotation/recovery, integrity, crash consistency, file lifecycle, performance and backup/restore. Establish the realistic trust boundary against local root/SYSTEM administrators. |
| DEC-079 | **OWNER-APPROVED POLICY SYNCHRONIZATION SEQUENCE; TRIGGER SEMANTICS OPEN** | During check-in, Agent checks for policy revisions. If a new/changed policy exists, it downloads and validates the policy, stores/applies the new revision in local encrypted SQLite, and executes the newly accepted policy immediately. If no policy changed, Agent uses its existing local policy set and loops through it for evaluation. | Clarify whether that loop evaluates each policy's trigger/eligibility and runs only due policies, or executes every active policy on every check-in. Define interaction with service-start and system-event triggers and duplicate-run suppression. |

Current open design priorities: migrate the implemented restricted shared-credential HTTPS bootstrap to the approved NATS bootstrap exchange ([P3.1.1a issue #53](https://github.com/gitarman94/Euryphos/issues/53)); then resolve shared bootstrap credential scope, packaging, rotation and abuse controls (DEC-071); device identity recovery and hardware fallback/clone handling (DEC-015/044/072); NATS certificate trust-role separation (DEC-080); group membership management and consistent targeting for policies, information queries and tasks/actions ([P7.4 issue #54](https://github.com/gitarman94/Euryphos/issues/54), DEC-084); XML/broker endpoint schema (DEC-073); check-in stagger and server-side rollout pacing (DEC-081/082); and policy trigger/execution semantics (DEC-083/079). The code language/runtime remains explicitly deferred. Continue dependency-ready NATS and certificate implementation without converting unresolved details into defaults. Ask and record answers one at a time; do not bundle unanswered choices into an implementation assumption.



---

## Current cross-repository readiness checkpoint

**Snapshot:** 2026-12-07

**Assessment:** Server-side WSS, auth-callout, device authorization and the NATS bootstrap enrollment handler are merged. The Agent now has an opt-in one-time NATS enrollment path under review. Normal Agent runtime still uses HTTPS for heartbeat, inventory and jobs; production NATS transport is not complete.

- **Server PR #76 merged to main** at `86fbf7d0`: loopback-only WSS listener, TLS 1.3 hybrid P-384 + ML-KEM-1024, standard TLS certificate verification plus exact broker identity, and NATS auth-callout foundation.
- **Server PR #77** was merged into the PR #76 branch and is included in the above main merge: NATS auth-callout request verification, bootstrap credential validation, device certificate/current-CRL authorization and narrow per-device subject grants.
- **Server PR #79 merged to main** at `c179efc6`: one-time NATS bootstrap enrollment handler. It binds the auth-callout-approved client IP and private inbox, consumes the capability on first use, validates bounded protocol-v1 enrollment facts, throttles/audits failure and creates the approved device plus audit row in the same SQLite transaction used by HTTPS enrollment.
- **Agent PR #24 merged to main** at `dfad8909`: reply permission is exactly `<session-prefix>.*.*`, matching the NATS Go 1.48 request mux; it does not grant broad `_INBOX.>` access.
- **Agent PR #25 merged to main** at `85dac20d`: one-time NATS bootstrap is available with explicit `--enroll-once --nats-bootstrap`, a separate broker CA and exact SPIFFE allowlist. HTTPS remains default and the normal Agent cycle still uses HTTP.
- **Completed Server/Agent foundations:** SQLite enrollment and audit, shared atomic enrollment transaction, Server NATS bootstrap subject handler, Agent NATS bootstrap caller, local Agent private-key/CSR preparation, Server-issued endpoint certificate endpoint, protected Agent certificate storage, current issuer/CRL verification, auth-callout and scoped per-device JWT permissions.
- **Next qualification:** live-broker integration between the actual Agent request helper and Server auth-callout/bootstrap handler, with device row/audit assertions and replay/cross-session denial.
- **Still outstanding:** moving CSR/certificate issuance through NATS; normal certificate-authenticated Agent NATS runtime; durable Server outbox and encrypted Agent journal; offline replay/reconciliation; push and logical check-in.
- The Agent's final XML config schema remains an explicit owner/product requirement. PR #25 deliberately supplies temporary bootstrap transport settings through environment variables and does not claim the final XML contract.
- NATS WSS remains loopback-only in Setup. External WSS/DNS-SAN provisioning, remote NATS/SQL placement, clustering, and Debian 13 / Proxmox CT qualification are still unimplemented or unqualified.

- Euryphos-Agent PR #1 P5.1.1 merged: HTTPS-by-default, persisted HTTP test exception and redirect refusal. PR-head runs #46876173692/#46876127709 and post-merge main #46876430949 passed.
- Euryphos-Agent PR #2 P5.1.2 merged: bounded customer CA trust bundle, appended to system roots with normal chain/hostname verification. PR validation and post-merge main #46877805329 passed.
- Euryphos-Agent PR #3 P5.1.2a merged: Linux installer seeds `server_ca_file` before first enrollment via `--server-ca-file` / `EURYPHOS_SERVER_CA_FILE`. PR push/PR runs #46878627957/#46878639629 and post-merge main #46878835211 passed.
- Euryphos-Agent PR #4 P5.1.3a merged at `7f9888e962fa2525ef210cf5fb685056e2ec2fbd`: Linux generates a protected P-256 device key and exact device-URI CSR. Final push/PR #46880842609/#46880847732 and post-merge main #46881117069 passed.
- P5.1.3b merged in Server PR #46 (`12c3cbb9920abe5e03c92166652e0c416560c65a`) and Agent PR #5 (`5f66946de4eedbe9a1ee8bee42a5f8208946795d`). Server authenticates the matching approved device, validates and issues a client-auth certificate, stores public metadata and returns exact retries idempotently; Agent validates/stores the chain without exporting its private key. Server final push/PR #46885323497/#46885337755 passed; Agent push/PR #46884539366/#46884798020 and post-merge main #46885041518 passed.
- **Server P5.1.3c1 merged:** PR #49 at `f37a7fb06c1db2c87e4ada01b589ca8d4b870565`. The separate Agent API mTLS listener is opt-in on `:8443`, uses a dedicated protected `agent` service certificate, requires verified client certificates, exposes only five endpoint routes, binds URI SAN to the approved device/certificate DB record and checks the current CRL. Original implementation branch CI #46890065233 passed all 31 steps. The listener remains disabled by default.
- **Agent P5.1.3c2 merged:** Euryphos-Agent PR #9 at `eef93ede1b3841c04cf8e1486b0012b161ecab8d`. When `agent_api_url` is configured, heartbeat, inventory and job requests use the dedicated mTLS listener with no bearer Authorization header and no bearer fallback. Certificate enrollment remains on the existing HTTPS origin; mTLS mode requires HTTPS for both origins. Agent CI #46899659093 and Go validation #46899659223 passed tests, vet, Linux build, Windows amd64 and macOS arm64 cross-builds.
- **P5.1.3c3 server integration test passed:** `TestDeviceMTLSListenerPerformsRealTLSClientAuthentication` is included in `go test ./...`; server CI run #46901226560 passed. It exercises a real TLS client-auth handshake, bearer-only rejection, wrong-device binding, pending/merged state, expired certificate metadata, DB revocation and CRL revocation. The Agent live qualification harness merged in Euryphos-Agent PR #10 at `eccb391b522f113f23d393b476156eea73bb6c0f`; Agent CI #46900877581 and Go validation #46900879304 passed. Actual disposable Debian 13 CT execution remains outstanding.
- **P5.1.3d1 server-side renewal staging merged:** PR #50 at `122f19d3e1a8adc99c41c81f04d727eaa5f1192d`. Adds schema version 16 rotation records and a dedicated mTLS renewal route. A currently authenticated approved device may stage one replacement certificate within the customer-configured renewal window (90-day default). Endpoint certificate lifetime defaults to 365 days and is configurable independently of the 90-day internal-service leaf profile. Exact CSR retries are idempotent; a different staged CSR conflicts. New certificates must outlive the active certificate's recorded expiry. The active certificate is not replaced or revoked in this increment. Server push/PR validation runs #46951053165 and #46951070650 passed on PR head `f077df5f725418267abc5edbf965362cba0d72d5`.
- **Agent P5.1.3d1a staging:** implemented in open Euryphos-Agent PR #11. Current head `d6c72695d9b7b030e5dff4365db6002b441ccbc3`; push run #46953380527 and PR runs #46953396745/#46953396824 passed tests, vet, Linux build, Windows amd64 and macOS arm64 cross-builds. Not merged yet. The staged key, CSR and certificate remain separate from the active identity.
- **Next renewal slices:** finish review/merge of Agent PR #11; then proof-of-possession activation with overlapping old/new certificate acceptance and recoverable cutover; then old-certificate revocation and CRL publication. Device expiry warnings, administrator recovery, fleet status visibility and actual Debian 13 end-to-end qualification remain required. Do not enable the listener for a live fleet until Debian 13 qualification passes.
- **DEC-052 ingress status:** mandatory HTTPS-only browser/API/Setup ingress, removal of the plaintext API and standalone UI listeners, first-run Master HTTPS identity provisioning and all five Setup HTTPS migrations are committed to `main`. All Server CI checks passed in [run 47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868). PR #51 was closed as superseded because its branch had diverged 239 commits; the source changes were transplanted without overwriting current documentation. Debian 13 clean-install/upgrade, certificate trust and recovery qualification remain open. Agent normal management traffic moves to NATS/WSS/TLS; legacy Agent HTTP/mTLS routes remain transitional.
- The Linux agent service currently runs as root. Windows service installation/lifecycle is missing; macOS is future work. Encrypted agent segment storage, telemetry, NATS persistent agent transport, patch/software/configuration executors and signed self-update remain outstanding.
- Server platform work remains CI-validated but not target-certified. No published product release, real Linux/Windows server-agent vertical-slice qualification, RHEL-family runtime qualification, representative scale/HA test or disaster-recovery drill has passed.

Next: implement the DEC-053 Agent-to-NATS transport before further investing in the direct Agent HTTPS API as a product path. Build authenticated bootstrap, per-device broker identity/subject permissions, Master publishers/subscribers, durable outbox and Agent journal, acknowledgement/replay and reconnect recovery. Preserve the existing Agent certificate/renewal work as identity groundwork, then migrate certificate renewal/revocation messaging to NATS. The old direct-HTTPS mTLS listener and polling cycle are transitional implementation and must not define the final architecture.


## Operator experience

The application has separate operator surfaces, not one mandatory end-to-end journey. **Setup** runs on the administrator workstation for Server installation and host operations. **Server Console** is the browser interface for fleet visibility and management. **Maintenance** handles Server accounts, certificates, database operations, settings, deployment status and audit. **Agents** are installed independently on endpoints through the organization's deployment tooling and initiate their own outbound NATS WSS/TLS connections on TCP 443. The component lifecycle reference documents the distinct internal flows; the Product Manual explains each application area.

## 1. Mission and product direction

### Owner-confirmed product definition — 2026-12-03

Euryphos is an overarching corporate endpoint-management and control platform. It provides low-latency fleet-wide communication to gather broad system information, expose operational insight, remediate issues and push changes. Administrators can ask for OS-specific facts such as installed software, system time, Windows registry values, Linux kernel information and other endpoint data. Server-authored policies can target an individual device or an optional group and continually enforce desired system state through periodic checks and system-event triggers. The Agent performs this work as a privileged, non-interactive service while minimizing user-visible and system-resource impact.

The owner's phrase “unlimited clients instantly” expresses the ambition for fleet-wide responsiveness and no arbitrary architectural endpoint ceiling. It is not a claim of literal infinite capacity or zero network latency. Capacity and latency objectives must be quantified and demonstrated through progressive testing.

This owner-confirmed scope is broader than the current implementation. It is a product requirement, not a statement that these capabilities exist today. See DEC-054 through DEC-064 and the open decision register before selecting runtimes, defaults or security controls.


Euryphos is an enterprise systems-management platform. It is intended to give authorized operators a detailed, searchable, current view of an organization's managed computers and servers, and to let them perform controlled changes across one device, selected devices, groups, or the wider fleet.

Its long-term responsibilities are:

- Inventory and visibility: hardware, operating system, software, services, network, configuration, security posture, certificates, sessions, and operational health.
- Fleet search: find devices using normalized hardware, OS, software/version, service, directory, configuration, patch, and security facts.
- Fleet operations: create authorized jobs against one endpoint, a static group, a dynamic group, or all eligible endpoints.
- Patch and software lifecycle: discover, approve, stage, deploy, verify, report, and where supported roll back updates and approved software.
- Configuration management: assign versioned desired-state policies, detect drift, remediate, and verify.
- Operational evidence: record who requested an action, which targets were resolved, when each endpoint received and executed it, the outcome, and verification evidence.

The governing product loop is:

**Discover → Normalize → Search → Target → Authorize → Dispatch → Execute → Verify → Audit → Report**

A command being accepted, queued, dispatched, received, started, completed, and verified are different states. The UI must not claim success merely because a request was queued or a process returned exit code zero. Remote execution cannot be guaranteed to finish in milliseconds; the goal is immediate server acknowledgement, low-latency dispatch to connected clients, durable delivery to offline clients, and truthful per-device results.

### Product principles

1. Fleet-first: capabilities must work on one endpoint and scale to groups and the estate.
2. Inventory before automation: management decisions use timestamped and queryable facts.
3. Secure by default: administrator, device, command, package, and update identities are authenticated and authorized.
4. Safe operations: large changes require target previews, approval/maintenance controls, concurrency limits, and recovery policies.
5. Honest status: never invent, fabricate, or silently treat missing/stale/unsupported data as current.
6. Resilience: endpoints disconnect, machines sleep, server processes restart, and partial failures are expected.
7. Cross-platform consistency: expose common management concepts while using native platform mechanisms.
8. **Code-based policy execution is an owner requirement.** Policies must be capable of the system changes their logic defines and must continuously enforce desired state. The runtime/language, signing/trust, author permissions, resource limits and audit contract remain open. Do not silently restrict the product to the current typed-action catalog or conflate policy execution with an unrestricted interactive remote shell.

## 2. Project constraints

The authoritative owner-approved requirements and open decisions are recorded in OWNER_WORKING_AGREEMENT.md and the decision register above. Critical implementation constraints are Go, separate Server/Agent repositories, SQLite for the current reference deployment, Debian 13 Proxmox as the server target, HTTPS-only application ingress, client-level GPS opt-out, and preservation of customer data and identity.

## 3. Repository ownership and source map

### Server repository: this project

- `cmd/euryphos-server/main.go` — current Go HTTP API, SQLite migration/queries, device, group, job, audit, and authentication logic. It is currently a large consolidated entry point; do not split it into many packages without a clear testability or ownership benefit.
- `cmd/euryphos-server/certificate_identity.go` — platform-independent, purpose-bound X.509 chain, SAN, EKU, validity and private-key-strength validation used by the HTTPS runtime.
- `cmd/euryphos-server/tls_runtime.go`, `tls_runtime_linux.go`, and `tls_runtime_other.go` — mandatory browser HTTPS configuration, protected Master identity loading on Linux, TLS listener routing and explicit unsupported-platform behavior.
- `cmd/euryphos-server/tls_runtime_test.go` and `tls_runtime_linux_test.go` — certificate, trust, protected-store, routing, HSTS and custom-port regression tests.
- `cmd/euryphos-server/maintenance_certificates_linux.go` and `maintenance_certificates_other.go` — read-only protected-slot leaf and CA hierarchy inventory for Linux, plus an explicit unsupported-platform response.
- `cmd/euryphos-server/maintenance_certificates_linux_test.go` — protected-store fixtures, four typed leaf slots, trusted-root/online-intermediate chain validation, metadata non-disclosure, expiry and configured-name mismatch tests.
- `cmd/euryphos-server/ui.go` — Go-served browser console and UI assets; browser API calls retain the configured same-origin HTTPS port, and Maintenance includes a Certificates view.
- `cmd/euryphos-server/main_test.go` — SQLite-backed server integration and regression tests.
- SQLite schema creation and compatibility upgrades are defined in `migrate()` and its helpers in `cmd/euryphos-server/main.go`. This is the single canonical schema source; there is no separate SQL migration file.
- `scripts/install.sh` — root-run Linux server installer/updater. It now has APT dependency handling for Debian 13 and a DNF/baseline SELinux file-context path for RHEL/Rocky/AlmaLinux 9/10 (P1.7.2.1, merged PR #39). Red Hat-family runtime qualification and first tagged RPM release publication remain open. Dedicated SELinux process confinement is merged in PR #41; it has not yet been exercised on a live target. The shared installer preserves configuration, backs up SQLite, verifies listeners, and rolls back failed activation.
- `deploy/euryphos.service` — native systemd unit for the unprivileged `euryphos` account, with only `CAP_NET_BIND_SERVICE` granted for the mandatory HTTPS listener on TCP 443.
- `.github/workflows/release.yml` — validates tagged source and publishes Linux amd64/arm64 release archives with SHA-256 checksums.
- There is no Dockerfile, Docker Compose deployment, standalone SQL migration file, or separate database service.
- `go.mod`, `go.sum` — Go module and dependency lock.
- `README.md` — concise repository landing page.
- `docs/PROJECT_HANDOFF.md` — this detailed context/roadmap file.

### Agent repository: companion project

- Repository: https://github.com/gitarman94/Euryphos-Agent
- `cmd/euryphos-agent/main.go` — agent lifecycle, configuration, enrollment, heartbeat, job polling, result reporting, and current service executor.
- `cmd/euryphos-agent/inventory_common.go` — shared inventory types/helpers.
- `cmd/euryphos-agent/inventory_linux.go` — Linux providers.
- `cmd/euryphos-agent/inventory_windows.go` — Windows providers.
- `cmd/euryphos-agent/inventory_other.go` — unsupported-platform behavior.
- `deploy/euryphos-agent.service` — initial Linux systemd unit; currently runs as root and is not yet least-privilege.
- `scripts/install.sh` — root-run Debian 13 Proxmox CT installer/updater; supports source builds and release assets, preserves configuration, backs up SQLite, verifies both listeners, and rolls back a failed upgrade.
- `.github/workflows/release.yml` — tag-triggered Linux amd64/arm64 and Windows amd64 packages with checksums; no tagged agent release has been published.
- Files named `*_test.go` — agent and provider tests.
- Its only detailed Markdown handoff is `docs/PROJECT_HANDOFF.md`.

The historical `CommandPilot-Agent` repository is not the current maintained agent. Its source, releases, scripts, commit history, and GPL-3.0 provenance must be audited before reusing code. Old scripts are not valid Euryphos installers.

## 4. Architecture baseline

### Server runtime

- Go standard-library HTTP server.
- SQLite embedded in the server process; no separate database server.
- Pure-Go SQLite driver; no CGO requirement from the selected driver.
- HTTP server has explicit read-header, read, write, and idle timeouts.
- Browser console is served by the Go server; no separate frontend runtime is required.
- Agent communication is outbound from endpoints to the server.

### SQLite behavior and constraints

The server configures WAL, foreign keys, a 10-second busy timeout, `synchronous=NORMAL`, a bounded eight-connection pool, and restrictive Unix database/data-directory permissions (`0700` directory, `0600` database, systemd `UMask=0077`). SQLite is not encrypted by the application; production deployments requiring encryption at rest must use encrypted Proxmox host storage and separately encrypted backups.

SQLite supports concurrent readers in WAL mode but serializes writes. This is a single-node/single-host design: **do not run multiple server replicas against the same SQLite file**. Do not describe SQLite as universally faster than a server database. Benchmark the real workload and define a supported fleet scale before making performance claims.

Backups must use SQLite's online backup API or a tested quiesced procedure. A live copy of only the main database file may omit WAL data. Production requires restore drills, integrity checks, migration/rollback protection, retention, and recovery procedures.

### Core data model

- `devices`: one row per computer. `database_id` is an internal SQLite-generated integer; `id` is the stable agent-facing UUID used in routes and credentials. Frequently queried scalar identity, OS, directory, hardware, CPU, memory, boot, root storage, and agent facts belong in typed columns.
- `device_inventory`: latest accepted payload for each device/category.
- `device_inventory_history`: change-history snapshots, with server receive and endpoint observation times. It is not a high-frequency metrics time-series table.
- `device_network_interfaces`: normalized repeating NIC/interface records.
- `device_storage_disks`, `device_storage_volumes`: normalized physical disk and volume records.
- `device_services`: normalized installed service records.
- `installed_software`: normalized package/application records.
- `device_duplicate_candidates`: reviewable possible duplicate pairs.
- `machine_groups`, `device_group_memberships`: static/dynamic machine groups and resolved membership.
- `jobs`, `job_targets`, `job_group_targets`: parent jobs, per-device execution state, and immutable group-selection snapshots. Each target stores a unique current `claim_id` plus an incrementing `attempt_count`; this identifies delivery generations and prevents a delayed result from an older claim from overwriting a newer attempt.
- `job_alerts`: durable, claim-specific overdue-heartbeat review records. Each record moves through `open`, `acknowledged`, `recovered`, or `resolved`; a later delivery claim creates a separate alert identity.
- `audit_log`: operational events, including alert creation/recovery/closure and administrator acknowledgement/resolution decisions.
- `admin_sessions`: hashed server-side browser sessions and CSRF material.
- `schema_migrations`: startup schema marker table. The schema is defined only in Go in `migrate()`; there is no standalone SQL migration file or second schema copy. The current startup routine creates missing tables and indexes and additively adds missing columns, with markers through version **15**. This is intentionally an in-code, idempotent schema initializer for the ground-up product. Future upgrades must preserve existing device rows, identifiers, credentials, inventory, groups, memberships, jobs, job outcomes, audit records, and sessions. Do not drop, truncate, recreate, or reset populated tables during an ordinary application upgrade. Any non-additive data transformation requires an explicit tested conversion and a verified backup/restore path before it can ship.

JSON is retained for extensible provider payloads, not as a substitute for typed columns on frequently queried facts. Never create columns from arbitrary client-supplied field names. Timestamps are stored in UTC. Child-table replacement must respect collection status: unsupported, unavailable, failed, or permission-denied collection must not erase last-known good records.

### Device identity and duplicates

**OWNER-APPROVED REQUIREMENT (DEC-017):** Server/database maintenance jobs must identify and reconcile duplicate device records using hostname and/or serial number. Volatile VM creation and destruction can produce stale or repeated records, so reconciliation must account for that behavior.

**CURRENT IMPLEMENTATION — NOT FINAL APPROVAL:** the code uses candidate matching based primarily on normalized SMBIOS UUID, with serial + manufacturer + model fallback, and expects an administrator to review candidates. That matching hierarchy and manual-review behavior are not yet approved as the final policy. Before implementing automatic merges, define hostname reuse/rename, missing or duplicated serials, VM/hypervisor identifiers, device expiry, identity conflicts and how historical inventory/jobs/audit/Agent identity are preserved. Duplicate detection must not destroy legitimate data or merge unrelated machines.

### Groups and target selection

Every enrolled device is a connected fleet record. Groups are optional collections for convenient target selection; a device remains in the fleet and can be targeted directly whether or not it belongs to a group. Administrators can use collections to target policies, information queries/questions, and tasks/actions. Group membership does not grant permissions; administrator RBAC and per-device authorization are enforced independently.

Static groups have explicit membership. Dynamic groups use a bounded allowlist of typed fields and operators such as `eq`, `ne`, `contains`, `starts_with`, and `ends_with`, with `all` or `any` match semantics. Compile rules to parameterized SQL, never concatenate user-supplied SQL. Directory facts are normalized across Windows AD and Linux SSSD/realmd where available.

### Communication topology

CURRENT IMPLEMENTATION (transitional): the Agent uses authenticated request/response polling for heartbeat, inventory, job claims and results. The DEC-053/DEC-085 target replaces that path with persistent outbound NATS over WSS/TLS on TCP 443. Private Server-to-broker and broker-cluster links remain native NATS/TLS. Version negotiation, retry/backoff, token rotation and replay protection remain open implementation work.

## P1.6.4.4 — NATS internal health-probe foundation

Merged runtime, protected configuration and activation work is implemented across PRs [#18](https://github.com/gitarman94/Euryphos/pull/18), [#19](https://github.com/gitarman94/Euryphos/pull/19), [#20](https://github.com/gitarman94/Euryphos/pull/20) and [#23](https://github.com/gitarman94/Euryphos/pull/23).

- NATS Server v2.15.3 runs as the dedicated `nats:nats` service. Master and NATS private keys are isolated by service identity.
- `euryphos-pki configure-nats` validates the role-specific certificates, keys, SANs and trust roots, then writes protected configuration at `/etc/euryphos/nats/nats.conf`.
- The Master client uses mTLS, exact server-name/trust validation and a bounded authorized health probe on `euryphos.v1.health.probe`. That is the only current subject permission.
- Setup provides separate configuration, broker activation, Master-client activation, inspection and recovery transactions. Fingerprint checks and durable recovery journals guard activation. NATS and the Master client remain disabled until explicitly enabled.
- CI covers packaging, mTLS/ACL behavior and transaction guards. Debian 13/systemd activation, interruption and reboot qualification remain open.

Current NATS runtime behavior is limited to the optional Master mTLS health probe. DEC-053 now approves NATS as the persistent Agent message switch and an independently scalable broker tier. Agent connections, business subjects, remote broker connections, cluster/gateway topology and delivery/reconnect contracts are not implemented. The code remains at the health-probe stage; the target architecture is no longer open for approval.

## P1.6 certificate identity foundation — current increment

The first P1.6 code increment is implemented in `cmd/euryphos-server/certificate_identity.go` with regression coverage in `certificate_identity_test.go`:

- Certificate purposes are explicit: browser HTTPS, internal service server, internal service client and endpoint device. Telemetry data-encryption keys are deliberately separate from TLS peer identities.
- Validation accepts no implicit system trust or trust-all mode. It requires an explicit CA bundle and matching certificate/private-key pair, checks the requested identity against DNS/IP or URI SANs, enforces one exact role-specific EKU, checks chain validity at the supplied time, and rejects CA leaf certificates.
- RSA keys below 3072 bits, ECDSA curves below 256 bits and unsupported key types are rejected. PEM input and certificate-chain sizes are bounded.
- Tests cover valid role identities, SAN/EKU mismatches, untrusted roots, expiry, key mismatch, malformed PEM/trailing data and weak keys. P1.6.1 is merged into `main` in PR #4. Main-branch CI passed at merge commit `9bab64a90d2fb55c1094f023a00c29cd0ee3160f` ([run 46632608084](https://github.com/gitarman94/Euryphos/actions/runs/46632608084)); the P1.5 merge also passed ([run 46632526375](https://github.com/gitarman94/Euryphos/actions/runs/46632526375)).
- P1.6.1 by itself did not generate/persist keys, create a CA, expose CSR/import UI or wire a TLS listener. Those capabilities were added in later increments; endpoint mTLS remains unimplemented and the HTTP API must not be exposed to untrusted networks.

## P1.6.2 implementation — initial CA/key-storage slice merged

P1.6.2 PR #6 is merged into `main` at `4d59beb54608ef889342de1caa6d956101e4aa66`. This is an initial implementation slice, not production qualification. P1.6.3 Setup workflows are also merged in PR #7 at `1d841a039eb7173ea0c090bd804a0f207d32ca6e`.

**Implemented foundations**
- `internal/pki/pki.go`: P-256 offline-root generation, online-intermediate CSR/signing with path-length constraints, purpose-bound browser/internal/device identity CSR generation, leaf issuance, signature/identity validation, exact SAN/EKU rules, chain and customer-trust validation, certificate/key matching and public metadata.
- `internal/pki/age.go`: age v1.2.1 encrypted offline-root export/import using scrypt work factor 18, decryption cap 22 and bounded encrypted/plaintext input sizes. Plaintext root key material is not stored on the Master.
- `internal/pki/protected_store_linux.go`: fixed-path Linux storage below `/etc/euryphos/pki`; no-follow path operations, owner/mode checks, root-only intermediate key (`0600`), service-readable/non-writable key and certificate slots (`0640`), exclusive temporary writes, fsync and no-replace publication. Service-readable directory/ownership state is rechecked on reads.
- `cmd/euryphos-pki/main.go`: Linux-only fixed-purpose root helper; bounded typed input; fixed command/path allowlists; no arbitrary shell command or caller-supplied filesystem path.
- `scripts/package-release.sh`, `scripts/install.sh` and CI package checks build and ship the helper alongside the server binary. Release switching keeps the helper and server binary in the same versioned release.
- Regression tests cover CA hierarchy and constraints, CSR signatures/identity/key matching, encrypted-root round trips, protected storage modes, symlink/mode drift and no-overwrite behavior.

**Current protected storage**
- Intermediate signing key: `/etc/euryphos/pki/private/intermediate.key`, root:root `0600`.
- Public chain/trust and CSR material: `/etc/euryphos/pki/trust/`, root:euryphos `0640`.
- Master browser identity: `/etc/euryphos/pki/services/master/`, root:euryphos `0640`.
- Internal service roles each use a separate protected directory (details below). The current internal key slots are still readable by the common `euryphos` group; they are not yet dedicated NATS OS-account boundaries.
- The installer prepares `/etc/euryphos` as root:euryphos `0750`; `euryphos.env` remains root:root `0600`.

**P1.6.2 qualification still open**
- age CLI interoperability has not yet been established.
- Low-disk/fsync/rename/interrupted-write fault injection remains.
- Actual target ownership/mode and SELinux behavior remain unqualified.
- Offline-root/intermediate backup, compromise and recovery drills remain.
- Do not describe P1.6.2 as production-ready or fully qualified. No certificate is activated; the current HTTP listener/runtime trust configuration is unchanged.

## P1.6.3 Setup certificate workflows — merged

P1.6.3 PR #7 is merged into `main` at `1d841a039eb7173ea0c090bd804a0f207d32ca6e`. Its 15-file change is integrated on top of P1.6.2.

**Customer-PKI Master browser HTTPS flow**
- Local-token-protected routes: `POST /api/pki/create-master-csr`, `POST /api/pki/import-master-certificate`, and `POST /api/pki/issue-master-certificate`.
- The Master generates and stores its own key/CSR under `/etc/euryphos/pki/services/master`; only the public CSR and public certificate data cross the verified SSH session.
- Customer-signed leaf/issuer chain and optional public trust bundle are validated against the stored key and exact browser identity before inactive storage. Internal-CA issuance uses the installed intermediate.

**Euryphos-managed two-tier CA**
- `POST /api/pki/create-offline-root` generates a P-256 offline root on the Setup workstation and returns the public root cert plus age/scrypt-encrypted private-key export. The UI decodes the JSON base64 transport back to the exact binary `root-ca.key.age` download. Setup must run on a trusted admin workstation separate from the Master; keep encrypted export/passphrase separately backed up.
- `POST /api/pki/create-intermediate-csr` creates/retrieves the intermediate key and CSR on the Master. The private key remains `/etc/euryphos/pki/private/intermediate.key`, root:root `0600`; the public CSR is `/etc/euryphos/pki/trust/intermediate.csr`, root:euryphos `0640`.
- `POST /api/pki/sign-intermediate` decrypts the offline root in local memory and signs the Master CSR locally. The root private key is never sent to the Master.
- `POST /api/pki/install-intermediate` installs only the public intermediate/root chain. A retry may complete a missing matching trust file, but different pre-existing trust material is never overwritten.
- Master leaf issuance validates the target-held CSR/key pair, issues a 90-day leaf through the installed intermediate and stores the leaf+intermediate chain inactive. A retry returns the matching stored certificate.

**Internal service identity workflows**
- Local-token-protected routes: `POST /api/pki/create-service-csr`, `POST /api/pki/issue-service-certificate`, and `POST /api/pki/import-service-certificate`.
- Supported roles: `master/internal_service_client` (Master-to-NATS client), `nats/internal_service_server` (NATS listener/server) and `nats/internal_service_client` (preparatory NATS cluster client).
- Each role has a distinct fixed directory: `master-internal_service_client`, `nats-internal_service_server`, and `nats-internal_service_client`. Target-side helper commands generate private keys/CSRs; Setup receives only the public CSR.
- Identity validation binds deployment ID, node ID, service, purpose, SAN and EKU. Server identities require DNS/IP SANs; client identities reject endpoint SANs.
- Setup supports internal-CA issuance or customer-signed public chain/trust import. CSR creation and identical issuance/import retries are safe. Partial key/CSR state and different existing trust/certificate material fail closed.
- Internal service keys use separate fixed directories and role-specific group access. Master client keys are restricted to `euryphos`; NATS server and cluster-client private keys are restricted to `nats`. P1.6.4.4a implemented the dedicated NATS account/group and protected-key migration; see the runtime status below.
- Certificate/key replacement, rotation, revocation and rollback are not implemented.

**P1.6.3 qualification remaining**
- A reviewed replacement/rotation transaction with staging, overlap, connection checks and rollback.
- Revocation/disablement semantics and leaf reissuance workflow.
- Encrypted backup and tested offline-root/intermediate recovery.
- Injected low-disk, fsync, rename and partial-write failures.
- Actual target owner/mode/SELinux qualification.
- Dedicated NATS OS account/group integration and protected-key migration were completed in P1.6.4.4a; actual Debian 13/systemd qualification remains open.

**Validation**
- P1.6.2 branch/docs full CI passed ([run 46644496328](https://github.com/gitarman94/Euryphos/actions/runs/46644496328), [run 46646821058](https://github.com/gitarman94/Euryphos/actions/runs/46646821058)).
- P1.6.3 multi-role code full CI passed ([run 46658245541](https://github.com/gitarman94/Euryphos/actions/runs/46658245541), [run 46658235197](https://github.com/gitarman94/Euryphos/actions/runs/46658235197)).
- P1.6.3 documentation follow-up full CI passed ([run 46658593237](https://github.com/gitarman94/Euryphos/actions/runs/46658593237), [run 46658575847](https://github.com/gitarman94/Euryphos/actions/runs/46658575847)).
- Post-merge `main` CI for merge commit `1d841a0` passed ([run 46662634102](https://github.com/gitarman94/Euryphos/actions/runs/46662634102)). The documentation/status synchronization commit also passed full CI ([run 46663102427](https://github.com/gitarman94/Euryphos/actions/runs/46663102427)).

**Strict runtime boundary**
P1.6.4a wired only the Master browser identity into an opt-in HTTPS listener for the console and same-origin browser API. HTTPS was disabled by default in that increment; later PR #51 makes administrator/Setup ingress mandatory. P1.6.4b added read-only inventory of the Master browser leaf and three typed internal-service leaf slots; those PRs did not configure NATS. Later P1.6.4.4b/c increments added the optional local NATS runtime, controlled activation/recovery and Master mTLS health probe. These increments did not enable Agent mTLS, modify SQLite schema, or automatically reconfigure a live deployment.
 
## P1.6.4b Maintenance leaf-certificate inventory — merged PR #9

PR #9 is merged into `main` at merge commit `3760a3581850b547c23745d8e8ef72bffdedaf82`. Final branch push and pull-request validation both passed ([run 46675403075](https://github.com/gitarman94/Euryphos/actions/runs/46675403075), [run 46675419510](https://github.com/gitarman94/Euryphos/actions/runs/46675419510)); post-merge `main` validation is tracked separately.

**API and UI**
- Authenticated administrator endpoint: `GET /api/v1/maintenance/certificates`.
- Main Server → Maintenance → Certificates lists four protected leaf slots: Master browser HTTPS, Master-to-NATS client, NATS server, and NATS cluster client.
- The response includes subject, issuer, DNS/IP/URI SANs, serial number, SHA-256 fingerprint, chain length, not-before/not-after, days remaining, validation status, activation state, configured browser server name and generation time.
- The Linux handler reads certificates and corresponding private keys only from the protected PKI store. Private keys are used transiently to verify key correspondence and certificate trust, wiped from the temporary byte buffer, and never serialized or returned.
- Identity is reconstructed from the typed URI/DNS/IP SANs. Internal service role and deployment/node identifiers must match the typed slot; the service EKU, key match, expiry and trust chain are validated.
- At the time PR #9 was merged, internal-service slots were reported inactive because NATS runtime/mTLS was not yet integrated. Later P1.6.4.4b/c added the optional local NATS runtime and Master mTLS health probe. The read-only inventory does not activate any certificate.
- Missing, malformed, expired, not-yet-valid, trust-unavailable, key-unavailable, invalid-role, wrong configured browser name and expiry-band states are explicit. This inventory covers leaf identities only, not CA root/intermediate lifecycle.

**Not included**
PR #9 did not implement certificate upload/issuance, renewal/replacement/rotation, revocation, CA root/intermediate recovery, Agent mTLS, NATS runtime/mTLS, secure enrollment or privileged systemd controls. Subsequent increments added NATS runtime/mTLS; Agent mTLS production qualification and the other listed certificate operations remain open.


## P1.6.4c CA trust hierarchy metadata inventory — merged PR #10

PR #10 is merged into `main` at merge commit `11fb03fba2191c505d58b2f2427e63f33c9eda82`. Final branch push and pull-request validation both passed ([run 46678133065](https://github.com/gitarman94/Euryphos/actions/runs/46678133065), [run 46678191756](https://github.com/gitarman94/Euryphos/actions/runs/46678191756)); post-merge `main` validation is tracked separately. The implementation extends the Maintenance endpoint and Certificates view; no CA private-key file is read.

**Runtime behavior**
- Reads every certificate in the protected trusted-root bundle and the online issuing intermediate chain from the fixed protected PKI store.
- The current two-tier Euryphos CA layout is represented as the trusted offline root and online issuing intermediate. The intermediate chain is validated to the protected trusted-root pool using the expected CA signing constraints and current validity window.
- Reports subject, issuer, serial, SHA-256 fingerprint, not-before/not-after, days remaining, chain length and validation/expiry state for each CA certificate.
- The CA count reflects certificates actually present; empty/missing protected slots do not count as installed certificates.
- No root signing key, online intermediate signing key or encrypted offline-root backup is accessed or returned. The inventory is read-only and does not sign, rotate, replace, revoke or recover CA material.
- Tests cover the root/intermediate metadata and chain, near-expiry/expired states, missing protected entries, and private-key non-disclosure.

**Not included**
CA rotation/renewal, offline-root recovery, intermediate key replacement, backup/restore drills, failure injection, Agent mTLS production qualification and secure enrollment remain outstanding. The NATS runtime and Master mTLS health probe are implemented as an optional local service; remote broker placement remains unimplemented.

## P1.6.4d Maintenance expiry/trust attention summary — merged PR #11

PR #11 is merged into `main` at `af17cfca490c44a0f83c6a0832a9fb6aa3d317b1`. Final push and pull-request validation passed ([run 46679700376](https://github.com/gitarman94/Euryphos/actions/runs/46679700376), [run 46679783828](https://github.com/gitarman94/Euryphos/actions/runs/46679783828)). It extends the read-only certificate inventory response with an aggregate `expiry_summary` object and adds summary counts to the Main Server → Maintenance landing page.

**Summary fields**
- Installed certificate count across leaf and CA inventory entries.
- Expired certificate count.
- Expiring within 30 days and within 90 days (the 90-day count is the additional 31–90-day band).
- Invalid/untrusted/unavailable certificate count.
- Missing trusted-root or online-intermediate entry count.
- Missing internal-service leaf slots are expected while NATS is not integrated and do not inflate the warning count.

**Boundaries**
This is a read-only operator attention summary. It does not send email/SMS/webhook notifications, create recurring audit events, renew/replace/rotate/revoke anything, access CA private keys, or modify SQLite/configuration/listeners. The Certificates page remains the source for per-certificate public metadata. Proactive notification delivery and approval-bound certificate lifecycle operations remain separate work.
 
## P1.6.4.1 — staged leaf-renewal foundation (merged PR #12)

PR #12 is merged into `main` at `14d25c7c0fc3732260c8e9dd8ad1707ea38e4d15`. The implementation branch was `feature/p1.6.4.1-staged-leaf-renewal`. Branch and PR validation passed ([runs 46684276484](https://github.com/gitarman94/Euryphos/actions/runs/46684276484), [46684295358](https://github.com/gitarman94/Euryphos/actions/runs/46684295358)); post-merge `main` validation passed ([run 46684623799](https://github.com/gitarman94/Euryphos/actions/runs/46684623799)).

**Added source**
- `internal/pki/pending_leaf_linux.go` — fixed operation-ID-based protected pending slots, typed identity/active-fingerprint record, target-only key/CSR storage, public candidate-chain persistence and no-replace semantics.
- `cmd/euryphos-pki/renewal_linux.go` — root-only helper commands `create-renewal-csr`, `issue-renewal-certificate` and `stage-renewal-certificate`.
- `cmd/euryphos-setup/pki_renewal_workflow.go` — local-token-protected Setup API routes that invoke those commands only through the existing verified SSH target and fixed helper allowlist.

**Current behavior**
- Supports the Master browser HTTPS identity and the provisioned Master/NATS internal-service client/server identity slots. Endpoint/device certificates are not included.
- The target generates the new P-256 private key and CSR. Private-key bytes stay in root-only pending storage and are not returned to Setup or the browser.
- The pending record binds the operation ID to the typed identity and current active leaf SHA-256 fingerprint. The active identity is revalidated before staging; a changed active fingerprint makes the pending operation stale.
- Internal-CA issuance uses the online intermediate key only inside the root-only helper. Customer-signed import validates against the already-installed trust roots; this increment cannot change trust roots.
- A candidate is stored only in the pending slot after exact identity/key/chain/validity checks, a changed fingerprint, and a later expiry than the active leaf. Retries do not overwrite a pending CSR or candidate.

**Explicit boundaries**
- This is backend/API groundwork; no Maintenance/Setup browser renewal panel or durable workstation approval record is included yet.
- No candidate activation, certificate/key swap, listener reload/restart, health check, rollback, revocation, CA rotation or garbage collection is implemented.
- The first workflow requires the active leaf to still validate at the current time. Expired-leaf recovery is separate.
- The Main Server process cannot traverse the root-only pending tree; the HTTP/HTTPS runtime continues to use only the existing active slot.
- No SQLite schema, deployment configuration, listener or live certificate is changed.

**Next:** add durable operator approval and pending-operation inspection/recovery; then design the atomic, health-checked activation/rollback transaction as a separate increment. Never activate a staged identity before the old identity is retained for rollback and the listener health-check contract is implemented.
 
## P1.6.4.2 — durable renewal approval and inspection/recovery (merged PR #13)

PR #13 is merged into `main` at `44943d0c3b37b104ac4463b55e4e91c37bd54888`. Branch and PR validation passed ([runs 46725165311](https://github.com/gitarman94/Euryphos/actions/runs/46725165311), [46725203360](https://github.com/gitarman94/Euryphos/actions/runs/46725203360)); post-merge `main` validation passed ([run 46725444388](https://github.com/gitarman94/Euryphos/actions/runs/46725444388)). The implementation branch was `feature/p1.6.4.2-renewal-approval-recovery`.

**Added source**
- `internal/pki/pending_leaf.go` — cross-platform approval receipt DTO and operation-ID validator shared by Setup builds; filesystem persistence remains Linux-only.
- `internal/pki/pending_leaf_linux.go` — write-once root-owned `approval.json` receipt storage under the pending operation directory.
- `cmd/euryphos-pki/renewal_linux.go` — root-only `inspect-renewal` and `approve-renewal` operations; inspection validates the active and candidate identities, approval receipt and receipt digest.
- `cmd/euryphos-setup/pki_renewal_journal.go` — durable workstation-local renewal journal at `Euryphos/Setup/pki-renewals.json`, with atomic writes, bounded records, target binding and no secret material.
- `cmd/euryphos-setup/pki_renewal_workflow.go` — Setup routes to list, inspect/reconcile and approve the exact candidate through the verified SSH helper allowlist.
- `cmd/euryphos-setup/ui.html` — operator panel for renewal preparation, candidate staging, saved-operation inspection and explicit fingerprint-bound approval.

**Current behavior**
- Setup persists a unique operation ID and exact SSH host/port/user/host-key fingerprint before remote CSR creation. After a lost SSH response, reinspection against the same target can retrieve the target-held public CSR and active certificate metadata.
- The local journal stores public metadata and approval intent only. The target approval receipt is root-owned `0600` under the root-only pending slot and binds the candidate to the prior active fingerprint and typed service identity.
- Approval requires an explicit confirmation and exact candidate SHA-256 fingerprint. Setup writes local intent first, calls the target helper second and stores the returned receipt digest only after matching operation, identity and fingerprints.
- Reinspection reconciles interrupted approvals only when the local intent and target receipt agree. Unexplained receipts, stale active identities, invalid candidates and receipt mismatches require manual inspection.
- Approval does not change active key/certificate paths. The active identity remains in use; the candidate remains staged and inert.

**Boundaries**
- No activation, file swap, listener reload/restart, health check, rollback, revocation, CA rotation, automatic scheduling, pending-operation garbage collection or expired-leaf recovery.
- No private key, passphrase or candidate private material is returned to Setup/browser or recorded in the workstation journal.
- No SQLite schema, Main Server, live deployment, listener or runtime configuration change.

**Next:** implement P1.6.4.3 as a separate approval-consuming activation transaction with prior-key/certificate retention, atomic switching, service-specific reload, health checks, crash recovery and automatic rollback. Do not activate a candidate until that transaction is independently tested.





## P1.6.4.3 — approved Master leaf activation and rollback (merged PR #14; CI passed; target qualification open)

PR #14 was squash-merged into main at 834360412bbf4a86c9624a783e359160693fc6fe after final PR-head GitHub Actions run #1946 passed (run https://github.com/gitarman94/Euryphos/actions/runs/46750321893). The implementation branch was feature/p1.6.4.3-approved-leaf-activation. This increment consumes the durable approval receipt from P1.6.4.2. Approval alone never changes the running identity. The operator must separately confirm activation of the exact candidate SHA-256 fingerprint in Setup.

**Implemented on the branch**
- internal/pki/pending_leaf.go adds a versioned activation receipt bound to the operation ID, typed Master browser identity, previous and candidate leaf fingerprints, and approval digest.
- internal/pki/leaf_activation_linux.go prepares a complete service-readable candidate directory containing the candidate key, certificate chain and CSR. It checks the exact active directory contents and verifies the current certificate/key pair, candidate trust/identity, target approval receipt and fingerprints before creating activation intent.
- The protected activation journal is root-only and atomically updated. Linux renameat2(RENAME_EXCHANGE) switches the complete Master identity directory in one filesystem operation; the previous directory is retained under the root-only pending operation for rollback.
- cmd/euryphos-pki/activation_linux.go implements explicit request/receipt matching, HTTPS runtime configuration validation, service restart, HTTP 200 health verification against the explicit trust bundle and exact candidate leaf fingerprint, and compensating rollback with a restart and previous-fingerprint health check.
- deploy/euryphos.service adds a root-only ExecStartPre recovery hook. Before a service start, it inspects unfinished activation records and restores the previous identity for interrupted or unconfirmed switches. Ambiguous identity pairs and unresolved rollback failures block startup rather than guessing.
- Setup now has a distinct POST /api/pki/activate-renewal operation, durable activation journal states, and an explicit confirmation control. The confirmation explains that euryphos.service restarts and the browser console may be briefly unavailable. Reinspection reconciles target receipts after a lost SSH response.
- Automated tests added for successful Master activation, candidate health-check rollback, interrupted exchange recovery, internal-service activation refusal, strict environment parsing/probe-address validation, Setup activation-journal bindings and Setup reconciliation states.

**Supported scope and boundaries**
- Only the Master browser HTTPS leaf has an activation runtime and health check in this increment. Activation requires EURYPHOS_HTTPS_ENABLED=true, a configured HTTPS server name exactly present in the approved identity SANs, and a loopback/wildcard listen address that can be checked locally. If this preflight fails, no key/certificate directory is switched.
- NATS and the other internal-service leaf roles remain stageable and approvable, but activation is explicitly rejected until each service has its own runtime/reload behavior and health contract.
- The active and previous private keys remain on the Master. Setup/browser receives only public metadata and a public activation receipt; no key material is sent to the workstation or written to its journal.
- The old identity is retained with the pending operation. This increment does not add retention cleanup, revocation, CA rotation, renewal scheduling or expired-leaf recovery.
- The restart/recovery implementation is Linux/systemd-specific. No Windows/macOS activation path is provided.

**Validation status**
- GitHub Actions Go validation run #1942 passed in full: go test ./..., go vet ./..., Debian/release shell syntax, upgrade/maintenance approval-order checks, Linux release packaging, signed-release provenance checks, server build, Linux PKI-helper build, Setup build, and Windows/macOS Setup cross-compilation. Run: https://github.com/gitarman94/Euryphos/actions/runs/46749982394
- The isolated Debian 13/systemd target exercise remains outstanding. It must confirm actual root/service account ownership and modes, ExecStartPre behavior, HTTPS restart, failed-start recovery, rollback and interruption handling. CI passing does not prove target filesystem/systemd integration or production readiness.
- No live deployment or active certificate was changed by this repository work. Existing installations receive the new pre-start hook only when they install an updated release; activation remains operator-initiated.

**Merge status:** PR #14 is merged. This closes the source implementation and CI portion of P1.6.4.3; it does not close the target qualification gate.

**Debian 13/systemd target qualification — not yet executed:** use a disposable Debian 13 VM/Proxmox CT with no production certificates or data. Install the exact merged build and verify (1) euryphos user/group and root-only PKI parent/activation-journal ownership and modes, (2) service-readable 0640 candidate identity files, (3) installed ExecStartPre recovery hook and helper path, (4) candidate activation followed by HTTPS HTTP 200 and exact candidate leaf fingerprint, (5) forced candidate health failure and restoration/restart of the previous fingerprint, (6) power/process interruption between intent journal and directory exchange, (7) interruption after exchange but before confirmed health, and (8) unresolved/ambiguous directory state blocks service startup rather than guessing. Record systemd journal, helper receipts, fingerprints and file ownership/modes. Do not use production CA material or update Debian/host packages during this exercise. The chat session has no access to a disposable Debian target, so this qualification cannot be truthfully marked complete here.

**P1.6.4.4a — role-specific PKI ownership (merged PR #15):** merged into `main` at `f269a350f1870840445729f3841b7b3f77561192`; final GitHub Actions validation passed on PR head `d539dea51c81ef2c04501733430a6ac8b46f033a` ([run #2009](https://github.com/gitarman94/Euryphos/actions/runs/46755468235)). The installer provisions a dedicated `nats` system group and non-login account and rejects cross-membership between `nats` and `euryphos`. Master internal private keys remain group-readable only by `euryphos`; NATS server and cluster-client private keys are group-readable only by `nats`. Public trust, CSR and certificate metadata remain readable by both services without granting the Master access to NATS private keys. Root-only `euryphos-pki ensure-layout` runs inside the approved installer transaction and migrates only the known P1.6.3 root:euryphos 0750 directory state and legacy NATS 0640 files. The transition is retryable after partial group/mode updates; unknown ownership, symlinks and permission drift fail closed. Maintenance reports `key_isolated` when NATS private-key access is intentionally denied but public certificate metadata is available. NATS itself is not installed or running. Isolated Debian 13/systemd ownership and migration qualification remains a pre-production gate.

**P1.6.4.4b — NATS runtime (next):** install the upstream NATS Server v2.15.3 stable Linux binary from the official release tarball, verify the pinned SHA-256 per architecture, retain the Apache-2.0 license record, and install a dedicated `euryphos-nats.service` running as `nats:nats`. The official upstream release assets report `linux-amd64` SHA-256 `32e18c1e78d7ef4f86e483070eef3abb2647c3d4d67e29668077c7ad81da0797` and `linux-arm64` SHA-256 `4a2088b3ec7103bf79d6484f55e80ab5d10204811d9ae6f7a33e8544d98dd45d`; release tag `v2.15.3` is stable and published 2026-11-11. Do not use prerelease tags. The runtime must remain stopped/fail-closed until a protected TLS configuration and server certificate are provisioned. Then implement separate Master-client/NATS-server TLS, mandatory mTLS, NATS authentication and subject-level authorization, real health probes, and independent activation/rollback transactions. Keep cluster route activation inactive until cluster routing exists. Never activate an internal-service leaf merely because its CSR was approved.


## P1.6.4a browser HTTPS runtime — merged

PR #8 is merged into `main` at `b4ab456a1b9a2b0c6c6f2d17ca06e24af09692e1`. The branch validation job passed all checks ([run 46668881388](https://github.com/gitarman94/Euryphos/actions/runs/46668881388)); post-merge `main` validation is tracked separately ([run 46671274002](https://github.com/gitarman94/Euryphos/actions/runs/46671274002)).

**Runtime behavior**
- **HISTORICAL IMPLEMENTATION NOTE — NOT DEPLOYMENT GUIDANCE:** older builds used opt-in HTTPS settings and retained plaintext listeners for compatibility. This is superseded by DEC-052. The required design is HTTPS-only from first launch with no TCP 80 listener or HTTP fallback.
- The Linux server reads the Master key, leaf+issuer chain and explicit trust roots from the fixed protected PKI store. It verifies key correspondence, role EKU, certificate validity, chain trust and configured identity at startup. Missing or invalid material stops startup rather than falling back to HTTP.
- The browser console and browser API share one TLS listener. The old browser UI listener on TCP 8080 is not opened in HTTPS mode. TLS 1.2 is the minimum; HSTS is sent on TLS responses and browser session cookies are forced secure.
- **Historical compatibility behavior:** the HTTP API on TCP 80 remained after PR #8; this was the gap later addressed by DEC-052 and PR #51. Do not use the old split-listener configuration for new deployments.
- The installer reports the configured HTTPS URL and validates both the HTTP API health endpoint and HTTPS browser endpoint using the protected trust bundle during an active-service install/upgrade. It does not enable HTTPS automatically or change existing configuration values.

**Not included**
Agent/API mTLS, NATS server or cluster runtime, SQL Server TLS configuration, certificate inventory/expiry warnings in Maintenance, certificate renewal/replacement/rotation, revocation and rollback are not implemented by this increment. P1.6.2/P1.6.3 storage, offline-root recovery, fault injection and target permission/SELinux qualification also remain open. Do not describe P1.6.4a as production-qualified solely because CI passes.


### Trust hierarchy

1. **Customer PKI:** preferred for enterprise deployments. The destination host generates its own private key and CSR. The CSR leaves the host; the customer's PKI signs it; Setup imports the resulting leaf certificate and issuer chain. Euryphos never asks for the customer's CA private key.
2. **Euryphos private CA:** use an offline root CA plus a distinct online issuing intermediate. The offline root private key is created and retained on an administrator-controlled offline workstation or HSM-backed trust authority. The Master receives the public root certificate only. Setup uses the protected root key locally to sign an intermediate CSR. The root private key is never copied to the Master.
3. **Online intermediate:** its key is generated on the Master and stored root-owned mode 0600. A narrow, fixed-purpose root helper invoked through the verified-SSH Setup workflow may use it to sign approved CSRs. The unprivileged `euryphos` service never reads the root or intermediate signing key.
4. **Service leaf:** every service generates its own key on its destination host and receives a unique role-bound certificate. Its private key remains on that host, readable by that service account only, and not writable by the service process.

The hierarchy prevents compromise of the running Master process from directly exposing the offline root signing key. Compromise of the host/root helper can still compromise the online intermediate, so intermediate rotation and leaf reissuance are required recovery procedures.

### Filesystem contract for Linux targets

| Material | Path | Owner/mode | Access |
| --- | --- | --- | --- |
| Configuration parent | `/etc/euryphos` | `root:euryphos 0750` | Service group may traverse and list names; file contents remain independently protected |
| Online intermediate private key | `/etc/euryphos/pki/private/intermediate.key` | `root:root 0600`; parent `root:root 0700` | Root helper only |
| Public CA chain | `/etc/euryphos/pki/trust/ca-chain.pem` | `root:euryphos 0640`; parent `root:euryphos 0750` | Euryphos services read |
| Master leaf private key | `/etc/euryphos/pki/services/master/tls.key` | `root:euryphos 0640`; parent `root:euryphos 0750` | Master read-only |
| Master leaf certificate | `/etc/euryphos/pki/services/master/tls.crt` | `root:euryphos 0640`; parent `root:euryphos 0750` | Master read-only |

The offline root private key is not stored under the Master filesystem paths. Future service identities use separate directories and service-specific groups; a shared group must not expose one service's private key to another. The path contract must remain distribution-neutral. RHEL-family SELinux labels and RPM-owned paths are added by the cross-distribution deployment adapter, not by weakening Unix permissions or disabling SELinux.

### Key and certificate profile

- Default generated service keys: ECDSA P-256 with SHA-256. Imported RSA keys: minimum 3072 bits. All imported material passes the same purpose/SAN/EKU/chain validator.
- Initial lifetime defaults: offline root 10 years, issuing intermediate 3 years, internal-service leaf 90 days. Endpoint device certificates use their separate 365-day default lifetime and 90-day configurable renewal window (DEC-003). The endpoint values are stored as customer-editable Server settings. This does not complete automatic renewal activation; rotation still requires the staged, proof-of-possession, overlap, cutover and revocation lifecycle.
- Internal service URI SANs bind deployment ID, role and node ID. Browser certificates use the actual DNS/IP SANs selected for the UI endpoint. Endpoint/device identities remain distinct from service identities. Telemetry encryption is not an X.509 TLS identity.
- Record only public metadata such as certificate fingerprint, serial, issuer fingerprint, purpose, SANs, EKUs, validity, node/service identity and lifecycle state. Never store private keys or passphrases in SQLite, server settings, environment files, manifests, workstation journals, application archives or logs.
- Use the Go library `filippo.io/age` v1.2.1 for encrypted offline-root exports. Its tagged `go.mod` declares Go 1.19 compatibility and its license is BSD-3-Clause. Use the standard age v1 passphrase format via `ScryptRecipient` and `ScryptIdentity`, explicitly set the generation work factor to 18 and cap decryption at 22, and bound encrypted input size. Pin the dependency and test interoperability with the age CLI. The upstream v1.3.2 line requires Go 1.25, so do not raise Euryphos's Go 1.23 baseline solely for this feature; reconsider only during an intentional toolchain upgrade. References: [age v1.2.1](https://github.com/FiloSottile/age/tree/v1.2.1), [go.mod](https://github.com/FiloSottile/age/blob/v1.2.1/go.mod), [license](https://github.com/FiloSottile/age/blob/v1.2.1/LICENSE), [Go API](https://pkg.go.dev/filippo.io/age@v1.2.1).

### Safe file operations and recovery

- The root helper owns a fixed allowlist of operations and fixed Euryphos paths; no arbitrary path or shell/SQL field is exposed.
- Reject symlinked path components, unsafe existing files, unexpected owners/modes, non-regular files and path traversal. Use restrictive umask, exclusive temporary files, file and directory fsync, no-replace atomic publication and bounded input sizes. Verify intermediate CSR signatures before signing and reject any SAN type that is not part of the approved identity.
- Generate the leaf key on its destination. Generate and export only the CSR; never download the private key to the workstation.
- Validate key/certificate match, chain, validity, exact SAN/EKU, signature profile and expected deployment/node identity before staging.
- Preserve the prior key/certificate pair until the replacement is fully validated and the later runtime health check passes. Keep rollback material protected and exclude keys from ordinary SQLite backup and Euryphos release archives.
- The offline root backup is customer/operator-controlled and separate from Euryphos backups. The online intermediate key requires a separately protected backup/recovery plan. Root loss, intermediate compromise and trust-root replacement require explicit reissuance/re-enrollment plans.

### P1.6 scope boundary after P1.6.2/P1.6.3 merges

The initial CA/key primitives and Setup CSR/import/issuance workflows are merged. Remaining work is recovery/rotation/failure-injection and actual target qualification as listed above. Browser HTTPS runtime was integrated by P1.6.4a; endpoint/service mTLS, runtime trust enforcement for other services, and Maintenance certificate inventory/renewal remain in P1.6.4. The later DEC-052 ingress correction made browser/admin/API/Setup HTTPS mandatory from first launch; the Agent's legacy HTTP/mTLS paths remain transitional until NATS/WSS is implemented.

### Required tests before enabling CA issuance

Test CA hierarchy and issuer constraints, SAN/EKU boundaries, signature/key strength, certificate expiry, serial uniqueness, customer-CA import, offline-root never sent to the Master, intermediate key inaccessible to the Euryphos service account, leaf key unreadable by unrelated service accounts, and no key bytes in database/journal/logs. Failure-inject symlink/path traversal, wrong owner/mode, oversized PEM, low disk, interrupted writes, fsync/rename failure and rollback. Validate the same file ownership contract on Debian and the later RHEL/SELinux target matrix.

## Server distribution portability

The Go server binary and SQLite runtime are Linux-portable, but host integration remains distribution-specific. P1.7.2.1 is merged in PR #39 at `09aaa9fb42c2d3abf104f1490a3ca69491f1c7f7`: APT/DNF dependency adapters, GitHub CLI RPM signing-key verification, Setup DNF repository preflight, early SELinux state checks, persistent file-context mappings and deployment-manifest distribution metadata. CI passed on PR head in run #46784143875. No actual RHEL-family target drill has been completed. A first tagged RPM release/installer drill and real SELinux AVC review remain open; the dedicated service domains are implemented in merged PR #41. Do not disable SELinux or run broad OS updates; the product updater remains limited to Euryphos files.

## 5. Implemented server capabilities (source baseline)



### Enrollment, identity, and API security

- Local accounts are stored in SQLite. Each account has a unique case-insensitive username, display name, salted Argon2id password verifier, role (`admin` or `enroller`), enabled/disabled state, and last-login timestamp. New verifiers use a 16-byte random salt, 32-byte derived value, and OWASP baseline parameters (19 MiB memory, 2 passes, 1 lane), encoded in a PHC string with algorithm/version/parameters. Existing PBKDF2-HMAC-SHA256 verifiers (600,000 iterations) are still accepted and upgraded to Argon2id after successful sign-in or enrollment authentication. Passwords are never stored in plaintext or reversibly encrypted. New/reset passwords require at least 15 characters, following the NIST SP 800-63B-4 single-factor minimum; no composition rules are imposed. This is not a FIPS 140 validated implementation and is not a compliance certification.
- First-primary-administrator bootstrap now runs from the workstation-driven Setup application. The Main Server no longer serves a /setup page or setup JavaScript; the bootstrap API accepts only loopback-originated calls from the target host.
- Ongoing server-account provisioning is now in the persistent Main Server → Maintenance area, not Setup and not fleet navigation. The Maintenance → Accounts view supports listing/creating administrator and enrollment-only accounts, changing roles, enabling/disabling accounts and resetting another user's password. The primary administrator cannot be disabled or demoted; active administrator-count checks remain in force. Role changes, password resets and disablement revoke target browser sessions, and create/role/enable/disable/reset changes are audited. Bootstrap still requires an empty users table and closes permanently after success; a unique SQLite index still permits only one primary administrator.
- The installer `reset-password` action prompts for a new primary administrator password twice with terminal echo disabled, changes the password hash in SQLite without restarting the service, revokes the primary administrator's sessions, and adds an `auth.admin.password_reset` audit event. It requires an existing active primary administrator and a server binary that supports the reset CLI; the installer checks for that capability and refuses to proceed with older binaries. Upgrade the server once before using `reset-password` if the currently installed binary predates this feature. There is no web-based password recovery flow; use the installer `reset-password` action when primary administrator access must be restored. `reinstall --preserve-data` only reinstalls software and preserves the database; it does not reset account passwords.
- Administrators manage accounts in **Main Server → Maintenance → Accounts**. The page supports account creation, role changes between administrator/enroller, enable/disable and administrator-driven password reset. An `enroller` can enroll endpoints but cannot sign in to the management console. Password resets, role changes and disablement revoke the target user's sessions. The primary administrator cannot be disabled or demoted; active-admin safeguards remain in the API.
- Enrollment uses the enrolling account's username/password once. Both `admin` and `enroller` roles can enroll endpoints. The agent installer does not persist that account password; the server returns a unique per-device bearer credential and stores only its hash.
- **Current implementation mismatch (DEC-016):** new endpoints remain pending until administrator approval, and the `approved` state is checked on heartbeat, inventory, job polling and result routes. Remove this manual gate: valid authorized enrollment should establish a usable device identity. Preserve authenticated device identity checks and explicit revocation; revocation clears the stored token hash.
- Merged aliases can continue through the canonical device identity path.
- Browser login creates an eight-hour server-side session tied to an individual user ID. Session cookies are HttpOnly and SameSite Strict; state-changing browser requests use CSRF protection.
- Login success/failure, initial administrator creation and failed setup attempts, password reset, account disable, enrollment, and device lifecycle events are recorded in the SQLite audit log.
- Security headers, basic per-source authentication throttling, and HTTP server timeouts are configured.
- External identity remains future work: Active Directory/LDAP and Microsoft Entra ID (Azure) integration, SSO/OIDC/SAML, MFA, and finer-grained RBAC are not implemented yet.

### Device inventory and management API

Current agent inventory categories are system, network, storage, services, and software. The server normalizes a significant subset into typed device/child records and keeps latest payloads plus change history. It exposes device detail and cursor-paginated inventory history. The Devices API has bounded pagination, basic search, allowlisted sorting, OS/status/directory/connection filters, and server-derived connectivity state.

Current server-derived presence values include online, offline, never-connected, and unknown. The default online grace period is 90 seconds and is configurable immediately in Maintenance → Settings (`devices.online_grace_seconds`, 15–3600 seconds); `EURYPHOS_ONLINE_GRACE_SECONDS` overrides the database setting when explicitly configured in the service environment. First/last connection timestamps are server-observed; connecting IP through trusted proxies is not complete.

### Audit

Initial audit coverage includes administrator login success/failure, enrollment, approval/revocation, group mutation, job creation/results, duplicate merges, and the job-alert lifecycle (`job.alert.overdue`, `job.alert.acknowledged`, `job.alert.recovered`, `job.alert.closed`, `job.target.marked_indeterminate`, `job.target.retry_authorized`, and `job.target.retry_rejected` (denied non-idempotent retry attempts)). This is an operational audit foundation only. It is not immutable, tamper-evident, retention-governed, or compliance-complete.

### Groups and fleet targeting

The server supports static and dynamic device groups. Groups are optional collections used to select targets for policies, information queries/questions and tasks/actions; every enrolled device remains a fleet device regardless of group membership. Operators can also target devices directly. Group membership is only a target-selection mechanism: it does not grant management permissions or replace per-device authorization. For jobs, membership is resolved transactionally at creation, overlapping targets are deduplicated, and the selected group and device target snapshot are retained in job history.

### Jobs and service control

Job action strings currently accepted by the server include:

- `inventory.refresh`
- `patch.scan`
- `patch.install`
- `software.install`
- `software.uninstall`
- `configuration.apply`
- `service.control`
- `device.reboot`
- `device.shutdown`
- `agent.update`

The allowlist is not proof that an agent executor exists. Server-side validation for `service.control` accepts only a bounded service name and start/stop/restart/enable/disable operations; reserved command name `systemctl` is rejected. The console has initial Start/Stop and Enable/Disable controls, with confirmation for disruptive operations. The agent implements an initial Linux/systemd and Windows service executor. Current agent validation is recorded in Section 7; its builds are cross-build evidence, not runtime certification.

### Current job delivery behavior and known limitation

CURRENT IMPLEMENTATION (legacy HTTP polling): the server atomically marks a queued device target

The agent includes the returned `claim_id` in every result update. The server rejects results from stale claims with HTTP 409, so a delayed result from an expired/reclaimed delivery cannot overwrite a newer attempt. Result processing accepts only an active `received`/`running` target. The agent persists its job locally and sends an idempotent `started` acknowledgement for the active claim **before** running the action; this moves the target from `received` to `running` and removes it from the 10-minute receive-lease reclamation path. Repeating `started` with the same active claim renews `job_targets.updated_at` and returns `heartbeat_recorded` without creating another audit event. A repeated terminal result with the same claim and same terminal status is acknowledged as `already_recorded`; a conflicting terminal status is rejected. A delayed result from a superseded claim remains rejected with HTTP 409.

The agent persists `pending_job` in its existing configuration file with phases `received`, `starting`, `executing`, and `reporting`. It retries start/result messages with the same claim and does not replay an unfinished action after restart. During execution it sends device heartbeats and same-claim `started` heartbeats approximately every 30 seconds. The agent has a bounded job deadline: default four hours, configurable by `job_timeout_seconds` between 60 seconds and 24 hours. A deadline reached before a confirmed result is reported as `agent_interrupted_outcome_unknown`, preserved in the journal, and retried for server acknowledgement on the next cycle.

The administrator API now exposes the most recent target activity timestamp as `updated_at` in each job detail execution and `last_updated_at` in the paginated job list. The browser Jobs list and per-device job detail display these values, allowing an operator to see the last server-confirmed heartbeat/result time.

**Stale-heartbeat visibility:** `EURYPHOS_JOB_STALE_SECONDS` defaults to 180 seconds and accepts 60–86400. The Jobs API returns `stale_running` and `last_updated_at`; job detail returns `heartbeat_state=current|overdue|not_applicable` and the target `updated_at`. An overdue heartbeat means "needs operator review", not proof that the action stopped. This derived state never terminates a process, cancels work, or automatically requeues a running target.

**Administrator overdue-job workflow (schema version 14):** `job_alerts` stores one durable alert per `(job_id, device_id, claim_id)`. The authenticated `GET /api/v1/job-alerts` endpoint materializes up to 500 newly detected overdue alerts per request, reconciles active alert records in batches of 500, and returns a paginated queue with open/acknowledged counts and the retry classification. The console's Jobs navigation displays an active-alert badge and the Jobs view has an overdue review queue. The console refreshes the badge periodically; the queue is also loaded when Jobs is opened. This is an in-console, polling-based notification only: there is no email, push, webhook, or independent background alert scheduler.

An administrator can acknowledge an alert with a required reason. Acknowledgement records review and audit evidence but deliberately leaves the target's execution status as `running`. When a same-claim heartbeat resumes, the alert is marked `recovered`; when the claim or target state changes, the alert is closed. Each lifecycle transition is recorded in `audit_log`.

Resolution requires the alert ID, the exact expected claim ID, an explicit confirmation flag, and a reason. `mark_indeterminate` changes the target to `indeterminate` and records an audit event. It does **not** stop the endpoint process or prove whether the action took effect. A late result from that claim is rejected with HTTP 409. After the agent receives that conflict, it queries the device-authenticated `GET /api/v1/devices/{id}/jobs/{job}/claims/{claim}` endpoint. The server returns `journal_action=retire` only when that exact claim has an explicit administrator resolution (`mark_indeterminate` or `retry`); the agent then persists retirement of only that local journal and never replays the action. Without this server authorization, the local journal remains intact.

Manual retry is limited to `inventory.refresh` and `service.control` operations `start`, `stop`, `enable`, and `disable`. It additionally requires an explicit administrator confirmation that the previous execution has stopped and a recorded reason. `service.control restart`, patch/software installation or removal, configuration changes, reboot/shutdown, agent update, and every unclassified action are not retryable. Retry clears the old claim and queues a fresh attempt; the next claim receives a new ID and increments the attempt number. Delayed results from the old claim remain rejected. The agent uses the claim-resolution endpoint after the expected HTTP 409 and retires the superseded journal only after the server confirms this explicit retry decision. A receive-lease reclaim without an administrator alert returns `retire_if_not_started`, which the agent honors only while its local phase is `received` or `starting`; an executing/reporting journal cannot use that response. This classification is intentionally conservative and must be expanded only with action-specific idempotency evidence.

The job lifecycle is still **not** exactly-once execution or a complete retry system. The server cannot prove whether an endpoint that lost connectivity completed a side effect before the last heartbeat. Explicit operator acknowledgement is not execution recovery. The 10-minute timeout applies only to unacknowledged `received` claims, not long-running `running` actions.

### Browser console

The initial console is served at `/login` and `/console`. Fleet views include overview, Devices, device detail, duplicate review/merge, Groups and Jobs/per-device outcomes. Server administration is separated under **Maintenance**, with a landing page, Accounts, Database, Settings, Deployment, a read-only Certificates view (leaf and CA hierarchy inventories merged in PRs #9 and #10), and an audit-log view. Device detail includes system/category payloads and normalized network interfaces, disks, volumes and services. There is no Performance page yet. Maintenance is a partial implementation: certificate/TLS management and privileged service controls remain outstanding. The Deployment view issues a five-minute single-use Setup handoff code for an administrator to redeem in a locally started Setup app over verified SSH. The UI is an initial operator foundation, not a completed enterprise UX.

### Inventory and performance telemetry boundary

The endpoint agent has real collection and upload paths for five inventory categories: `system`, `network`, `storage`, `services`, and `software`. It sends each category in a separate authenticated `POST /api/v1/devices/{id}/inventory` request. The server stores the latest category payload and append-only change snapshots, and normalizes selected system/network/storage/service/software facts for queries and device detail. Full inventory runs on a 15-minute default cadence; `inventory.refresh` requests a full upload.

This is **inventory**, not live performance monitoring. Existing system fields include CPU identity/core counts, total and available memory, uptime, and root-volume capacity/free space. They do not provide CPU utilization time series, memory pressure/usage history, load average, disk I/O throughput/latency, network throughput, or process resource usage. The current API has no metrics ingestion endpoint, metrics table, or metrics query endpoint, and the UI has no Performance page.

The planned Performance experience must be backed by a separate telemetry pipeline rather than overloading inventory snapshots. The design should include:
- Agent samples with timestamps and collection-quality/status metadata for CPU utilization, memory and swap use, platform load/pressure indicators where supported, per-disk I/O counters/rates, and per-interface network counters/rates.
- Correct counter-delta handling for first samples, resets, device/interface changes, suspend/resume, and unavailable permissions. Do not invent zeroes for missing readings.
- A bounded, authenticated batch-ingestion API and dedicated SQLite time-series tables, with indexes, configurable retention, and down-sampled rollups. Keep sampling frequency and payload sizes bounded; do not write a row every heartbeat.
- A Performance navigation section for fleet-wide health/heatmaps and per-device historical charts, plus clear stale, unsupported, and collection-error states. Optional process-level/top-process data requires explicit privacy and collection controls.
- Real end-to-end agent/server tests and storage/overhead measurements before enabling charts by default.

Do not add a visible placeholder page or sample chart before the metrics pipeline supplies real, timestamped data.

## 6. Current server API surface

Endpoint/device-authenticated routes:

- `POST /api/v1/enrollment` — JSON username/password plus endpoint hostname/OS identity; accepts an active `admin` or `enroller` account and returns a new device UUID and per-device bearer credential. **Current mismatch:** the response also creates a pending-approval state; remove that manual approval gate under DEC-016.
- `POST /api/v1/devices/{id}/heartbeat` — device bearer (current code additionally requires the legacy approved state; remove under DEC-016).
- `POST /api/v1/devices/{id}/inventory` — device bearer (current code additionally requires the legacy approved state; remove under DEC-016).
- `GET /api/v1/devices/{id}/jobs/next` — atomically claim one queued device target; a returned job includes `claim_id` and incrementing `attempt`.
- `POST /api/v1/devices/{id}/jobs/{job}/result` — report started/succeeded/failed/cancelled outcome and the required `claim_id`; stale claims are rejected and duplicate matching terminal results are idempotently acknowledged.

Administrator-authenticated routes use an individual administrator's server-side session cookie and CSRF protection for state-changing requests:

- `POST /api/v1/auth/setup` — loopback-only bootstrap endpoint called over SSH by workstation Setup after the clean installation health check. It creates the first administrator only while the users table is empty; it is not available to remote browser clients.
- `POST /api/v1/auth/session`, `POST /api/v1/auth/logout` — authenticate with username/password and end an individual user session.
- `GET /api/v1/users`, `POST /api/v1/users`, `PUT /api/v1/users/{id}`, `POST /api/v1/users/{id}/password`, `POST /api/v1/users/{id}/disable`, `POST /api/v1/users/{id}/enable` — list/create accounts, change administrator/enroller role, reset another user's password, or disable/enable an account. Role and account-state mutations are audited; role/password/disable operations revoke target sessions where applicable.
- `POST /api/v1/devices/{id}/approve` — legacy manual-approval route to remove under DEC-016. `POST /api/v1/devices/{id}/revoke` — explicit device revocation route to retain.
- `GET /api/v1/devices`, `GET /api/v1/devices/{id}`, `GET /api/v1/devices/{id}/inventory/history`.
- `GET /api/v1/devices/{id}/duplicates`, `POST /api/v1/devices/{id}/merge`.
- `GET /api/v1/jobs` — paginated jobs with target counts, `last_updated_at`, calculated `stale_running`, and indeterminate counts; `POST /api/v1/jobs`; `GET /api/v1/jobs/{id}` — per-target `updated_at` and `heartbeat_state` (`current`, `overdue`, or `not_applicable`) alongside real execution status/error.
- `GET /api/v1/job-alerts` — paginated overdue review queue; `POST /api/v1/job-alerts/{id}/acknowledge` — record administrator review; `POST /api/v1/job-alerts/{id}/resolve` — mark the outcome indeterminate or request a permitted manual retry.
- `GET /api/v1/devices/{id}/jobs/{job}/claims/{claim}` — device-authenticated claim resolution query. Returns `journal_action=retire` only after an explicit administrator resolution, or `retire_if_not_started` when the server confirms a received claim was superseded before execution. It never tells an agent to replay work.
- `GET /api/v1/groups`, `POST /api/v1/groups`, `PUT /api/v1/groups/{id}`, `DELETE /api/v1/groups/{id}`.
- `GET /api/v1/groups/{id}/members`, `POST /api/v1/groups/{id}/members`, `DELETE /api/v1/groups/{id}/members/{deviceID}`.
- `POST /api/v1/auth/session`, `POST /api/v1/auth/logout`, `GET /api/v1/audit`.

Also `GET /api/health`, loopback-only `POST /api/v1/auth/setup`, `POST /api/v1/auth/session`, `POST /api/v1/auth/logout`, `GET /login`, `GET /console` and Go-served assets. There is no Main Server `/setup` page. User-management routes are listed above.

Keep `Euryphos-Agent/docs/PROJECT_HANDOFF.md` synchronized with actual handler behavior if a protocol contract changes. Do not create a separate API Markdown file; this route summary and the agent handoff are the documentation source.

### SBOM and supply-chain implementation

The baseline external FOSS tooling is Syft (Apache-2.0) for SPDX/CycloneDX SBOM generation, Grant (Apache-2.0) for license policy, and govulncheck (BSD-3-Clause) for Go vulnerability reachability. The Go vulnerability database records are CC-BY 4.0 and require attribution. Add pinned, checksum/signature-verified tools to Server and Agent CI/release workflows and retain SBOMs and machine-readable reports with each release. Grype (Apache-2.0) is conditional: use it only with a documented, commercially compatible set of upstream vulnerability feeds; exclude feeds carrying non-commercial/no-derivatives/commercial-scanner restrictions unless separately licensed. Do not add proprietary or mandatory hosted scanners, upload private source/customer inventory to a vendor service, or place these tools in the product runtime. Endpoint-side collection is separate and must prove Windows installed-program and Linux package coverage, resource overhead and payload size before Agent implementation.

## 7. Validation status — do not overstate it

### Server CI

The following historical server CI runs completed successfully on 2026-11-25. Each passed `go mod tidy`, `go test ./...`, `go vet ./...`, `bash -n scripts/install.sh`, and `go build -trimpath ./cmd/euryphos-server`:

- **[45631229526](https://github.com/gitarman94/Euryphos/actions/runs/45631229526)** — stale-running heartbeat classification and API output on commit `752bb1e08643686d197ab62a3fdd40a1c19027d6`.
- **[45631313260](https://github.com/gitarman94/Euryphos/actions/runs/45631313260)** — regression test proving overdue is distinct from execution status and does not mutate a running target, commit `9eb2f91de43099c75a6425fee0571f16ad3969ac`.
- **[45631318715](https://github.com/gitarman94/Euryphos/actions/runs/45631318715)** — console overdue heartbeat display, commit `0a9d32fb40a9ac13cba06214c8bbd441b7febc0a`.
- **[45631324054](https://github.com/gitarman94/Euryphos/actions/runs/45631324054)** — Debian installer default for `EURYPHOS_JOB_STALE_SECONDS=180`, commit `4caea1f413ca9e88c59030c9d551bd9cd2e689f4`.

The API activity timestamp and earlier handoff synchronization runs **[45630523155](https://github.com/gitarman94/Euryphos/actions/runs/45630523155)** and **[45631440620](https://github.com/gitarman94/Euryphos/actions/runs/45631440620)** also passed.

The source-build test installer change on commit `c53a6540eeb6abb9fbb766180938f35e5bcb0347` passed [run 45644152313](https://github.com/gitarman94/Euryphos/actions/runs/45644152313), including module normalization, tests, vet, installer shell syntax validation, and server build. The following README update passed [run 45644160200](https://github.com/gitarman94/Euryphos/actions/runs/45644160200).

The systemd unit-state fix on commit `83d38ff492c85d77d4ed611358c765168c2c0b9c` passed [run 45650543257](https://github.com/gitarman94/Euryphos/actions/runs/45650543257). It passed module normalization, tests, vet, installer shell syntax validation, and server build. The installer now runs `systemctl daemon-reload`, checks `LoadState` and `ActiveState`, stops only an active loaded unit, and preserves the pre-update active/inactive state if rollback is needed.

These checks do not by themselves qualify a live server/agent deployment. A fresh Debian 13 Proxmox CT installation initially failed with systemd `status=203/EXEC`, `Permission denied`. Diagnosis confirmed the release version directory was mode 0700 because the installer sets `umask 077` before using `mkdir -m 0755`; the unprivileged `euryphos` service account could not traverse it. Installer revision `2026-11-25.4` fixed release-directory traversal permissions, and a subsequent test installation completed successfully: the service reached active/running state, `NRestarts=0`, and `GET /api/health` returned `status=ok`. Installer revision `2026-11-25.7` adds the terminal UI, CPU/RAM/disk pre-flight, web access summary, data-preserving upgrade/uninstall, and confirmed purge/reinstall modes. Bash syntax, Go tests, vet, and build passed in [CI run 45659362084](https://github.com/gitarman94/Euryphos/actions/runs/45659362084). The UI/pre-flight and lifecycle modes still require live CT validation; the successful health-check installation was performed with revision `2026-11-25.4`.

### Agent CI

The latest named-account enrollment implementation and installer passed repository CI on 2026-11-29: [agent source validation](https://github.com/gitarman94/Euryphos-Agent/actions/runs/46286506919) and [installer validation](https://github.com/gitarman94/Euryphos-Agent/actions/runs/46286557766). The validation covered tests, vet, Bash syntax, Linux amd64 build, Windows amd64 cross-build, and macOS arm64 cross-build. The new account-based install/enrollment has not yet been run on a real endpoint; Windows still has no installer/service. No tagged agent release has been published; cross-builds do not certify runtime support.

### Overdue-job workflow CI validation

The overdue-job workflow, administrator resolution paths, restricted retry logic, claim-resolution handshake, audit behavior, and associated server regression tests are on the server `main` branch. The source/test commits include:

- `620281bc78477e342b96bbee7c5fcec1cb1e3bbe` — durable alert table, queue API, acknowledgement, indeterminate resolution, and restricted retry.
- `4b7cf2370612777e0321cdcac2afae12ceeb752e` — queue, audit, recovery, late-result, retry-confirmation, and retry-allowlist tests.
- `dfb14bbb7547dcc92482af9295c0d5acd611f018`, `bbc026463d73f50a0ac4d6da09811838b89d1a8b`, `5129dd8c667953fc13c84d626935d3f73222c068` — administrator console queue, pagination, and embedded JavaScript string fix.
- `e2621396c22b3b4d8e927348c6cac6a7d0318f98` — bounded alert reconciliation batches and throttled last-seen updates.
- `bffde59e20b7264b6ab13b7a44e40a6f4e0ab114` — device-authenticated claim-resolution response for agent journal retirement.
- `993af998837690ee87a36161422f1cc81b344ef6`, `2754ab7ba856a7b2e15823090fd5776e088b71d2` — regression coverage for administrator-authorized journal retirement and receive-lease reclaim.
- `22f6d0593e1944f04cff8a38d8ff0e9c19ea434f`, `dc9217d41bfee8a1d41b97c03cabb660b6213109` — audit and tests for denied non-idempotent retry attempts.

The corresponding agent commits are `f8122ac58801f8e286ac7e30c2a1989e4d2aa5b3`, `f786a4faad149f0a6f3ae4d04f1f20fb0f8d6898`, `602a41f5c76c7bac95dc2c06aaea22b59249a2bc`, and `cebed6eb687530ada40c4c5385bd02e20bafcacc`.

**Account-authentication and IPv4 CI history (2026-11-29):** Earlier account-authentication builds passed [run 46288643783](https://github.com/gitarman94/Euryphos/actions/runs/46288643783). The current revision replaces one-time setup/recovery codes with code-free first-administrator creation, rejects any setup attempt after the first account exists, removes the setup-token table from existing databases, and retains the installer-only primary password reset. The current server and installer changes passed [run 46297374868](https://github.com/gitarman94/Euryphos/actions/runs/46297374868), including Go tests, vet, installer syntax and build. CI results are not evidence that a version has been deployed on the live CT or that a real endpoint has enrolled.
### What has not been demonstrated

No real running server + installed agent end-to-end test has been completed. No actual Linux or Windows endpoint service operation has been runtime-tested. Cross-compilation and GitHub CI do not certify runtime compatibility. No first tagged GitHub server release has been published. The split-listener implementation has been installed on the operator's Debian 13 CT and the installer reported the service active with both API and web UI health checks passing. The **new local-account authentication version** has only been validated in CI and has not yet been deployed on the CT. Populated-data upgrade preservation, backup contents, failed-upgrade rollback, reboot recovery, and restore remain to be independently validated. Cryptographic release signing/provenance, fleet load benchmarks, penetration testing, and supported-OS certification remain incomplete.

### Current operator CT — 2026-11-29

The operator reports the test CT is configured with 4 vCPU, 4 GiB RAM, and a 20 GB disk. The split-listener upgrade completed successfully: the installer reported the Euryphos service active, API and web UI health checks passed, the API listening on TCP 80, and the web UI on TCP 8080. The reported UI address is `http://192.168.0.202:8080/login`, and the API address is `http://192.168.0.202`. This verifies the split listeners on the CT at the runtime level; it does not verify the new user-account authentication version, since that version has not yet been installed.

Historical LAN-only browser test note: an earlier build used `EURYPHOS_COOKIE_SECURE=false` because it served plain HTTP. Current main always sets the session cookie Secure flag and has no plaintext listener. Do not restore the historical exception. No end-to-end server/agent enrollment has yet been reported.

Do not claim that the new account-authentication upgrade, a populated-fleet database upgrade, backup restore, failed-upgrade rollback, proxy/TLS, or purge lifecycle has been runtime-tested until there is separate evidence.

When writing status, distinguish:
- source code exists;
- unit/integration tests pass;
- CI passes;
- cross-build passes;
- runtime test passes on a named OS;
- end-to-end server/agent test passes;
- production/release qualification passes.

These are separate evidence levels.

### Repository-wide production-readiness audit — 2026-12-02

**Repositories reviewed:** [Euryphos server](https://github.com/gitarman94/Euryphos) and [Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent). The server repository contains the Go server, PKI helper, workstation Setup, embedded UI, deployment units, release/install scripts, CI and two authoritative project documents. The agent repository contains the separate Go endpoint binary, Linux/Windows inventory providers, Linux installer and systemd unit, tests, CI, and its own handoff. No agent source is vendored into the server repository.

**Verified source/CI facts:**
- The initial P1.7.1 run #46777867695 failed at the signed-provenance installer contract because `scripts/install.sh` had Git mode `100644` while CI requires it to be executable. The mode was corrected to `100755` in commit `4e84da46163fc64c6f9953ff1d169ed93a17591b`. After module metadata was normalized, final PR-head run #46779282583 passed the complete workflow; P1.7.1 was merged in PR #38.
- The agent's latest main-branch CI run #46304564469 passed its Go tests, vet, Linux build, Windows amd64 cross-build and macOS arm64 cross-build. This does not establish real OS runtime qualification.
- The agent README correctly marks the client as early development and not production-ready. Its current implementation uses HTTP heartbeat/job polling; NATS agent transport, patch/software/configuration deployment, signed self-update, Windows service installation and native macOS support are not implemented. The agent release workflow now emits GitHub artifact attestations for release archives and checksums; CI validates this contract, but the agent installer does not yet verify the attestations.
- The server README now reflects that P1.6.4.8 is merged in PR #37 and distinguishes the existing NATS service/Master client foundation from the still-missing agent NATS transport.

**Defects corrected in this audit:**
- Corrected the server installer executable bit rather than weakening or removing the CI check for signed SLSA provenance verification.
- Normalized stale `go.mod`/`go.sum` metadata exposed by replacing CI's silent `go mod tidy` mutation with `go mod tidy -diff`; removed an unused indirect dependency and stale checksums. The same metadata check is now required by server validation and tagged-release workflows. The final PR-head validation run #46779282583 passed the metadata check, Go tests/vet, shell syntax, distribution fixtures, Linux release packaging, NATS mTLS/authorization integration, provenance checks, server/PKI/Setup builds and Windows Setup cross-build.
- Corrected stale server README status that described the already-merged P1.6.4.8 central audit work as still in progress.
- Clarified the server/agent NATS implementation boundary and added a direct production-readiness warning.

**Production blockers that remain explicit (not silently waived):**
1. No complete, current end-to-end server plus enrolled Linux/Windows agent qualification has been demonstrated. The latest server authentication/runtime code has not been proven on the operator CT.
2. The Agent must run as Linux root / Windows SYSTEM under owner decision DEC-056. The Windows service lifecycle is incomplete; the privileged service, installer, IPC, keys and updates still require security hardening and real-target qualification.
3. The agent currently permits HTTP only through explicit opt-in; HTTP exposes enrollment credentials and device bearer tokens to network interception. Normal deployments require HTTPS and the planned transport trust/mTLS migration.
4. The agent's one-shot source bootstrap downloads the current public branch without signed release provenance. The product release/update/rollback path for the agent is not complete.
5. Windows has a cross-build but no installer/service lifecycle. macOS is planned, not implemented.
6. P1.7.2.1 adds source-level DNF dependency handling, Setup DNF preflight and baseline SELinux file contexts for RHEL/Rocky/AlmaLinux 9/10. P1.7.2.2 RPM publication/staging and P1.7.2.3 process confinement are now merged. Runtime certification remains open until tagged-release consumption and real-target install/upgrade/recovery/AVC drills pass.
7. Populated-data upgrade, restore, failed-upgrade rollback, reboot recovery, and uninstall/purge behavior require repeatable disposable-target drills. Earlier operator-reported CT health checks do not validate the latest authentication and PKI revisions.
8. Fleet-scale load, failover, independent penetration/security review, and production support certification remain outstanding.

**Audit conclusion:** source validation is progressing and one CI defect was corrected, but the product is not production-ready. Keep the above blockers in the active backlog and do not label a platform or workflow production-supported until the corresponding real-target acceptance evidence exists.

## 8. Target product requirements to preserve

### Fleet/device record

One computer per device row. The Devices view must be server-paginated and searchable. Required default columns: hostname, local IP, server-observed connecting IP, OS/version, agent version, connectivity, last connected, and last boot. Device identity validity and explicit revocation are separate from connection state (online/offline/never connected). The pending/approved manual gate is not part of the intended product workflow (DEC-016).

Device detail should group and expose:

- Identity/directory: hostname, FQDN, domain/join state, OU, site, device ID, serial, SMBIOS UUID, device/chassis type, current user and active sessions when permitted.
- Location/time: timezone and offset; optional GPS only under strict local opt-in; assigned site/building/room is distinct from sensor-derived location.
- Hardware: manufacturer/model, CPU, cores/threads, memory/modules, GPU, DPU as a separate category, BIOS/UEFI, boot mode, battery, disks/volumes, encryption and health where available.
- OS: family, distribution/product, edition, normalized/human version, build/revision, kernel, architecture, reliable install date, last boot/uptime, support lifecycle where a source exists.
- Network: multiple NICs and addresses, IPv4/IPv6 prefixes, MAC, link type/state/speed, DHCP server and leases, gateways, DNS/search domains, optional Wi-Fi SSID only with a separate local privacy policy, connectivity events, bytes/latency where measured.
- Agent/security: agent version/build/channel/service status, update time, certificate public metadata only once certificate identity exists; never display or upload private keys or bearer secrets.
- Activity: job history, agent events, reconnects, failure categories, and inventory freshness.

Every fact should carry observation/receipt time, source/provider, schema version, and collection status. Distinguish unsupported, unavailable, failed, permission denied, stale, not reported, and privacy-disabled. Never replace unknown values with zeroes or fabricated values.

### Dashboard, search, and charts

Fleet overview should include total/enrolled/revoked devices, online/offline, OS/version, hardware/software summaries, patch/compliance, vulnerable/unsupported devices, agent version drift, job activity/failures, configuration drift, and inventory freshness. Every count drills down to real matching devices.

Search/filter should eventually include hostname/FQDN/domain, serial/asset tag/UUID, local and connecting IP, MAC, OS/build, hardware, software name/publisher/version, services/processes/configuration, patch/CVE state, agent version, groups/tags/site/owner/environment, compliance, and activity. Always bound pagination server-side; never load an entire fleet into browser memory.

Time-series charts must use real persisted samples and show units, source, interval, time range, and gaps. Missing data is not zero. Required future trends include CPU, memory, per-volume storage, network throughput/latency, battery, connectivity, job/patch activity, inventory changes, fleet enrollment/online/agent version, and outcomes. This requires a separate bounded metrics model; current inventory history is not a metrics store.

Comparison view: compare a bounded number of devices side by side, allow an explicitly selected baseline, highlight differences, and preserve unavailable/stale/unsupported states. GPS must be excluded from default compare/export and require explicit sensitive-data permission plus confirmation.

### Inventory completeness

Beyond the current initial categories, the target catalog includes:

- SMART/disk health, RAID/device-mapper/controllers, encryption, GPU/DPU, memory modules, firmware and Secure Boot/TPM.
- Broader Linux network manager/DHCP providers (NetworkManager, systemd-networkd, dhclient and derivatives), Wi-Fi, traffic/latency.
- Certificates/thumbprints/expiry (public metadata only), local users, interactive sessions, processes only under explicit policy, scheduled tasks/cron/systemd timers, drivers/modules, listening ports where enabled.
- Firewall/encryption/AV/EDR/security posture and selected configuration values.
- Software metadata beyond package names/versions, machine/user install scope, app bundles and trusted source where available.
- Category freshness, collection errors, source confidence, full/delta collection and retention.
- Native macOS providers in a later phase.

Sensitive process command lines, user/session data, GPS, network identifiers, and unique hardware identifiers require explicit access control, minimization, read/export auditing, retention, and redaction. Never collect passwords, tokens, private keys, or unrelated personal files.

### GPS privacy acceptance

Fresh install/migration defaults to disabled. When false, the agent must not call location APIs, retain coordinates, or upload GPS data. Server policies cannot enable it. Explicit enablement requires a local administrator action and OS permission. No continuous tracking; only configured inventory cadence. Upgrades, repair, reset, and reconnect preserve the disabled state. Timezone is collected separately.

## 9. Prioritized remaining work

Use this order unless fresh test evidence reveals a blocking issue. Do not jump to advanced inventory or UI work while the execution path is unreliable.

### P0 — CI and source validation completed

The current server main branch has passing CI for tests, vet, installer shell syntax, and server build. The current agent main branch has passing tests, vet, Linux build, and Windows/macOS cross-builds. Exact run IDs and commit SHAs are recorded in Section 7. This does not certify a running server/agent deployment on any endpoint OS.

### P1 — Run the complete server-agent workflow on real Linux and Windows machines

This is the next engineering priority after the alert workflow is verified in CI. Use disposable VMs and a test server/database. For each OS, prove:

- **Current implementation test only:** legacy HTTP enrollment, device heartbeat and all currently implemented inventory categories. Manual approval is a known mismatch to DEC-016, not an intended target behavior.
- A safe typed action reaches the endpoint, is started, executes, and reports its real result.
- Long-running heartbeat renewal; endpoint/network interruption; agent restart with each persisted journal phase; server restart; lost result response and retry; late/stale claim rejection.
- Overdue alert detection, acknowledgement, heartbeat recovery, indeterminate resolution, and a manual retry only after independently verifying that the prior process stopped.
- No duplicate action execution when a result response is lost or the endpoint restarts. Capture logs and audit rows for each test.

Record exact OS edition/version, agent/server commits, test sequence, and evidence. Cross-builds and unit tests are not substitutes for runtime tests.

### P2 — Complete job lifecycle safety before patch deployment

- Explicit expiry/deadline and cancellation rules; documented state transitions and operator expectations.
- Bounded retry/backoff/jitter and action-specific idempotency classification beyond the narrow current manual retry allowlist.
- Protocol compatibility/version negotiation and recovery tests for concurrent fleet jobs.
- Operational handling for unreachable endpoints, stale local journals, and administrator decisions without silently discarding uncertain outcomes.
- Keep audit evidence for each delivery attempt, recovery, cancellation, manual retry, and final result.
- Avoid whole-fleet scans; retain indexes and bounded query/processing batches.

Do not claim exactly-once delivery. Design honestly around at-least-once delivery with idempotency/deduplication.

### P2 — Real end-to-end vertical slice and security

Before implementing mass patch execution, prove one real Linux endpoint and one Windows endpoint can:

1. **Legacy current-code check only:** enroll and receive the existing device token.
2. **Legacy current-code check only:** verify the current pending/approval mismatch is reproduced and documented, not treated as intended behavior.
3. Verify heartbeat and upload all currently implemented inventory categories.
4. Show normalized device fields, disks, volumes, services, and installed software in SQLite and the console.
5. Receive a typed job, execute a safe test action, and report success/failure.
6. Lose connectivity/restart and recover without losing or silently duplicating state.
7. Be revoked; old credentials must fail.
8. Preserve duplicate merge continuity where applicable.

Add versioned NATS message schema/compatibility tests; restricted bootstrap; unique device certificate issuance, rotation and revocation; policy signing and publication authorization; fine-grained RBAC/AD integration; MFA/SSO decisions; execution-context boundaries; proxy/firewall compatibility; request replay resistance; secret/trust rotation; sensitive inventory permissions; and tamper-evident audit/retention. Preserve the owner-required root/SYSTEM Agent service. The current local `admin`/`enroller` role split and per-user browser sessions are not a complete enterprise RBAC model.

### P3 — Patch discovery, then deployment

Implement **read-only discovery first** and verify real results before any installation action.

Linux discovery providers:
- Debian/Ubuntu/Mint/LMDE: dpkg/apt package and update metadata.
- Arch/CachyOS: pacman metadata, rolling-release synchronization, mirror/keyring/conflict conditions.
- Fedora/Nobara: RPM plus dnf/dnf5 update metadata.
- Bazzite/Atomic: rpm-ostree/image deployments, pending deployment, reboot and rollback status. Never treat it as mutable Fedora with ordinary host dnf.

Windows: native Windows Update provider, applicable updates, classifications/severity, KB/CVE metadata where available, prerequisites, reboot requirement, install state and errors.

Store updates per device with source, version, applicability, severity, timestamps, reboot requirement, and status. Test stale metadata, provider unavailable, offline, and permission cases. Then add selected update installation, verification, reboot policies, campaign targeting, approvals, rings (pilot → early → broad), maintenance/blackout windows, concurrency/rate limits, retry/exclusion, rollback/compensating actions, emergency/zero-day workflows, and post-action fleet re-query. Never mark a patch successful until post-state verifies it.

### P4 — Software, configuration, and endpoint actions

- Approved software catalog and package metadata; install/uninstall/upgrade with signature/hash/provenance verification.
- Desired-state configuration policies with versioning, assignments, precedence/conflict handling, drift detection, remediation and verification.
- Typed catalog for service actions (initial executor exists but remains CI/runtime gated), reboot/shutdown, diagnostics, and later approved automation packages.
- Do not add arbitrary shell as an unrestricted job type.

### P5 — Inventory, performance telemetry, console, and reporting

- Complete missing inventory domains listed in Section 8, prioritizing high-value fleet queries and safe provider behavior.
- Implement a separate, versioned agent performance-sampling contract and server metrics ingestion/query API. Start with CPU utilization, memory/swap use, load/pressure where supported, disk I/O, and network throughput/error counters; treat process-level detail as an explicit privacy-controlled option.
- Store bounded timestamped samples in dedicated SQLite tables, handle counter resets and collection gaps, define retention/down-sampling, and measure agent/server overhead before setting a default sample cadence.
- Add a real Performance navigation section with fleet summary, device-level time-series charts, time-range selection, freshness/status indicators, and explicit unsupported/unavailable states. Do not render fabricated or placeholder telemetry.
- Finish Devices columns/search/filter/sort, detail sections, freshness/error states, bulk-target preview, visual dynamic-rule builder, comparison/baseline, live job console, and audit/activity.
- Add reports, sensitive exports with RBAC/audit, compliance evidence, policy/drift reports.
- Keep all counts and views backed by real server queries.

### P6 — Installers, releases, and operations

**Server first target — implementation started:** the repository contains a shared Go server installer/updater at `scripts/install.sh`, a systemd unit at `deploy/euryphos.service`, and a tag-triggered release workflow at `.github/workflows/release.yml`. Debian 13 is the reference target; P1.7.2.1 adds source-level APT/DNF and baseline SELinux file-context handling for RHEL/Rocky/AlmaLinux 9/10. Red Hat-family runtime qualification is not yet complete. GitHub releases contain static Go server archives for Linux amd64/arm64 and a SHA-256 manifest. Installation creates the `euryphos` unprivileged account, keeps configuration at `/etc/euryphos/euryphos.env`, stores SQLite at `/var/lib/euryphos/euryphos.db`, and runs directly under systemd. Upgrade stages a versioned binary, stops the service, creates and integrity-checks a SQLite backup, atomically switches the binary, and health-checks startup. A failed upgrade restores the previous binary and the pre-upgrade database. The server now handles SIGTERM/SIGINT with graceful HTTP shutdown and closes SQLite before systemd completes stopping it.

**Still required before calling this deployment production-ready:** publish the first tagged release and execute the tag-triggered workflow; deploy the current installer and local-account UI on the test CT; verify IPv4-only API TCP 80, IPv4-only UI TCP 8080, CORS login, first-administrator creation without a setup code, installer-based primary password reset, named-account agent enrollment, and approval; repeat fresh install; test upgrade with populated fleet data and verify account/device credentials and data survive; test failed-upgrade rollback, reboot/startup, manual backup/restore, disk-full/backup-failure, data-preserving uninstall, and destructive purge/reinstall in a disposable CT. The source, unit/integration tests, vet, installer syntax, and Go build pass in CI; the current authentication UI/IPv4 version has not yet been runtime-tested on the CT. Add cryptographic release signing/provenance verification; the installer currently validates SHA-256 checksums against the release manifest but does not establish a separate signing trust root. Do not add Docker or Docker Compose deployment files.

**Linux agent:** signed immutable Go releases and checksum manifest; client-only installers/service lifecycle for Arch/CachyOS, Debian/Ubuntu/Mint/LMDE, Fedora/Nobara, and a separate image-aware Bazzite/rpm-ostree approach. Preserve config/credentials on upgrade; support repair/uninstall/rollback.

**Windows agent:** signed MSI or chosen installer, native service, restrictive ACL/DPAPI secret handling, install/repair/upgrade/uninstall/rollback, reboot recovery and EDR/AV compatibility.

**macOS later:** Intel/Apple Silicon binaries, launchd, Keychain, signed/notarized PKG, MDM deployment, native inventory/update.

### P7 — Scale and enterprise release gate

- Benchmark SQLite concurrent heartbeat/inventory writes, job dispatch, group expansion, device search, history queries, and UI workloads with representative fleet sizes.
- Define target fleet size, request throughput, p50/p95/p99 latency, queue latency, inventory freshness, and storage growth before claiming scale.
- Define retention, pruning, online backup, restore objectives, integrity checks, migration backup/rollback, WAL management, disk-full behavior, and disaster recovery.
- Add server observability: structured logs, metrics, health, queue lag, database health, agent connectivity and job failure rates.
- Penetration test, dependency/license review, threat model review, release signing, reproducible build/provenance, support matrix and runbooks.
- No operating system is certified simply because a binary cross-compiles.

## 10. Platform support target matrix

All platforms remain **planned/not certified** until installation, service lifecycle, inventory, update behavior, communication, recovery, and security acceptance tests pass on each named release/architecture.

| Family | Target | Native management direction |
|---|---|---|
| Arch | Arch Linux, CachyOS; later EndeavourOS/Manjaro | pacman; rolling-release safeguards and derivative validation |
| Debian | Debian 13 and supported stable releases | dpkg/apt |
| Ubuntu | Current and previous supported LTS | dpkg/apt |
| Mint | Ubuntu-based Linux Mint and LMDE as separate tests | dpkg/apt; LMDE uses Debian base |
| Fedora | Fedora Workstation/Server | RPM, dnf/dnf5 |
| Fedora derivative | Nobara | RPM, dnf/dnf5 plus derivative-specific differences |
| Atomic | Bazzite; later Silverblue/Kinoite | rpm-ostree/image deployment, reboot, rollback; no ordinary mutable-DNF assumptions |
| Windows | Workstations and Server; version floor to be chosen | native CIM/WMI, service APIs, Windows Update, signed MSI |
| macOS later | Intel and Apple Silicon | launchd, Keychain, Apple APIs, signed/notarized PKG |

Each OS/release/architecture is independently qualified. Shared package-manager ancestry does not automatically certify a derivative.

## 11. Server deployment configuration reference

### Debian 13 / Proxmox layout

| Resource | Path / identity |
|---|---|
| Versioned binaries | /opt/euryphos/releases/<version>-<checksum>/ |
| Active release | /opt/euryphos/current |
| systemd unit | /etc/systemd/system/euryphos.service |
| Protected environment | /etc/euryphos/euryphos.env, root-only |
| SQLite database | /var/lib/euryphos/euryphos.db |
| Backups | /var/lib/euryphos/backups/ |
| Service account | euryphos:euryphos |
| Logs | systemd journal |

### Listener and certificate configuration

**Current main implementation:** DEC-052 mandatory HTTPS-only ingress is now implemented in source. The Server requires the Master HTTPS identity and serves browser UI plus HTTP API routes from one TLS listener (default TCP 443). There is no standalone plaintext UI or compatibility API listener.

- `EURYPHOS_HTTPS_LISTEN` — mandatory TLS listener, default `:443`.
- `EURYPHOS_HTTPS_SERVER_NAME` — DNS name or IP present in the Master HTTPS certificate SANs.
- `EURYPHOS_DB_PATH` — local SQLite path.
- `EURYPHOS_AUTO_MIGRATE` — in-code schema initialization/upgrade.
- `EURYPHOS_ONLINE_GRACE_SECONDS` and `EURYPHOS_JOB_STALE_SECONDS` — validated runtime limits.
- Legacy `EURYPHOS_LISTEN`, `EURYPHOS_API_LISTEN` and `EURYPHOS_HTTPS_ENABLED` settings are removed by installer migration; explicit legacy HTTPS disablement fails closed.
- The optional Agent mTLS API listener remains separate and disabled unless explicitly provisioned. It is not the approved long-term Agent transport.

The installer provisions or preserves the Master HTTPS identity, rejects port 80, and performs CA-verified HTTPS health checks. First-run fallback creates a purpose-bound self-signed Master HTTPS leaf; partial or conflicting PKI state fails closed. Workstation Setup uses loopback HTTPS with an ephemeral in-memory certificate.

**Validation:** main CI run [47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868) has passed Go tests, vet and installer/deployment checks; packaging, NATS integration and build steps were still running at the time of this update. Disposable Debian 13 clean-install, upgrade, first-admin, certificate trust, restart and rollback qualification remains outstanding.

### Upgrade safety

A normal upgrade must stage and verify a new release, preserve protected configuration and customer data, create an integrity-checked SQLite backup, stop only the Euryphos service for activation, switch the active release atomically, and restore the previous release/state if health checks fail. The installer does not reboot the container or host. Debian 13 disposable-target testing of upgrade, restore, interruption and reboot behavior remains a release gate.

## 12. AI continuation and change-control instructions

When continuing this work after chat history loss:

1. Read this document first. Then inspect the current GitHub main heads and Actions status; this handoff may lag commits.
2. Read only the source files and tests relevant to the next task. Do not dump the whole repository or load every documentation/source file into context.
3. Treat source and executable tests as truth. This handoff describes intended/current state but may need correction after inspection.
4. Continue the highest-priority incomplete task in Section 9. Prefer small vertical slices with API, persistence, agent behavior, failure handling, tests, and docs together.
5. Preserve the Go-only, SQLite, two-repository split, compact-file, and performance constraints.
6. Do not implement patch installation before read-only discovery and reliable job delivery. Do not implement a broad action before proving its authorization, validation, executor, result reporting, audit, timeout, and recovery.
7. Never claim completion from a placeholder, route, UI button, cross-build, or an old green CI run. Record exact commit, run, steps, and platform evidence.
8. After verified changes, update this file's implementation snapshot, CI evidence, and next priority. Keep README concise and public-facing. Do not create separate status/roadmap/API/support/architecture/installer Markdown files.
9. Keep code changes scoped. Avoid unrelated refactors and large new file trees. Preserve user changes and historical data.
10. If blocked, record the exact failing test/log and the smallest next action; do not hide the blocker or claim an unverified pass.

### Immediate next task — dependency order

1. **Live-broker end-to-end enrollment qualification.** Use the actual Agent `requestNATSBootstrapEnrollment` helper against the Server auth-callout and bootstrap handler on a pinned NATS 2.15.3 broker. Verify the broker certificate/DNS/SPIFFE checks, bootstrap-only JWT permissions, SQLite device row and audit row, one-time reply correlation, replay rejection and cross-session denial. Keep this as a focused cross-repository harness, not a broad deployment project.
2. **Move CSR/certificate exchange onto the authenticated broker path.** After the Server assigns the permanent UUID, the Agent must generate its private key locally and submit a UUID-bound CSR. Design the second-stage authorization carefully: the shared bootstrap credential must not authorize certificate issuance for existing devices or allow claiming another device. Bind the second stage to the newly created device's enrollment capability and local proof of possession; make retries idempotent and interrupted exchanges recoverable.
3. **Activate ordinary certificate-authenticated Agent WSS sessions.** Present the stored device certificate, validate current issuer/CRL, and issue only the device's own check-in, inventory, results, work and private reply permissions. Prove revoked, expired, merged, wrong-device and cross-device denial before switching normal traffic.
4. **Implement durable message delivery.** Add versioned contracts, Server SQLite outbox, encrypted Agent journal, stable IDs, receipt/progress/results, idempotency/deduplication, offline replay and restart reconciliation. Benchmark JetStream/consumer topology rather than assuming one consumer per Agent.
5. **Implement push and logical check-in.** Push new policies, information requests and urgent work; reconcile policy revisions, device facts, certificate status and queued results at a measured staggered cadence. Leave unresolved cadence values open until owner decisions and load measurements.
6. **Qualify Windows/Linux endpoints and deployment.** Test real-host enrollment, key protection, renewal/revocation, upgrade/rollback/recovery and progressive fleet load. macOS remains later. Keep external WSS and remote broker placement separate until install, trust, health and recovery paths are qualified.

**Parallel workstream:** continue P0.1 as one focused source/spec audit per change. Do not block the NATS dependency chain on an exhaustive audit of unrelated modules. Do not start patch installation before device identity, authorization, durable delivery, result verification and audit are proven.


---

## 13. Product completion definition

Euryphos is not enterprise-ready until an operator can securely enroll a declared-supported endpoint, see accurate fresh inventory, find every endpoint matching a fleet query, preview and approve a target set, dispatch work promptly, durably queue eligible offline work, observe receipt/progress/failure/retry, verify the actual endpoint state, and export authorized evidence/audit records. This must work across the published platform matrix at a measured and documented fleet scale with tested backup, restore, upgrade, rollback, and security controls.


---

## 15. Server configuration, retention and database operations

### Authoritative server configuration

The SQLite `server_config` table is the authoritative persisted store for customer-adjustable server-wide settings. It uses typed key/value records with a stable key, current value, original default, value type, category, description, update timestamp and updating administrator. New defaults are inserted with `INSERT OR IGNORE`; schema upgrades must never overwrite customer values.

The central Go `ConfigManager` is the application read/write boundary. It validates supported keys, types and ranges, caches settings briefly, and refreshes them so authorized direct database edits are observed without restart. System services and scheduled jobs must obtain customer-adjustable settings through this manager, not embed policy values as constants.

Initial settings:
- `retention.default_days`: 90 days (valid range 1–3650).
- `database.maintenance.enabled`: true.
- `database.maintenance.optimize_interval_seconds`: 86400.
- `database.maintenance.wal_monitor_interval_seconds`: 300.
- `database.maintenance.integrity_check_interval_seconds`: 604800.
- `database.maintenance.deep_check_interval_seconds`: 2592000.
- `database.maintenance.cleanup_batch_size`: 1000.
- `agents.default_checkin_interval_seconds`: 30.
- `jobs.default_timeout_seconds`: 14400.
- `jobs.default_retry_limit`: 3.

Authenticated administrator API:
- `GET /api/v1/settings`
- `PUT /api/v1/settings/{key}` with JSON `{"value": ...}`

Updates are type/range checked and audited. The browser settings page and full server task scheduler are still outstanding. The settings table, central service and API are the first implementation increment, not a complete settings experience.

### Retention contract

The default server historical-data retention is 90 days and can be changed by the customer (including 60 or 45 days) through `retention.default_days`. Retention is rolling and applies to historical operational data, including inventory history, resolved alerts, completed job results/history, audit/authentication events and telemetry history when those tables are introduced.

Do not delete durable/current state as part of general retention: device identities and current inventory, current policies and groups, administrator accounts, unresolved alerts, and queued/running/retryable jobs are preserved. Device retirement/deletion is a separate explicit lifecycle operation.

Cleanup must be bounded and restart-safe, use indexed date columns, and avoid long write transactions that monopolize SQLite's single writer. If an offload/archive job is configured for a record class, it must write a manifest and checksums, verify the archive, and only then purge corresponding live rows. Archive failure must never cause data deletion. If no archive is configured, expired historical data becomes eligible for purge.

### SQLite maintenance scope

A server-side maintenance scheduler, separate from the endpoint job engine, will run configured tasks for query-planner optimization, WAL monitoring/checkpointing, bounded retention cleanup, routine/deep integrity checks, foreign-key checks and conditional space reclamation. Full VACUUM is not a routine daily action; use thresholds and an appropriate maintenance window. Track DB/WAL size, freelist pages, write contention, query latency, slow queries and task outcomes. Online backups and tested restore procedures remain mandatory.

The settings service/API has been added, but maintenance scheduling, retention deletion, archive/offload workflows, database metrics and the administration dashboard are not yet implemented.

## 16. Endpoint local state, telemetry and trusted command delivery

**OWNER-APPROVED TARGET:** the Agent receives an installation-provisioned XML configuration file containing runtime variables such as Server/broker address and logical check-in interval. The exact XML schema and migration from current JSON implementation remain open. Operational data is stored separately in encrypted local SQLite database file(s); the XML configuration is not the client database. Local security/privacy restrictions take precedence over Server policy; GPS remains subject to the client-level disable control.

### Encrypted local Agent SQLite database

**OWNER-APPROVED (DEC-064/DEC-068):** the Agent stores policies, policy state and persisted information collected from or exchanged with the Server in encrypted local SQLite database file(s). The local database is distinct from the Server's SQLite database. It is expected to contain queryable tables that the eventual policy runtime can read.

The Agent must durably store collected information, requested information, task/policy output, acknowledgements and pending results before considering those records safe for transmission. When NATS is unavailable, data remains locally queued and is sent when the broker connection is available. Server-side persistence remains authoritative for the central fleet record; NATS is the transport, not the durable database.

The encryption implementation, key storage/protection on Linux and Windows, integrity/authenticated encryption, database migration, crash recovery and backup/restore remain open engineering choices. Earlier proposals for encrypted flat-file segments, AES-256-GCM per-segment keys and wrapping every segment key to a Server public data-encryption certificate are **not owner-approved** and must not be treated as selected architecture.

A local database protected by encryption can protect against ordinary local users and offline media theft, but it cannot guarantee secrecy from a fully privileged root/SYSTEM administrator who controls the running endpoint and can inspect process-accessible keys. The product still requires the Agent to run as root/SYSTEM; this is a trust-boundary limitation, not a reason to replace the owner-approved service identity.

### Device certificates and bootstrap

Installation supplies public trusted root/intermediate certificate material so the Agent can validate the Euryphos broker/server certificate, plus the reusable shared bootstrap credential in the Agent installer/package or install-time configuration (DEC-071). Its scope is not yet finalized; the recommended model is one credential per Euryphos Server deployment, not a universal product-wide secret. The credential is shared across installations using that package; it is not a per-machine secret and must be treated as extractable. CM, manual and non-domain installs use the same enrollment path; CM does not call an Euryphos provisioning API. The credential authorizes only creation of a new Euryphos identity and issuance of an individual device certificate. Its rotation, package generation, scope and abuse controls remain to be specified.

After successful authorized bootstrap, the Server generates a permanent Euryphos device UUID and issues an individual X.509 device certificate. The UUID is the certificate's cryptographic identity; available hardware serial and fallback identifiers are signed attributes, not credentials for claiming another device record. The certificate is signed by the Euryphos issuing CA and becomes the Agent's identity for future NATS WSS/TLS communications.


### Agent communication and internal broker boundary

**Current Agent transport (legacy implementation):** direct HTTPS to the Master machine API. **Approved target (DEC-053/DEC-085):** persistent outbound NATS over WSS/TLS to the broker tier; Master communication is routed through NATS. The database remains the durable job/result record.

**NATS role:** NATS is the owner-approved Agent message switch and internal Server/service broker. Current implementation is an optional loopback-only broker with a Master mTLS health-probe client. The target allows NATS to run beside the Master or on dedicated node(s) according to load. Agent connections, broader message contracts, multi-node Setup, cluster routing and failover still require implementation and qualification.

**OWNER-APPROVED TARGET (DEC-053/DEC-065):** Agent-to-NATS persistent TLS sessions, unique per-device X.509 client certificates, per-device subjects and broker-routed Agent commands, policies, requests, acknowledgements and results are the selected architecture. The current code still has only the transitional HTTP path and loopback NATS health probe. Implement the authenticated bootstrap, check-in contract, client certificate validation, durable delivery and recovery before calling the target complete.

The internal broker's placement is independent of the SQL/database placement. Either role may be co-located with the Master or placed on dedicated node(s); each separated role requires its own supported connection, identity, deployment, health and recovery lifecycle.


## 17. Current implementation status for this scope

- Server configuration table, initial defaults, validated central Go configuration manager and administrator settings API: implemented in the development branch; CI passed for commit `d4e69a77492c7b660eb5cb77845539b043bc32e0`.
- Settings UI: not implemented.
- Configurable retention enforcement and archive-before-purge jobs: requirements documented; not implemented.
- Automated SQLite maintenance scheduler and metrics: requirements documented; not implemented.
- Client encrypted segment format/key wrapping: architecture documented; no implementation committed yet.
- Client metric collection, hierarchical rollups, local retention cleanup and upload: not implemented.
- Device certificate issuance/rotation and dedicated server data-encryption certificate delivery: not implemented.
- NATS local service and optional Master mTLS health probe: implemented. Agent-to-NATS transport, business messaging, external broker placement, clustered brokers and scale qualification remain not implemented; these are now approved implementation work under DEC-053.
- Linux systemd service: initial implementation exists. Windows service and macOS launchd: not implemented.


---

## 18. Deployment topology and database boundary

**Owner-approved architecture (DEC-087):** Master, SQL database and NATS are independent deployment components. They may all run on one host, each run on a separate host, or use any supported combination. There are no fixed small-department or enterprise product architectures; operators choose placement to match the environment.

- **Master:** Go application, Console, API, Setup/Maintenance integration, enrollment, orchestration and management services. It connects to configured SQL and NATS endpoints; it must not assume either service is on localhost.
- **SQL database:** authoritative application state, including device records, inventory references, policy/configuration state, instruction lifecycle, results and audit records. The current implementation uses embedded SQLite on local persistent storage with one active Master owning the file. Do not share a SQLite database file over a network or between Masters. A remote SQL topology requires a supported client/server SQL engine, database adapter, protected connection credentials, backup/restore and failure recovery. No replacement engine is selected or implemented; do not silently substitute PostgreSQL.
- **NATS:** persistent Agent connection and message-switch tier. One node is valid for a single-node deployment; multiple nodes/clusters are an optional scale/availability topology. Master-to-NATS and broker-to-broker links use native NATS/TLS. Agents connect outbound over WSS/TLS on TCP 443.
- **External load balancer:** optional. Where a shared public IP/port is used for console/API and Agent WSS, an L4 SNI-aware load balancer can route TLS connections by SNI. For the NATS path it passes TLS through unchanged and distributes new connections across healthy NATS nodes. It must not terminate or re-originate Agent TLS. A single NATS node does not require a load balancer.
- **Agent broker identity:** the SNI DNS name selects the route only. It is not a broker certificate identity check. The Agent validates the provisioned NATS trust chain, validity, ServerAuth EKU and exact SPIFFE URI. A multi-node pool requires an explicit set of permitted node identities (or a separately approved cluster identity model); no wildcard SPIFFE matching.
- **Current support boundary:** current Setup installs Master + embedded SQLite on the connected Debian 13 host and can optionally install one local NATS service. Remote Master/SQL/NATS endpoints, external SQL, multi-node NATS clustering, load-balancer provisioning, and arbitrary role placement are not yet implemented or qualified. The target architecture must support them without changing Agent protocol or creating separate product editions.

Multiple active Masters, database HA/replication, multi-region operation and cross-cluster NATS gateways are separate design and qualification items. No endpoint capacity or availability claim is made.

## 19. Installer and deployment profile

The approved architecture allows Master, SQL and NATS to be co-located on one server, deployed on three separate servers, or placed in any supported combination. Setup must eventually allow the operator to select each component's placement and configure its endpoint, identity/trust material, health checks, upgrade order, rollback, backup/restore and recovery lifecycle. The same product and Agent protocol apply to every topology.

**Current implementation:** Setup installs Master + embedded SQLite on the connected Debian 13 host and can optionally install one local NATS node. It does not yet support remote SQL, remote NATS, clustered NATS, an external load balancer or arbitrary role placement. Do not present an incomplete role as available in Setup.

The current SQL engine is embedded SQLite and its file must remain on local persistent storage. A remote SQL deployment requires a supported client/server SQL engine and a reviewed data-access adapter; no replacement engine has been selected. Do not silently introduce PostgreSQL or put the SQLite file on a network share.

The external SNI-aware L4 load balancer is optional deployment infrastructure. Where used, it provides a stable public Agent-facing NATS hostname and routes new TLS connections to healthy NATS nodes by SNI. The NATS route uses TLS passthrough, so each Agent verifies the actual backend broker certificate and presents its device certificate directly to NATS.

The installer changes Euryphos components only. Normal upgrades preserve protected configuration, customer certificates, accounts, device identity, inventory and audit data. Destructive purge requires a separate explicit operation and confirmation.

Setup is launched on the workstation, serves a temporary loopback UI and manages the target over verified SSH. Existing deployments are paired using the single-use handoff code issued from Maintenance. Platform support beyond Debian 13 requires its own adapter and real-host qualification.

## 20. Setup, Maintenance and Console responsibilities

- **Setup:** initial installation, supported repair and deployment-level upgrades. It is launched locally for a selected operation and then exits.
- **Server Maintenance:** ongoing accounts, certificate status, server settings, health, database operations, deployment status and audit.
- **Main Console:** endpoint inventory, groups, jobs and fleet operations.

First-administrator creation is limited to initial Setup while the account store is empty. Ongoing account administration and password recovery use Maintenance or the host-level recovery command. Routine certificate replacement belongs in Maintenance; trust-topology changes belong in a reviewed Setup operation.

Current implementations and limitations:
- Maintenance includes Accounts, SQLite health/backup/restore, validated settings, deployment status, audit and read-only certificate inventories.
- Setup supports clean Debian 13 installation and the approved single-node existing-deployment update path.
- Arbitrary component placement, remote SQL, remote NATS, clustered NATS, optional external load-balancer configuration, component addition/removal and coordinated multi-node updates are not implemented. Keep each option unavailable in Setup until its full lifecycle is implemented and qualified.

## 21. Documentation sources and delivery rules

- README.md: public product overview and the short Server installation entry point.
- PRODUCT_MANUAL.md: operator-facing guide to the Console, Maintenance, Setup, Agent deployment boundaries and current feature limitations.
- SYSTEM_LIFECYCLE_FLOWS.md: component-by-component runtime and operational flow diagrams; it is not an end-to-end operator journey.
- CERTIFICATE_RENEWAL_FLOW.md: separate certificate issuance, renewal, activation and recovery flows.
- IMPLEMENTATION_BACKLOG.md: remaining work, dependencies and acceptance criteria.
- OWNER_WORKING_AGREEMENT.md: decision and delivery rules.
- This handoff: source map, implementation facts, API behavior, validation history and continuation context.

Keep milestones focused. Update the backlog with open work, this handoff with verified implementation/evidence, and the README when public product status changes.

## 22. Master-held deployment manifest and remote updater foundation

### Authoritative manifest

The Master is the sole authoritative location for the deployment layout. A workstation must not need a separate cluster configuration file to discover node roles and addresses for an update.

- Default manifest path: `/var/lib/euryphos/deployment/manifest.json`.
- Installer creates a version-1 manifest on first install. The initial profile is deliberately named `single-node-sqlite`: it reflects the current implementation (Master + embedded SQLite), not the future Master + NATS profile.
- Initial node identity is stable across upgrades. The record includes hostname/FQDN, observed addresses, platform family/version/architecture, roles, component state/version and management connection metadata.
- The default management transport is SSH on TCP 22, using the operator workstation's SSH agent/configuration and sudo elevation. The manifest stores host/port/method metadata only; it must never contain SSH passwords, private keys, Master account passwords, session cookies or reusable bearer secrets.
- File ownership is the `euryphos` service account and permissions are 0600. The parent deployment directory is private to that account.
- On upgrade, the installer validates the existing manifest, stages a replacement next to it, updates the Master version/observation timestamp, preserves the existing node list and custom connection/topology fields, and atomically publishes the new file only after service health checks pass. Invalid/symlinked manifests are not overwritten.

The server has a new authenticated read-only endpoint: `GET /api/v1/deployment/manifest`. It reads the Master-held file, validates schema version, node identity uniqueness and Master membership, rejects linked/non-regular or group/world-readable files, applies `Cache-Control: no-store`, and returns the manifest only to an authenticated administrator. The path is fixed in the current installer/server contract so the local installer and API cannot silently disagree about the authoritative file location.

### Remote updater client

New client: `scripts/cluster-update.sh`.

- Runs from an administrator workstation rather than requiring a display or terminal session on every target server. It requires Bash, curl, jq and OpenSSH; WSL and macOS environments can use their installed command-line tools.
- Connects to the Master through HTTPS, authenticates using the current Euryphos administrator login API, retrieves the manifest and creates a plan. `--plan-only` performs discovery without changing a host.
- Requires one explicit typed approval before update execution. The remote installer receives the approved-operation flag so it does not request duplicate maintenance/activation approval; a remote sudo password prompt, when required by the host, is still an authentication challenge.
- Downloads the installer script pinned to a resolved Git commit and validates its Bash syntax. `--source-build` passes that same commit SHA into the target installer, avoiding a moving-branch mismatch; without it, the target installs a published release (optionally selected by `--version TAG`).
- Requires strict SSH host-key checking. It uses the operator's existing OpenSSH config/agent; the remote target's SSH user, SSH certificate/key, proxy jump and supported GSSAPI/Kerberos behavior are configured on the workstation, not stored in the manifest.
- The manifest's privilege setting is currently limited to `sudo` or `none`. The remote installer performs its own preflight, maintenance approvals, backup, release verification, service-health check and rollback logic.
- Login cookies are stored in a private temporary directory, the password is not written to disk or placed in a child process command-line argument, logout is attempted on exit, and temporary files are removed.
- The updater currently accepts exactly one installed Master component. It refuses multiple Master nodes (HA is not implemented), and refuses additional installed Euryphos server components whose updater does not exist. This prevents accidental partial upgrades.

### Authentication and remote administration boundary

There are separate identities and authorization steps:

1. **Operator → Master:** current remote CLI uses an Euryphos local administrator account over HTTPS. The current server does not yet integrate Active Directory or Microsoft Entra ID/OIDC/SAML. Those identity providers remain a separate future authentication feature for both remote Setup and Main Server UI access.
2. **Operator workstation → Linux host:** OpenSSH uses the operator's own configured host identity/agent/configuration. AD/Kerberos via GSSAPI can be configured by the customer's SSH environment; Entra ID SSH integration is provider/environment-specific and is not claimed as built in.
3. **Privileged operation on host:** the connected account must be root or have the manifest-approved sudo capability. The updater does not transmit the Master password to the remote host and does not copy private keys or inject arbitrary remote shell commands from manifest fields.

The current first-install Setup UI is the workstation-local browser application documented in Section 23, not a web UI hosted by the Master. It uses SSH to bootstrap a blank target and does not require an HTTPS Master URL. Its later cluster-management operations will also be workstation-driven; the `cluster-update.sh` helper above is an interim HTTPS-based path for an already-running Master only.

### Current scope and next steps

Implemented foundation:
- Master-held manifest file and schema version 1.
- Installer creation on first install, version refresh/preservation on upgrades, atomic publication and path validation.
- Authenticated read-only manifest API.
- Remote CLI client for plan/approval and one Master-node update.

Not yet implemented:
- UI/Setup workflow to add/remove nodes, edit roles/addresses/ports/auth metadata, import/generate certificates and update the manifest safely.
- AD/Entra/OIDC authentication and role mapping for browser Setup and Maintenance.
- Component-specific NATS, external database and Windows remote execution/installers.
- Multi-node orchestration with dependency ordering, concurrency controls, persistent operation journals, per-node health verification, partial failure resume and cluster rollback.
- Multi-Master HA and rolling upgrades; the current application is single-Master and SQLite-only.

Do not broaden the remote updater to update a role until that component has a real installer/update path, compatible-version policy, backups, health checks and rollback tests. Current Basic profile code does not install NATS; the manifest accurately records only Master and embedded SQLite.


---

## 23. Workstation-driven Setup bootstrap (current implementation)

This section supersedes the earlier planned wording that described Setup as a web UI hosted by the Master. **Initial Setup runs on the administrator's workstation.** It can bootstrap a remote Debian server that has no Euryphos installation and no Euryphos HTTPS endpoint yet.

### Execution model

New Go application:
- `cmd/euryphos-setup/main.go`: local launcher, random loopback port, random local API token, browser launch and shutdown cleanup.
- `cmd/euryphos-setup/http.go`: local UI/API controller, APT/source preflight orchestration, immutable plan creation and digest-based single approval, pinned installer transfer, remote install, streamed logs and first-admin creation.
- `cmd/euryphos-setup/ssh.go`: SSH authentication, known-host verification, target preflight and remote system inspection.
- `cmd/euryphos-setup/ui.html`: browser-based wizard rendered on the workstation.
- `cmd/euryphos-setup/setup_test.go`: loopback/API, username and local known-host permissions tests.

Run from the repository root on the workstation (requires local Go toolchain for this development build):

```bash
go run ./cmd/euryphos-setup
```

It binds to `127.0.0.1:0`, prints the random local URL, and opens the default browser. Use `--no-browser` to suppress automatic browser launch. The local Setup UI uses loopback HTTPS with a short-lived in-memory certificate. Its API requires a random per-run header token.

### Initial remote connection

- Operator enters target hostname/IP, SSH port, SSH username and one of password, workstation private-key file or SSH agent authentication.
- SSH usernames accept UPN/down-level AD-style forms such as `user@domain` and `DOMAIN\\user` when the remote sshd/PAM policy is configured to authenticate them.
- GSSAPI/Kerberos and Microsoft Entra/Azure-specific SSH authentication are not integrated in this first build. Do not claim federation support based only on accepting a domain-qualified username.
- On unknown host key, Setup displays its SHA-256 fingerprint and requires the operator to verify it via the remote console or another trusted channel before trusting it. Accepted key is added to the workstation's `~/.ssh/known_hosts`; changed/mismatched existing keys fail closed.
- Inspects `/etc/os-release`, architecture, systemd, apt and root privilege. Current supported target is Debian 13, and the account must be root or have non-interactive sudo to root.
- Measures CPU using the visible cgroup quota where available, memory using the cgroup limit where exposed (otherwise labels it as visible system memory), and total/free capacity on the `/var/lib` filesystem. It surfaces the same CPU, RAM and disk baselines used by the installer; undersized resources warn but do not automatically block a small test deployment.
- P1.6.5.1 changes clean-install preflight to check TCP 443 for the mandatory HTTPS ingress.
- Tests outbound access to GitHub and distinguishes verified HTTPS from TCP-only reachability. When target `curl` is available, plan generation and approval request the exact GitHub tarball URL for the pinned source commit. If `curl` is absent, the preflight can only report TCP-only reachability; the actual installer later downloads the archive after installing `curl`. No TCP 443 path blocks installation.
- APT repository preflight is deferred until plan generation. It runs `apt-get update` against the configured Debian source lists using private temporary `Dir::State::lists` and `Dir::Cache` paths, verifies signed repository indexes, disables APT update hooks, and deletes the temporary state afterward. It does not modify system package lists or install packages. Failure blocks plan generation.
- Server-side plan generation and approval both repeat the hard checks. Resource shortfalls remain warnings; occupied service ports, unreachable GitHub source and failed APT index/signature checks are blockers.
- Requires the remote SSH service to already be installed, enabled and reachable. A server with no SSH daemon/reachable management channel cannot be bootstrapped over the network; use the hosting console to enable SSH first.
- Checks for an existing Euryphos binary at `/opt/euryphos/current/euryphos-server` and refuses to treat an existing deployment as a clean first install.

No Master URL, service HTTPS certificate or remote Setup port is used during this bootstrap. The workstation's SSH connection is the initial secure channel.

### Deployment plan and explicit approval

The Layout screen's **Check package mirrors and generate plan** action invokes the local `POST /api/plan` endpoint. The controller then:
1. Resolves the current GitHub `main` commit and downloads `scripts/install.sh` from that exact commit to the workstation.
2. Verifies the target can reach the API tarball endpoint for that exact source commit when `curl` is available; otherwise it records the TCP-only fallback status rather than claiming an HTTPS verification.
3. Runs the isolated Debian APT mirror/index/signature check described above.
4. Captures the current target facts and the exact Basic-profile actions.
5. Creates a 128-bit random plan ID, a SHA-256 digest over the plan metadata/actions/target/source/checksum, and a 15-minute expiry. The exact installer bytes and target SSH connection are held in memory for this Setup process.

The Review screen displays the plan ID/digest, target, profile, source commit, installer SHA-256, timestamps and action list. The **Approve this plan and install** request must present the matching plan ID and digest. Before accepting, the controller verifies plan expiry/integrity and installer bytes, then rechecks target ports, the exact source archive and APT mirrors. It executes the same in-memory installer bytes that were reviewed; it does not resolve `main` again or download a different installer during approval. Approval consumes the plan once. Reconnecting to another target invalidates the plan.

The approved plan's metadata and execution-step outcomes are now persisted in the workstation's private Setup operation journal (Section 26). The exact installer bytes and active SSH credentials remain in memory; the journal does not enable automatic resumption. A Setup-process exit marks unfinished work as interrupted and requiring remote inspection. Per-node operation records, manifest-driven existing-deployment planning, safe resume and rollback remain part of P1.5. Debian package versions are not snapshot-pinned by this plan: the check verifies configured APT index/signature access, while the installer refreshes the live indexes and installs the versions then offered by those repositories.

### Current executable profile and installation

The only executable Setup profile is **Master + embedded SQLite on the connected Debian 13 host**, with an optional co-located NATS service. External SQL backends, multiple Masters and multi-node/remote-role deployment are unavailable.

After the operator approves the reviewed plan, the workstation controller:
1. Transfers the exact installer bytes held by the plan over the authenticated SSH session to a uniquely scoped temporary file.
2. Runs those bytes on the target with `EURYPHOS_SOURCE_BUILD=1` and the reviewed `EURYPHOS_SOURCE_SHA`, as root or with `sudo -n`.
3. Collects remote output. The installer and workstation Setup verify `/api/health` and `/login` over CA-verified HTTPS.
4. Uses the installer's existing local manifest creation path. Master manifest default remains `/var/lib/euryphos/deployment/manifest.json`.

The local controller requires workstation and remote host connectivity to GitHub and Debian package repositories for this source-build workflow. A packaged signed workstation binary and offline artifact bundle are future release work.

### First primary administrator creation

The Main Server-hosted `GET /setup` page and `/assets/setup.js` route have been removed. After health verification, workstation Setup creates the first administrator through the Master loopback bootstrap endpoint over SSH. The request body is streamed to remote `curl` stdin; the password is not placed in the command, manifest or remote config. **DEC-052 correction on main:** first-administrator bootstrap now uses CA-verified HTTPS over the authenticated SSH channel. All Server CI checks passed in [run 47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868); Debian 13 qualification remains.

The server-side `POST /api/v1/auth/setup` endpoint now rejects non-loopback source addresses. It still checks that no administrator exists and uses the existing password validation/hash/audit behavior. Login UI for an uninitialized server explains that initial Setup must be run from the workstation.

Ongoing account creation, role/enablement changes and administrator-driven password resets are provided under Main Server → Maintenance → Accounts. The login page directs a locked-out primary administrator to the root installer `reset-password` path; signed-in administrators can change their own passwords in Maintenance. Database maintenance/backup/restore, validated operational settings, read-only deployment status and Maintenance audit filtering are available for the current SQLite Master.

### TLS/certificates and limitations

- No HTTPS Master URL is needed to bootstrap a blank target. SSH encrypts the workstation-to-host connection before Euryphos is present.
- **Current main:** mandatory HTTPS-only browser/API ingress and all five Setup HTTPS paths are implemented. All Server CI checks passed in [run 47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868). PR #51 was closed as superseded after its source changes were transplanted into main; Debian 13 target qualification remains required.
- Customer certificate import and Euryphos two-tier CA provisioning for the Master browser identity, plus typed internal-service CSR/import/issuance workflows, are implemented. Certificate inventory/expiry monitoring in Maintenance, leaf replacement/rotation/revocation, Agent mTLS production qualification and secure enrollment remain open. Optional local NATS runtime and Master mTLS health probing are implemented; remote broker trust/placement is not.
- Custom topology layout, node addition/removal, remote SQL backend, dedicated remote NATS placement/clustering, multi-Master, Windows remoting and coordinated multi-node upgrades remain unimplemented.
- Existing-cluster Setup now supports the bounded single-node Debian 13 + embedded SQLite upgrade lifecycle through a separate approved workflow; it still refuses to route an existing deployment through the clean-install path. Unsupported repair, arbitrary reconfiguration, component placement, node/topology changes and multi-node actions remain blocked.
- `scripts/cluster-update.sh` is an interim CLI helper for an already-running single Master. It retrieves the manifest using the Master HTTPS API, so it requires a valid, workstation-trusted HTTPS certificate. It is not the clean-install bootstrap path, and it is not a multi-node updater.

### Current validation and remaining P1.5 gates

The Basic single-node P1.2 installation path remains implemented: measured CPU/RAM/disk, required-port and GitHub facts; isolated APT repository preflight; SHA-256-bound plan/review; one-time approval; execution of the pinned installer bytes; health verification; and first-primary-admin bootstrap. The existing-deployment P1.5 path now adds the saved-review/typed-approval workflow, signed release verification, protected staging, inactive publication, final recovery snapshot/off-host verification, one-shot activation, compensating rollback, terminal receipt journaling, read-only interruption inspection and typed journal-only reconciliation.

Full CI for the activation/reconciliation implementation passed at commit `8ebf2f4362d0a4d48d42008d4cf65e4590cd3a77` ([run 46550629857](https://github.com/gitarman94/Euryphos/actions/runs/46550629857)). It runs `go test ./...`, `go vet ./...`, embedded Bash syntax and approval-order guards, Linux release packaging/provenance checks, server/Setup builds and Windows/macOS Setup cross-compilation.

Remaining gates:
1. **Real signed release:** no production Euryphos tag or GitHub Release exists. Create one only after explicit owner approval, then verify both architecture assets, `SHA256SUMS` and SLSA attestations.
2. **Real Debian 13 qualification:** run on disposable amd64 and arm64 systemd/SQLite hosts. Inject stop/start, link switch, unit replacement, daemon-reload, API/UI health, database restore, SSH loss, Setup termination and disk-full failures. Verify exact original service state and data recovery. CI tests do not replace this drill.
3. **Maintenance-to-Setup pairing:** implemented as a five-minute single-use code, hash-only SQLite storage, loopback-only redemption via the verified SSH channel, deployment identity matching and audit. The operator starts Setup locally; remote arbitrary process execution and reusable credentials remain prohibited.
4. **P1.5.5 multi-node lifecycle:** keep Custom/multi-node, node addition/removal, distributed upgrades, multi-Master, dedicated remote NATS placement/clustering and external SQL backend disabled until P2/P3 service identity/internal mTLS, messaging, database abstraction, component installers, remote authorization, dependency ordering, health and rollback contracts are implemented and qualified. This does not disable the implemented optional local NATS broker.

No live deployment was modified and no production release was created during this implementation work.



## 24. Main Server Maintenance — account administration increment

The always-running Main Server now exposes a separate **Maintenance** area in its sidebar. Fleet navigation contains Overview, Devices, Groups and Jobs. Server Maintenance contains the Maintenance landing page and the audit-log view.

### Implemented account workflow

- Route: `#maintenance/accounts`, linked from the Maintenance landing page.
- Lists local administrator and enrollment-only accounts, account state, primary-account status and last sign-in.
- Creates new administrator or enrollment-only accounts using the existing salted Argon2id password policy (minimum 15 characters).
- Changes non-primary account roles between `admin` and `enroller`.
- Enables or disables accounts. Disabled accounts cannot authenticate or enroll; enablement restores access according to the account's current role.
- Resets another account's password. Password values remain request data and are stored only as one-way verifiers.
- The primary administrator cannot be disabled or demoted. Active administrator count is checked before demoting an active administrator.
- Role changes, password resets and disablement revoke all active sessions belonging to the target. Account creation, role changes, enablement, disablement and password resets are audited.
- API routes remain behind the existing administrator session and CSRF middleware: `GET/POST /api/v1/users`, `PUT /api/v1/users/{id}`, and `POST /api/v1/users/{id}/password|disable|enable`.

### Deliberate limitations

The P1.4 Maintenance work is implemented for the existing Master + SQLite deployment profile: account lifecycle and password recovery, authenticated self-service password change, SQLite health/integrity/optimization, operator-triggered verified backup, host-installer restore with rollback and service health verification, the live device-presence/job-staleness settings, read-only deployment manifest/status, and filtered Maintenance audit. The browser does not attempt to restore its own database while the server is running.

Dependency-gated items are still open: certificate issuance/renewal/replacement/rotation/revocation, CA root/intermediate rotation and recovery, Agent mTLS production qualification, remote NATS placement and Maintenance controls for privileged systemd start/stop/restart (requires a constrained host helper and service allowlist), plus unsupported repair/reinstall/reconfigure, node and multi-node lifecycle actions. The optional local NATS runtime and Master mTLS health probe are implemented.

Tests cover account lifecycle, password-reset/session invalidation, self-service password-change CSRF/current-password/policy/audit behavior, database status/check/optimize/backup/download, offline restore and pre-restore snapshot, scoped audit filtering, and Maintenance UI module/recovery links. Check the latest CI run before treating this implementation as validated.

## 25. Main Server Maintenance — SQLite, settings and deployment increment

### Database status and maintenance APIs

The current Master uses a local SQLite file. The authenticated Maintenance endpoints are:
- `GET /api/v1/maintenance/database`: connection state, journal mode, page/free-page/page-size counts, database/WAL/SHM file sizes, busy timeout and key row counts.
- `POST /api/v1/maintenance/database/check`: `quick` invokes `PRAGMA quick_check`; `full` invokes `PRAGMA integrity_check`. Both also run `PRAGMA foreign_key_check`; outcomes are audited.
- `POST /api/v1/maintenance/database/optimize`: `PRAGMA optimize` followed by a passive WAL checkpoint. It reports busy/log/checkpointed page counts and does not run an unbounded VACUUM.
- `GET/POST /api/v1/maintenance/database/backups`: list and create manual consistent database snapshots using `VACUUM INTO`.
- `GET /api/v1/maintenance/database/backups/{name}`: authenticated binary download with a fixed generated filename allowlist and no-store response.
- `DELETE /api/v1/maintenance/database/backups/{name}`: guarded manual cleanup for older service-created backups; requires off-host-copy operator attestation and exact filename confirmation.

The backup directory is `/var/lib/euryphos/backups`, owned by the service account with mode 0700; backup files use mode 0600. A created snapshot is opened read-only and checked for SQLite quick_check, zero foreign-key violations, the required Euryphos tables and at least one active administrator. It is SHA-256 hashed and the hash, size and generated filename are recorded in the creation audit event. The list/download endpoints reject symlinks, special files and arbitrary filenames.

Database checks, optimization, backup creation and backup cleanup are explicit operator actions; there is no scheduled database task or automatic backup purge. Manual cleanup has a fixed 90-day minimum age, can act only on ordinary server-created backup files owned by the running Euryphos service account with mode `0600`, and re-verifies each candidate's SQLite integrity before deletion. The deletion endpoint requires `off_host_copy_confirmed: true` plus the exact phrase `DELETE BACKUP <filename>`, and it writes a `database.backup.deleted` audit event with size, SHA-256, retention days, remaining verified count and the operator attestation. It always preserves the newest verified ordinary server backup and refuses a deletion unless at least three valid service-owned backups exist before deletion, leaving at least two afterward. Setup-created `root:euryphos` mode-`0640` snapshots and every `euryphos-pre-restore-*.sqlite` rollback snapshot are protected from this cleanup route. The operator attestation is audited but the server cannot independently inspect the off-host storage location. A failed audit transaction restores the original filename; if final unlink fails after the audited rename, the file remains hidden under a non-backup tombstone name and the API reports `cleanup_pending`. Scheduled retention purging, archive/offload and configurable retention policy remain separate P4 work. Keep another backup copy off-host; a backup stored on the same CT disk does not protect against loss of that storage.

### Database restore

Restore must never replace a live database underneath the running server. Maintenance shows the host command for each backup. Run `scripts/install.sh restore-database <backup-file-name>` from an interactive root terminal. The installer:
1. Requires a fixed generated backup name, an existing install and a restore-capable server binary.
2. Checks the selected SQLite file read-only (quick_check, required schema tables and at least one active administrator).
3. Displays the destructive impact and requires the operator to type `RESTORE EURYPHOS DATABASE`.
4. Stops the service if it was active and calls the root-only server `restore-database` command.
5. The server makes and verifies a pre-restore snapshot, stages the selected file in the database directory with the original ownership/mode, swaps the file, verifies it and records the restore event in the restored audit table.
6. The installer restarts a service that was active before restore and polls the local API health endpoint. If the probe fails, it stops the service, restores the verified pre-restore snapshot and restarts the original database.
7. If the service was inactive before restore, it remains inactive.

The `euryphos-pre-restore-*.sqlite` snapshot is retained after success for recovery. Test restore drills on a disposable deployment before using this operation as a production recovery procedure. The installer is the only supported web-adjacent restore workflow; there is no arbitrary SQL/file-path restore API.

### Backup retention and manual cleanup

The Maintenance UI lists each backup and shows a **Review deletion** action only for ordinary server-created backups that pass the initial metadata checks and are older than the fixed 90-day retention period. This is a manual action; there is no background deletion job or auto-purge.

The server's authoritative deletion check is stricter than the UI hint. It requires:
- The selected name to match the ordinary `euryphos-backup-...` generated-name pattern. `euryphos-pre-restore-...` files are never eligible.
- A non-symlink regular file owned by the current Euryphos service UID with exact mode `0600`. Setup-created `root:euryphos` mode-`0640` snapshots and externally owned files are excluded.
- A filename timestamp at least 90 days old.
- Successful SQLite `quick_check`, `foreign_key_check`, required-table and active-administrator verification for every candidate counted toward the retention floor.
- At least three verified service-owned ordinary backups before deletion. The newest verified ordinary server backup is never deleted; successful cleanup therefore leaves at least two verified local server backups.
- An authenticated administrator request with `off_host_copy_confirmed: true` and an exact `DELETE BACKUP <filename>` confirmation string.

The selected backup is re-verified and SHA-256 hashed immediately before the deletion is staged. The server renames the file to a non-listable tombstone name, records `database.backup.deleted` in the SQLite audit transaction with file size/hash, 90-day retention policy, remaining verified backup count and the operator's off-host attestation, then unlinks the tombstone. If the audit write/commit fails, it attempts to restore the original filename. If final unlink fails after the audited rename, the API reports `cleanup_pending: true` and the tombstone is no longer downloadable/listed as a backup.

The off-host flag is an operator attestation; Maintenance does not independently verify the remote storage system or physical location. The operator should download the backup first, store it separately, verify its SHA-256 and only then confirm cleanup. This route does not delete Setup-managed snapshots or pre-restore rollback copies. Scheduled cleanup and configurable retention remain P4 work.

### Settings, manifest and audit

- Maintenance → Settings lists the keys declared in `config.go`, but only runtime-connected keys are editable. Currently `devices.online_grace_seconds` (15–3600 seconds; default 90) controls `Server.onlineGrace`, and `jobs.stale_after_seconds` (60–86400 seconds; default 180) controls the job alert stale cutoff. Changes pass typed/range validation, persist through `ConfigManager`, apply immediately under a server runtime-settings lock and are audited. `EURYPHOS_ONLINE_GRACE_SECONDS` and `EURYPHOS_JOB_STALE_SECONDS`, when set to non-default values in the service environment, override the database values and cause the corresponding UI control to be read-only. The installer omits these variables on new installs and, on upgrades, removes only the legacy default-valued entries (90 and 180) so these controls become available; non-default operator overrides are preserved. Other persisted defaults (retention, scheduled SQLite maintenance intervals/batch size, agent check-in, job timeout and retry defaults) are labeled `planned`/read-only because their runtime consumers are not yet implemented; API update attempts return `setting_not_runtime_connected`. Bootstrap secrets and private keys are not exposed.
- Maintenance → Deployment reads `GET /api/v1/deployment/manifest` and shows deployment identity/profile and node platform/roles/component state. It is read-only.
- Audit filtering accepts `scope=maintenance` for authentication/user/server/database/deployment events and `scope=fleet` for device/job/group/inventory events. Omitting the scope retains combined historical review. Unknown scopes are rejected.
- The Main Server API health endpoint and SQLite status provide current process/database health. Systemd start/stop/restart controls are not exposed; those require a separately implemented constrained host helper and service allowlist.
- The workstation Setup application runs locally on the administrator's workstation and is opened in a browser on loopback. It supports initial installation, read-only existing-deployment SSH manifest/live inspection, verified same-host/off-host recovery-copy fingerprinting, signed-release verification and a separate typed-approval record. Single-node existing-deployment mutation, compensating rollback, interruption inspection/reconciliation and the Maintenance-to-Setup handoff are implemented. Real-host product-update qualification and multi-node orchestration remain outstanding.



---

## 26. P1.5 — Setup journal, review planning and approval-record foundation

**Implementation date:** 2026-11-30  
**Scope delivered:** (1) durable local journal for Basic initial installation, (2) read-only inspection of an existing Master-held manifest over verified SSH, (3) SHA-256-bound Master upgrade/repair review plans and live preflight, (4) protected same-host SQLite recovery snapshots and workstation-side off-host file fingerprinting, (5) schema-v4 review and approval-bound operation records, (6) exact-tag Linux archive and `SHA256SUMS` verification against separate GitHub SLSA attestations, (7) protected Setup API/UI for saved-review-bound operation creation and explicit typed approval, (8) a fresh five-minute read-only execution preflight, (9) private root-owned archive staging with durable receipt and interrupted-transfer inspection, (10) bounded four-file offline payload extraction with individual hashes and restart inspection, (11) atomic publication into the installer-compatible inactive versioned release directory with a separate read-only inspector, and (12) a protected read-only activation baseline capture binding the previous release, systemd/unit/configuration state and SQLite/WAL identity to the approved operation. The current release link, service, configuration and SQLite database have not been changed. Actual activation, final stopped-service rollback snapshot and rollback remain incomplete.

### Source files

- `cmd/euryphos-setup/journal.go`: version-4 journal document, v1/v2/v3 migration, initial-install and distinct `existing_review`/`existing_operation` models, backup/release-evidence/approval metadata, validation, bounded retention, atomic persistence and interrupted-operation classification.
- `cmd/euryphos-setup/journal_test.go`: persistence/permission tests, restart interruption tests, v1/v2/v3 migration, existing-review persistence, bounded review retention, interrupted backup/re-verification and stale off-host-confirmation clearing tests.
- `cmd/euryphos-setup/existing_operation.go`: a separate approval-bound operation model; 15-minute review/provenance freshness and approval windows; exact target/host-key, manifest/live-state, same-host/off-host backup, release asset/`SHA256SUMS` and signer-identity bindings; Debian `x86_64`/`aarch64` to release `amd64`/`arm64` normalization; atomic creation from an exact saved review ID/digest; typed approval bound to the initiating SSH account; blocked execution and restart inspection rules. This file validates/persists the evidence contract; cryptographic verification is performed separately by `release_verifier.go`.
- `cmd/euryphos-setup/existing_operation_test.go`: tests for saved-review atomicity, one-operation-per-review, review/approval expiry, attestation identity/checksum binding, principal/typed approval, architecture normalization and restart interruption.
- `cmd/euryphos-setup/existing_backup.go`, `existing_backup_http.go`, `existing_backup_offhost.go` and `existing_backup_test.go`: deterministic backup identity, fixed read-only SQLite online-backup script, strict remote-result parsing, local-token-protected backup and off-host fingerprint-verification endpoints, streamed selected-file hashing without saving bytes, headroom calculation, same-host snapshot verification and command/endpoint regression tests.
- `cmd/euryphos-setup/ssh.go` and `ssh_test.go`: capture the SSH host-key fingerprint only after known_hosts verification; first-use explicit approval is verified again on the subsequent connection before the fingerprint is recorded.
- `cmd/euryphos-setup/manifest.go` and `manifest_test.go`: fixed-path SSH manifest retrieval, ownership/permission/size checks, schema/node-identity validation and duplicate role/component rejection tests.
- `cmd/euryphos-setup/existing_plan.go` and `existing_plan_test.go`: Master upgrade/repair assessment models, topology classification, manifest SHA-256 fingerprinting, impact/required-check descriptions, plan SHA-256 digest and tests for supported/unsupported profiles, target mismatch, backend-specific check requirements, live-preflight blockers and digest binding.
- `cmd/euryphos-setup/live_inspection.go` and `live_inspection_test.go`: fixed read-only remote inspection script, bounded SSH output/timeout, systemd/release/process/storage/health/SQLite facts, result parsing, status classification and regression tests for backend gating, malformed data, path validation and command non-mutation.
- `cmd/euryphos-setup/http.go`: initial-install plan/approval/execution and first-admin paths update journal state; manifest-derived plan generation always re-reads the manifest and live preflight over the verified SSH session.
- `cmd/euryphos-setup/existing_backup_http.go`: local-token-protected recovery-backup endpoint; it requires a recent journaled review and revalidates target, host key, manifest, release, database health and free space before invoking the fixed remote backup operation.
- `cmd/euryphos-setup/release_verifier.go` and `release_verifier_test.go`: fetch the canonical GitHub repository/release/tag identity, dereference annotated tags to the exact source commit, download bounded architecture-specific release assets and `SHA256SUMS`, verify the selected archive's unique checksum entry, and run strict GitHub CLI attestation verification separately for both subjects. The verifier requires GitHub CLI >=2.63.0 and validates the repository ID, exact source ref/digest, signer workflow, OIDC issuer, certificate SAN/owner/repository, verified timestamps, SLSA predicate/build type, workflow metadata, hosted runner, builder ID and exact filename/SHA-256 subjects. Downloads are private and temporary; only verification hashes/metadata enter the journal. Tests cover valid evidence, digest mismatch, missing GitHub CLI, malformed checksum entries and strict verifier arguments.
- `cmd/euryphos-setup/existing_operation_http.go`: protected loopback/local-token endpoints for release verification and operation creation, plus explicit typed approval. They require the exact saved review ID/digest and same active SSH target/host-key identity; re-read and compare the Master manifest and live release/SQLite identity; require passing integrity/storage-headroom checks; and bind the operation to the initiating SSH account. Approval changes the local journal only and does not execute remote work.
- `cmd/euryphos-setup/existing_operation_preflight.go` and `existing_operation_preflight_test.go`: read-only approved-operation preflight. It rechecks the active target/host key/principal/platform, manifest fingerprint, live service/release/process/SQLite identity, database health and storage headroom; verifies the actual same-host snapshot's private directory, owner/mode/link count, size, SHA-256, SQLite integrity/schema/admin invariants; streams the re-selected off-host file without persisting its bytes; and re-runs exact-tag release/attestation verification. It records a SHA-256-bound preflight timestamp with a five-minute freshness rule. Tests cover stream/hash matching and mismatch, signer/artifact identity, digest binding, non-mutating remote command content, preflight expiry and interruption invalidation.

- `cmd/euryphos-setup/existing_operation_stage.go`, `existing_operation_stage_test.go`, `existing_operation_stage_http.go` and `existing_operation_stage_inspect_http.go`: retain and rehash the exact verifier-approved archive; stream it to a private root-owned operation-specific staging directory; verify exact size/hash and bounded archive contents; fsync and persist the stage/preflight receipt; and inspect staged/missing/partial/conflicting/unrecorded states without automatic retry or cleanup.
- `cmd/euryphos-setup/existing_operation_payload.go`, `existing_operation_payload_test.go`, `existing_operation_payload_http.go` and `existing_operation_payload_inspect_http.go`: reverify the staged archive, reject links/special tar entries and oversized expanded files before extraction, extract only the four allowlisted release files into a private non-live payload directory, normalize root ownership/modes, record a four-file size/SHA-256 manifest and original preflight-bound receipt, and provide read-only restart inspection.
- `cmd/euryphos-setup/existing_operation_publish.go`, `existing_operation_publish_test.go`, `existing_operation_publish_http.go` and `existing_operation_publish_inspect_http.go`: copy the exact four-file payload into the installer's `/opt/euryphos/releases/<sanitized-version>-<archive-sha-prefix>` layout, verify owner/modes/hashes, fsync and atomically publish the new inactive directory. The publisher only reads the existing `/opt/euryphos/current` symlink; a separate read-only inspector verifies publication. No service, configuration, SQLite or current-link mutation occurs.
- `cmd/euryphos-setup/remote_script_syntax_test.go`: runs `bash -n` over embedded backup, stage, payload, publication and inspection scripts when Bash is available.


- `cmd/euryphos-setup/existing_operation_activation.go`, `existing_operation_activation_test.go`, `existing_operation_activation_http.go`: read-only activation-state capture. The fixed SSH script verifies the current release symlink and previous binary, exact four-file release layout, systemd unit owner/mode/command, environment-file checksum and database path, live SQLite/WAL/SHM hashes and integrity checks, schema version, and stable systemd active/enabled/PID state. The workstation parser and journal bind the baseline to the exact published inactive release and a fresh preflight hash/time. No service stop/start, symlink change, config change or DB write is performed.

- `cmd/euryphos-setup/main.go`: registers manifest/plan/backup/off-host copy-verification, signed-release operation creation, explicit approval, fresh preflight, private archive staging, payload preparation, inactive release publication and all read-only inspection endpoints; HTTP request windows are bounded for streamed recovery-file and release work.
- `cmd/euryphos-setup/ui.html`: displays operation history, manifest/live review, recovery verification, exact release provenance, typed approval, fresh preflight, archive staging, payload preparation and inactive release publication. Separate read-only inspectors cover staged archives, prepared payloads and published inactive release directories. Each preparation step requires the approved off-host recovery file to be reselected; no activation control is exposed.
- `scripts/package-release.sh`: creates reproducible Linux amd64/arm64 server archives with the exact tag in `VERSION`, required service/license files, validated archive contents and a generated/verified `SHA256SUMS` manifest; output is published from a staging directory only after both architectures pass.
- `.github/workflows/release.yml`: on a pushed `v*` tag, tests/vets the tagged source, builds both Linux packages, generates signed SLSA provenance attestations for both archives and `SHA256SUMS`, and publishes the assets as a GitHub Release. `actions/attest@v4.2.2` is pinned to commit `1e69f48acb82d1966a394da916b4c1698aa569d6`. Hyphenated prerelease tags are marked as prereleases.
- `scripts/install.sh`: on normal release installs/upgrades, installs GitHub CLI from the official signed Debian repository after validating the repository keyring against GitHub CLI's published SHA-256. It requires `gh attestation verify` to validate both the downloaded archive and `SHA256SUMS` against this repository's exact `.github/workflows/release.yml`, the SLSA provenance predicate, GitHub Actions OIDC issuer, hosted-runner identity and exact release tag before archive extraction. Source-build/test mode skips this release-only gate.
- `.github/workflows/go.yml`: builds the package set with a CI-only non-published version, checks the pinned provenance workflow configuration, and asserts both attestation verifications occur before tar extraction.

### Local storage and protection

The journal is stored on the administrator workstation under:

```
<OS application-config directory>/Euryphos/Setup/operations.json
```

The path is resolved using Go's `os.UserConfigDir()`; the exact parent is platform-dependent. The Euryphos and Setup directories are created with mode 0700, and the journal file is protected with mode 0600 where the operating system supports POSIX permissions. Updates are written to a private temporary file, synced, and atomically renamed into place. The directory is synced after publication where supported.

The format is version 4, with automatic compatible migration from versions 1, 2 and 3. It has a 512 KiB size ceiling, keeps at most 40 operations, and bounds per-operation events and step/action detail. The store rejects symlink/special-file journal paths, unsupported schema versions, duplicate operation IDs, malformed integrity metadata, oversized records and trailing JSON data. When a v1 journal is read, legacy records are classified as `initial_install`; v2 review records are preserved and receive the off-host verification step when their backup is refreshed; v3 review records are preserved unchanged. The migrated v4 document is atomically persisted. When the store cannot be opened safely, Setup reports the journal error and refuses to issue a new initial-install plan, accept approval or return an existing-deployment review that it cannot persist. When the 40-operation bound is reached, an older read-only `reviewed` entry is evicted before a completed initial-install entry; nonterminal operations are not silently discarded.

### Read-only existing-deployment manifest inspection

When SSH preflight detects an existing installation, Setup reads the fixed `/var/lib/euryphos/deployment/manifest.json` path over verified SSH. The path and remote command are constants.

Before returning the file, the remote command verifies the Euryphos deployment directories and manifest are not symlinks, the manifest is a regular file owned by `euryphos`, its mode is exactly `0600`, and its size is between 1 byte and 1 MiB. The read is capped at 1 MiB plus one byte to detect a concurrent size change. The workstation verifies the reported metadata/byte count, parses schema version 1, checks deployment and Master IDs, bounds collection sizes, rejects duplicate node IDs and requires the declared Master node to exist. The UI renders hostname/FQDN, addresses, platform, roles and component state/version using text-only DOM assignment. An invalid/inaccessible manifest fails closed; no upgrade or repair controls are enabled.

### Manifest-derived Master upgrade/repair review plans

After inspecting an existing deployment, the operator can select **Master upgrade readiness** or **Master repair readiness** and request a new review. The endpoint re-reads the fixed Master manifest over the current verified SSH connection for every request; it does not rely on a stale manifest object held by the browser. The operation field is allowlisted to `master_upgrade` or `master_repair`. No generic command, shell string, component name or arbitrary target path is accepted.

Each plan contains a random plan ID, generation time, SHA-256 digest, SSH target summary including the verified host-key fingerprint, deployment identity/profile/schema, a SHA-256 fingerprint of the validated manifest, sorted node summary, findings, potential operational impact, unsupported-topology reasons and numbered required pre-change checks. The digest binds the target and host-key fingerprint, operation, manifest fingerprint, manifest-derived node/component data, live inspection, findings, impact and required checks. It is a review fingerprint, not an authorization token and not an approval.

The planner recognizes only the current `single-node-sqlite` profile with one Debian 13 Master node, the `master` and `database` roles, an installed Master component and active embedded SQLite. It reports explicit blockers for a different profile, multiple nodes, unsupported roles/components/platforms, missing component records or non-embedded/non-SQLite database placement. It reports a warning if the connected SSH hostname/IP does not match the Master hostname, FQDN, management host or recorded addresses. Manifest validation also rejects duplicate role and component records. Unsupported layouts remain visible as read-only reports; they do not cause an installer or remote command to run.

The review includes possible service/API/console interruption, database/data-preservation concerns and the checks a future implementation must complete: verified recovery backup, pinned/checksummed artifacts, schema/version compatibility, explicit approval, post-change validation and a tested rollback path. Required checks remain marked `required`; capturing a live fact does not satisfy backup, target-artifact, compatibility, approval, post-change or recovery requirements.

### Read-only live existing-deployment preflight

For each new review, the Setup endpoint first re-reads and validates the Master manifest, then runs a fixed inspection script through the same host-key-verified SSH connection. It does not reuse a browser-supplied or previously displayed manifest. The script accepts only a backend mode derived from the validated manifest; it does not accept an arbitrary command, database path or shell fragment from the browser.

The inspection is bounded to a 60-second remote command and a 16 KiB stdout/stderr limit. It reports:
- systemd `euryphos.service` load/active/substate, enabled state and MainPID;
- the active `/opt/euryphos/current` release target, its `VERSION`, executable presence and SHA-256;
- the running process executable path from `/proc/<MainPID>/exe`, compared with the active release executable;
- total/free bytes and used percent on the filesystems containing `/var/lib/euryphos` and `/opt/euryphos`;
- the local Master health endpoint at `http://127.0.0.1:80/api/health` (historical main-branch HTTP path; PR #51 migrates it to verified HTTPS);
- SQLite `quick_check` and `foreign_key_check` using the SQLite CLI in read-only mode, but only when the validated manifest explicitly declares embedded SQLite. The measured database size includes a regular, non-symlink WAL file when present.

External or unsupported database backends are not probed with SQLite commands; the database result is `not_applicable`/unknown and is not described as healthy. Unavailable storage measurements, missing release metadata, health failures and unknown results remain distinct from passed checks. The parser validates release paths, version/checksum formats, database path confinement and numeric storage values. The command uses fixed paths and read-only operations; it does not stop/restart services, edit files, create backups or change the database. SQLite checks have a bounded 40-second timeout; the overall SSH operation is bounded separately.

The planner binds the entire live-inspection result and preflight blocker list into the SHA-256 review digest. An unverified active release, manifest/version mismatch, unresolved database integrity, unknown storage or insufficient room for the database/WAL snapshot plus at least 10% or 64 MiB of headroom blocks live readiness. A non-active service or failed Master health blocks an upgrade review; a repair review may still be displayed with warnings because the service being down can be the reason for repair. Neither review permits a change. No target release is selected or checked for compatibility yet.

The UI presents the findings via text-only DOM updates and has no approve, execute, restart, repair, resume or rollback button. This is deliberately a read-only assessment; no existing deployment is modified.

### Verified same-host SQLite recovery snapshot

A successful read-only review is eligible for a separate **Create verified same-host SQLite backup** action only when it is recent (at most 30 minutes old), the manifest/profile is the supported single-node Debian 13 + embedded SQLite profile, the live identity is complete, the SQLite checks passed and the current data filesystem has sufficient free space. The endpoint accepts only the saved review ID and plan digest; it does not accept a backup filename, database path or arbitrary shell command from the browser.

Before making a remote file, Setup revalidates all of the following over the same connected, host-key-verified SSH session:
- The current target hostname, SSH port/account and verified host-key fingerprint still match the journaled review.
- A fresh Master manifest has the same SHA-256 fingerprint and continues to declare embedded SQLite.
- A fresh live inspection has the same active release version, installed server executable SHA-256 and database path identity as the review.
- SQLite `quick_check` and `foreign_key_check` pass, the database and WAL are safe regular files, and the data filesystem has more free space than the combined database/WAL size plus the configured minimum margin (10% or 64 MiB, whichever is larger).

The fixed remote script uses `sqlite3 -readonly "$db_path" ".backup '$temporary'"`, which invokes SQLite's online backup facility with a read-only source connection. It does not stop/restart `euryphos.service`, write to the active database, change the release pointer or modify application configuration. It uses the pre-created protected `/var/lib/euryphos/backups` directory, refuses symlinked paths and unsafe database locations, applies a deterministic filename derived from the review generation time and random review ID, and never overwrites an existing file. If the deterministic file already exists, the script verifies and reuses it instead of replacing it.

The resulting file is owned by `root:euryphos` with mode `0640`. The server service account can read the file for the existing authenticated Maintenance → Database backup listing/download endpoint, but cannot alter the file contents. The host installer runs restore as root. The restore success path has a regression test using the same mode-0640 snapshot: the host restore function accepts it, preserves and verifies a pre-restore snapshot, validates restored data and records the restore audit event. Restore safety tests also prove malformed backups are rejected before the live database is changed, WAL symlinks are rejected before SQLite opens the live database, and an injected post-activation audit failure triggers compensating rollback to the original database. The read-only backup verifier opens completed snapshots using SQLite's immutable URI mode so verification itself does not create adjacent WAL/SHM files. The Maintenance backup list exposes only a potential cleanup candidate based on filename/owner/mode/age metadata; the DELETE route repeats ownership/path checks and fully verifies candidate integrity before enforcing the minimum-two and newest-backup protections. Setup snapshots (mode 0640) and pre-restore rollback files are intentionally excluded. Before Setup accepts the remote result, the backup script verifies:
- the backup is a non-empty regular file with the expected owner and mode;
- SQLite `quick_check` reports `ok` and `foreign_key_check` reports no violations;
- required `schema_migrations`, `users`, `devices` and `audit_log` tables exist;
- at least one active administrator exists and exactly one active primary administrator exists;
- the filename, byte size and SHA-256 checksum are valid and match the deterministic requested filename.

The workstation journal records only the backup filename, size, SHA-256 and bounded `recovery_backup` step state; it does not copy the database bytes or persist any secret. The step is durably marked `running` before the SSH action. If SSH times out, Setup closes or the outcome cannot be confirmed, the step becomes `unknown` and the operation requires inspection. On restart, an in-progress backup/re-verification is also changed to `unknown`. A retry uses the same deterministic filename and re-verifies the existing file before it can be recorded as successful. Prior backup metadata remains only as historical evidence while re-verification is in flight; the journal's inspection flag prevents it being treated as a current pass.

**Recovery boundary:** the snapshot remains on the same target host and therefore does not protect against loss of that host or its storage. It can be downloaded using the existing Main Server Maintenance → Database backup list, then moved to separate storage and fingerprint-verified in Setup. Setup compares the selected file's exact name, size and SHA-256 with the journaled same-host backup, but the operator-provided destination label is not independently verified. Restore success/failure paths listed above pass CI; retention/cleanup and a real operational recovery drill remain required. The snapshot action itself is not an approval and does not enable upgrade, repair, restore, resume or rollback.

### Off-host copy fingerprint verification

After the same-host snapshot is verified, the UI tells the operator to download that backup through Main Server Maintenance → Database and move it to separate storage. The operator then selects the downloaded file in the workstation Setup operation history and provides a non-secret destination label.

The local-token-protected `POST /api/confirm-existing-backup-copy` endpoint accepts exactly the saved review ID/digest plus one multipart file and one destination text field. It requires the selected filename to match the deterministic journaled backup name and the byte count to match the verified same-host snapshot. It streams the selected file through Setup into SHA-256 and discards the bytes; it does not write a second copy to the workstation. The request body is bounded to the expected backup size plus a 1 MiB multipart allowance, and transfer read/write deadlines are set to 30 minutes. Unexpected fields, duplicate fields, wrong filename, mismatched size, mismatched checksum, invalid destination text and stale/non-verified backup records are rejected.

On an exact filename/size/SHA-256 match, the journal records the verification timestamp, matched SHA-256/size, a bounded destination label and the `offhost_copy_verification` step result. These values must match the same-host backup metadata. Beginning a new same-host backup verification clears any previous off-host confirmation so an older file match cannot silently authorize a newly created backup. Journal schema v4 migrates existing v1, v2 and v3 documents; v2 reviews without this step remain intact and gain a pending off-host step when the backup is refreshed.

**Important limitation:** the destination label is provided by the operator. Setup verifies the selected file's bytes, but it does not inspect the filesystem, device or physical location from which the file was selected. The record is therefore a file-fingerprint confirmation plus operator attestation, not proof that storage is on a different physical system or that a cloud/NAS destination is durable. The user should select the file from the separate storage location after moving it there. The endpoint does not enable approval or execution.

### Persisted existing-deployment review records

After a fresh plan passes the same-target/connected-session check, Setup saves a local `existing_review` operation in the private workstation journal before returning the plan to the UI. If the journal is unavailable or the write fails, the API does not return a successful review response. Each record includes:
- The plan's random ID, operation label/type, profile, readiness, generation/update timestamps and `reviewed` status.
- The target hostname, SSH port/account, observed OS/version/architecture and host-key fingerprint that was actually accepted by the workstation's `known_hosts` callback.
- The SHA-256 fingerprint of the validated manifest and the SHA-256 plan digest, which includes the full live inspection.
- Bounded summary steps for manifest inspection, live preflight capture and readiness assessment, plus a bounded event that explicitly says no approval or remote mutation was performed.

The journal record does **not** copy the complete manifest, detailed live command output, credentials, private keys, passwords, SSH-agent material, private-key passphrases, cookies, bearer tokens, target release, installer bytes or artifact checksum. After successful snapshot verification it stores only the protected backup filename, size, SHA-256 and successful recovery-backup step; during an uncertain retry, it retains the previous metadata only while explicitly requiring inspection. A read-only review uses the separate `reviewed` state; it has no approval timestamp and is not a resumable operation. On Setup restart, `reviewed` records remain completed snapshots and are not marked interrupted. Only unfinished initial-install mutation states are interrupted and require remote inspection. Old read-only reviews are the first records evicted when the journal reaches its 40-operation bound. This record preserves review identity and integrity metadata; it is not a server-side audit record, authorization grant or recovery backup. A separate schema-v4 `existing_operation` model now exists so a read-only review is never promoted in place. Its creation is atomic under the journal lock, requires the exact saved review ID and digest, and a review can create only one such operation.

### What is persisted

Initial-install records and existing read-only review records have distinct `Kind` values and validation contracts. Initial-install operations record:
- A random operation ID, profile, target hostname/port/account and observed platform summary.
- The reviewed initial-install plan digest, pinned source commit and installer SHA-256.
- The reviewed action summary, approval and operation timestamps/status.
- Step status/timestamps for preflight, approval, installer transfer, installer execution, Master health check and first administrator bootstrap.
- Bounded event messages and an error/inspection-required flag.

Existing read-only review records store the operation kind/status, target identity and verified SSH host-key fingerprint, manifest fingerprint, plan digest, readiness, timestamps and bounded step/event summaries. Once a same-host snapshot has been verified, the record additionally stores its filename, byte size and SHA-256; the backup bytes remain on the target and are downloadable through Main Server Maintenance. These records contain no artifact, source commit, installer hash or approval metadata.

The new `existing_operation` record binds that source review ID/digest to the exact target and verified SSH host-key fingerprint, manifest/live-state fingerprints, same-host backup name/size/SHA-256, downloaded-copy verification timestamp/size/SHA-256 and operator-provided destination label, plus the disclosed impact and initiating SSH account. Its release evidence is populated only after `release_verifier.go` verifies the selected archive and `SHA256SUMS` as separate subjects. It records canonical repository and repository ID, version tag/ref/commit, normalized architecture/asset name/SHA-256, both verifier-report hashes, checksum-manifest hash and selected archive checksum entry, workflow path/signer identity, SLSA predicate, Actions OIDC issuer, hosted-runner requirement and certificate SAN. The verifier checks the real GitHub CLI verification result and producer-specific SLSA fields; journal validation then checks the evidence contract. Journal metadata does not prove the recovery file still exists and is not a replacement for re-verifying that file immediately before any future mutation.

A new record starts in `approval_pending` with a 15-minute expiry and a blocked `staged_execution` step. `approveExistingDeploymentOperation` accepts only the exact typed phrase `APPROVE EURYPHOS OPERATION <operation-id>` from the initiating SSH account before expiry; it stores only the phrase SHA-256, principal and approval time, not the phrase itself. Approval changes the journal state only. It does not authorize or start remote mutation. The separate read-only `existing_review` stays `reviewed` and contains no approval metadata.

The journal deliberately does **not** store SSH passwords, private keys, SSH agent credentials, private-key passphrases, administrator passwords, session cookies, bearer tokens, installer bytes or raw remote command output. SSH authentication material and exact installer bytes remain in the active Setup process/session only. The operation record is local workstation state; it is not uploaded to the Master and is not a substitute for the Master-held deployment manifest or a future server-side audit record.

### State and restart behavior

The Basic initial-install path records the reviewed plan before returning it to the UI. Approval is durably recorded after final preflight and before remote mutation. Execution records start/completion for installer transfer, installer execution and Master health verification. The first-admin bootstrap is marked complete only after the Master confirms that the account was created. Existing-deployment review plans are separately persisted before the API reports success; the `reviewed` state is not an approval state and cannot transition to execution.

On Setup startup, records left in planned, approved, running or installed state are converted to `interrupted`, their `requires_inspection` flag is set, and any in-progress step is set to `unknown`. This includes an approved `existing_operation`; the blocked execution step is not resumed. `approval_pending` records remain non-executable and cannot be approved after their 15-minute expiry. The UI explicitly instructs the operator to inspect the remote host. **No interrupted operation is automatically resumed or replayed.** An uncertain installer or bootstrap outcome must not be repeated blindly.

This is an intentional safety boundary. A local journal can report what the workstation last confirmed; it cannot prove what happened on a remote host after a lost connection or process crash. Loss of the workstation's configuration directory also means loss of this local journal. Keep normal host/database backups and do not treat this journal as a disaster-recovery backup.

### Validation

The GitHub Actions Go validation workflow passed for live preflight at commit `a5b355b9a41898c47426363732a311dfac00c24a` (run [46475596411](https://github.com/gitarman94/Euryphos/actions/runs/46475596411)). That workflow runs `go mod tidy`, `go test ./...`, `go vet ./...`, shell validation, server and Setup builds, and Windows/macOS Setup cross-compilation. The live-inspection unit tests also run `bash -n` against the fixed remote inspection script when Bash is available. The subsequent journal-v2/existing-review persistence implementation also passed the full GitHub Actions workflow at commit `24575783383429f27768827388768d1fca4b2a06` (run [46477334876](https://github.com/gitarman94/Euryphos/actions/runs/46477334876)); Go tests, vet, shell checks, server/Setup builds and Windows/macOS Setup cross-compilation all succeeded. The verified same-host SQLite recovery-backup implementation, including the Maintenance-readable `root:euryphos` mode-0640 file, passed the full workflow at commit `0094e6c7baae097a5e65dedca0750bb52a202de5` (run [46494260265](https://github.com/gitarman94/Euryphos/actions/runs/46494260265)); Go tests, vet, shell checks, server and Setup builds and Windows/macOS Setup cross-compilation all succeeded. The off-host downloaded-file fingerprint verification, journal-v3 migration and regression tests passed the full workflow at commit `a2ca97a01c0621258d6eecced361651f9f933aeb` (run [46496558538](https://github.com/gitarman94/Euryphos/actions/runs/46496558538)); tests, vet, shell checks, server/Setup builds and Windows/macOS Setup cross-compilation all succeeded. The Linux amd64/arm64 release packager and tag-triggered publishing workflow passed validation at commit `2d571f69d828911afaca61a71f2c86a39cac4fbf` (run [46497783168](https://github.com/gitarman94/Euryphos/actions/runs/46497783168)); ordinary CI built both archives, validated their `VERSION` contents and `SHA256SUMS`, and completed all server/Setup builds and cross-compilation. The host restore path passed a mode-0640 Setup-backup restore regression at commit `d4050763f81d39c988d921890715bf3b71fc43c0` (run [46498207837](https://github.com/gitarman94/Euryphos/actions/runs/46498207837)); the test verified restored data, a pre-restore rollback snapshot and the restore audit record. A malformed-backup failure test passed at commit `344a813561f6f00177e2f21efc791089eabe1425` (run [46498831166](https://github.com/gitarman94/Euryphos/actions/runs/46498831166)); it confirms invalid input is rejected before creating a rollback file or changing the live database. The full restore failure/safety suite then passed at commit `25a7cbe8cb29d6e210bb66e3f1268a5fae5184b6` (run [46500114698](https://github.com/gitarman94/Euryphos/actions/runs/46500114698)); this includes unsafe WAL symlink rejection and compensating rollback after an injected audit-write failure, alongside tests, vet, release package validation, server/Setup builds and Windows/macOS cross-compilation. Signed provenance is now enforced by the normal release installer: it downloads a temporary, architecture-pinned GitHub CLI verifier and checks the archive and `SHA256SUMS` against the expected Euryphos repository, release workflow, SLSA predicate, Actions OIDC issuer, hosted runner identity and exact version tag before archive extraction. The installer and CI ordering guard passed at commit `a8261b8bb6f9c9affe95c3f4112759c19bf826f9` (run [46502973667](https://github.com/gitarman94/Euryphos/actions/runs/46502973667)); tests, vet, shell validation, Linux packages, server/Setup builds and Windows/macOS cross-compilation all succeeded. Guarded manual backup cleanup, including off-host attestation, typed confirmation, 90-day age check, ownership/mode restrictions, minimum-two/newest-copy protections, audit logging and Setup/pre-restore exclusions, passed full CI at commit `86dc6a74d37d019a47386a83759fc2ba26f5f49e` (run [46505261563](https://github.com/gitarman94/Euryphos/actions/runs/46505261563)); tests, vet, shell checks, release packaging/provenance guards, server/Setup builds and cross-compilation all succeeded. No production Euryphos release tag has been pushed, so verification against a live release attestation remains pending. The P1.5 schema-v4 approval-bound operation foundation, including atomic saved-review binding, typed approval, provenance/checksum metadata validation, migration and restart tests, passed the full GitHub Actions workflow at commit `f6da152abf1916279dc09dd91df2a9941c93f784` (run [46508274021](https://github.com/gitarman94/Euryphos/actions/runs/46508274021)); `go test ./...`, `go vet ./...`, shell/packaging/provenance guards, server/Setup builds and Windows/macOS Setup cross-compilation all succeeded.

The approval, signed-release verifier, read-only preflight, private archive staging, four-file payload preparation, inactive versioned-release publication and read-only activation-baseline capture passed the full GitHub Actions workflow at commit `57cf467e58176721695cd9b1c7f41e6a9146e0c2` (run [46531068861](https://github.com/gitarman94/Euryphos/actions/runs/46531068861)). It passed `go test ./...`, `go vet ./...`, embedded-script Bash syntax, Linux release packaging, signed-provenance installer guards, server/Setup builds and Windows/macOS Setup cross-compilation. It validates implementation and synthetic attestation fixtures; no published release has been tested and no live deployment has been changed.

The inactive-release publication route and separate read-only published-release inspector were hardened and passed the full workflow again at commit `da6fb61409aea32cacf8697ce777a29f12d5292e` (run [46540304476](https://github.com/gitarman94/Euryphos/actions/runs/46540304476)). This run includes the publication-output parser regression, non-activation checks, approval-ordering guards, tests/vet, Bash syntax, Linux packaging, provenance installer guards, server/Setup builds and Windows/macOS cross-compilation. The Setup UI exposes publication only after the signed payload preparation step and exposes verification as a separate read-only action.

### P1.5 single-node activation, rollback and interrupted-operation reconciliation

Implemented on branch `work/p1.5-activation-transaction`:

- `cmd/euryphos-setup/existing_operation_activation_transaction.go`: one-shot remote activation transaction and receipt parser. The script verifies the approved baseline, final snapshot and rollback inputs; takes a root-owned per-operation `flock`; atomically switches the current release; installs the candidate systemd unit; preserves original active/enabled state; verifies the running process, API/UI health and SQLite integrity/invariants; and attempts rollback of release link, unit, environment and SQLite snapshot on failure. Command arguments are individually shell-quoted. It also attempts to restore the old service if a failure occurs before the release link changes.
- `cmd/euryphos-setup/existing_operation_activation_transaction_http.go`: local-token-protected `POST /api/execute-existing-deployment-activation`, `POST /api/inspect-existing-deployment-activation-transaction` and `POST /api/reconcile-existing-deployment-activation`. Execution requires `ACTIVATE EURYPHOS RELEASE <tag> FOR OPERATION <id>`, rechecks the exact SSH host/key/principal, manifest/profile, staged archive, prepared payload, published release, private unit/config rollback inputs, final SQLite snapshot, reselected off-host copy and signed provenance, then journals the digest-bound execution preflight before the remote transaction. Outcomes are durably recorded.
- The read-only inspector checks current release path/version/binary SHA, systemd unit/config and active/enabled state, process identity, API/UI health and SQLite quick/foreign-key/schema/table/admin invariants. It classifies candidate-active, candidate-selected-but-inactive, previous-release-restored or mixed/unknown state.
- The reconciliation endpoint requires `RECONCILE EURYPHOS OPERATION <id> AS <classification>`, exact approved target/session, fresh manifest, payload/release and signed-provenance verification, fresh remote inspection, intact target-side final backup and rollback inputs, and reselected off-host snapshot. It may record only a confirmed candidate-active, candidate-inactive or previous-release-restored outcome in the workstation journal. **It never issues a remote activation, rollback, service or database command.** Mixed/unknown states remain interrupted and blocked. No interrupted transaction is replayed automatically.
- `cmd/euryphos-setup/main.go` registers the routes; `cmd/euryphos-setup/ui.html` provides final activation confirmation, read-only inspection and journal-only reconciliation controls; `cmd/euryphos-setup/existing_operation.go` stores and validates preflight and transaction receipt metadata. `remote_script_syntax_test.go` checks Bash syntax for activation and inspector scripts. Tests cover positional argument and shell quoting defects, preflight/recovery gates, journal states, state classification, receipt construction and rollback-boundary contracts.
- Full GitHub Actions validation passed at commit `8ebf2f4362d0a4d48d42008d4cf65e4590cd3a77` ([run 46550629857](https://github.com/gitarman94/Euryphos/actions/runs/46550629857)): `go test ./...`, `go vet ./...`, Bash syntax/approval-order checks, Linux release packaging/provenance guards, server and Setup builds, and Windows/macOS Setup cross-compilation.

### Maintenance-to-Setup one-time handoff

The Main Server → Maintenance → Deployment view and workstation Setup client implement an explicit local handoff:

- The server issues a 256-bit random hexadecimal code only through the authenticated, CSRF-protected administrator API. It is valid for five minutes, bound to the Master-held deployment and node identity, and returned with no-store caching.
- SQLite stores only the SHA-256 code hash, creator, deployment identity, issue/expiry timestamps and redemption state. Issuing another code invalidates that administrator's previous unused code. Expired and old redeemed records are cleaned during issuance.
- The redemption endpoint refuses non-loopback peers. Workstation Setup uses the verified SSH direct-tcpip channel to reach the Master loopback API. **P1.6.5.1 blocker:** the client currently connects to 127.0.0.1:80 without TLS; migrate redemption to the mandatory HTTPS listener with certificate and hostname verification.
- PKI audit receipt submission uses the same SSH direct-tcpip path and currently targets `127.0.0.1:80`; migrate it to verified HTTPS as part of this change.
- Redemption is atomic, single-use and audited. Setup first reads the deployment manifest over the same SSH connection, then checks that the redeemed deployment and Master node IDs match. Setup retains only paired deployment metadata and the SSH fingerprint; it never stores the handoff code.
- The operator starts Setup locally. The handoff contains no SSH password or private key.
- Tests cover hash-only persistence, public/LAN rejection, expiry, replay rejection, audit records and local code-format validation.

### Remaining P1.5 work

The source implementation is in place for the supported single-node activation and reconciliation path, but P1.5 is **not production-qualified or fully closed**:

- **Product update/recovery drill:** no disposable Debian 13 systemd/SQLite target has completed an end-to-end Euryphos application update with destructive failure injection. Test service stop/start, release link, systemd unit/daemon reload, API/UI health, SQLite integrity/restore, SSH loss, Setup termination, disk-full and restart inspection/reconciliation. Verify exact Euryphos database/binary recovery and original service state. Do not update Debian or host packages in this drill.
- **Published Euryphos artifact check (later release task, not a coding gate):** the release workflow packages the Euryphos application, `SHA256SUMS` and provenance attestations. No public version has been published yet. Test the installer against a published Euryphos build when the product is ready for a normal release; this is not an operating-system update.
- **P2 service identity and TLS:** implement certificate lifecycle, HTTPS and verified internal service trust; leave TLS/mTLS-dependent topology unavailable until runtime and rollback checks pass.
- **P1.5.5 multi-node lifecycle:** node add/remove, distributed upgrades, Custom topology, multi-Master, dedicated remote NATS placement/clustering and external SQL backend remain disabled until P2/P3 service trust/internal mTLS, messaging, external database, component installer, remote authorization, dependency ordering, health and rollback prerequisites are delivered and qualified. The local NATS runtime and Master health probe are implemented.

No live deployment was modified and no production release tag was created during this increment.

### Next P1.5 implementation sequence

1. **Owner-approved real release:** create a public tag only after explicit owner approval; exercise signed SLSA publication and verify/test both Linux architectures.
2. **Disposable Debian 13 upgrade qualification:** run a real single-node systemd/SQLite upgrade and failure-injection/rollback/reconciliation matrix, including SSH loss and disk-full.
3. **Maintenance-to-Setup pairing:** implemented as the five-minute single-use, verified-SSH handoff described above; operator-driven local Setup launch remains by design.
4. **P1.5.5 multi-node lifecycle:** remain disabled until the P2/P3 trust, messaging, database and component lifecycle prerequisites are implemented and qualified.


## P1.6.4.7 — operator-reviewed internal certificate revocation (merged PRs #34–#35; central audit follow-up issue #33)

The revocation workflow is built on the P1.6.4.6 protected CRL store and runtime enforcement. PR #34 merged the root-only fixed-slot inventory and append-only revocation of one exact installed Euryphos-issued leaf, plus the workstation review/approval/execution/reconciliation flow. PR #35 merged explicit Setup inspection and initialization/expiry refresh of the protected CRL.

- Inventory reports fixed certificate slot, installation status, serial, SHA-256 fingerprint, subject/issuer, validity and SAN metadata, plus CRL status/number/nextUpdate/revoked count. It never returns private key bytes or CRL contents. Each leaf's revocation status is determined against the current signed CRL and exact installed issuing intermediate.
- The revocation review is saved in a private workstation journal. It binds the verified SSH target and host-key fingerprint, fixed certificate slot, exact leaf serial and fingerprint, reason code, expected current CRL number, review digest and 15-minute expiry. The approval phrase is reconstructed from the journal and is not persisted in plaintext.
- Approval requires the operator to type the exact phrase. Setup rechecks the connected target, exact certificate and current CRL number before recording approval. Execution repeats those checks immediately before calling the root-only helper.
- The helper independently rechecks the expected CRL number and exact installed certificate, verifies the direct issuing intermediate, appends the serial, atomically publishes a strictly newer CRL and returns public receipt metadata. No private key leaves the target.
- Setup verifies the result by rereading inventory and confirming the same serial/fingerprint is reported revoked in the current newer CRL. An interrupted SSH command is never replayed automatically: the journal moves to needs_inspection and the operator must inspect/reconcile the target.
- The Setup UI supports review, typed approval, execution, cancellation of pending reviews, operation history and explicit remote inspection. The API routes require the local Setup token; the Setup server remains loopback-only and uses the previously verified SSH connection.
- Revocation affects new TLS handshakes only; established sessions are not terminated. This workflow does not replace certificates, restart services, revoke customer-PKI certificates, fetch arbitrary network CRLs, use OCSP, or enroll agents. The RFC 5280 removeFromCRL reason is rejected because the helper is append-only.
- PR #34 merged at `58934798b15288b33bcd368d6ae2127d061b5181`. GitHub Actions run #46773507726 passed Go tests, vet, shell/static checks, Linux packaging, NATS mTLS integration, provenance guards, server/PKI/Setup builds and Windows/macOS Setup cross-compilation. PR #35 merged Setup CRL inspection and explicit initialization/expired-CRL refresh; GitHub Actions run #46774072384 passed. This is CI validation only.
- Disposable Debian 13/systemd qualification for the preceding P1.6.4.3 and P1.6.4.4a–4g activation/recovery work remains outstanding. Do not mark the system production-qualified until the documented disposable-host failure matrix is run.


**Issue #33 is the active P1.6.4.8 milestone below.** The workstation journal and server-side Maintenance audit are separate evidence systems; do not represent local history as a central receipt.


## P1.6.4.8 — Central Maintenance audit for Setup PKI operations (merged PR #37)

Issue #33 is limited to central audit records for the existing Setup certificate revocation and CRL initialization/refresh actions. It does not add certificate lifecycle features, change live TLS sessions, restart services, or widen the PKI helper surface.

### Authentication and transport

- Existing Maintenance-to-Setup redemption remains five-minute, single-use and loopback-only over the workstation's already-verified SSH tunnel to the Master.
- Successful redemption mints a separate random 256-bit audit-only capability with an eight-hour expiry. SQLite stores only its SHA-256 hash, bound to the redeemed handoff, administrator, deployment and Master node. The raw capability is returned only inside the SSH tunnel and held in Setup memory; it is omitted from Setup status JSON.
- POST /api/v1/setup/pki-audit/receipt is loopback-only and accepts a strict bounded JSON schema. It does not accept arbitrary audit details or an actor ID. The acting administrator and deployment context are loaded from the hashed capability; the on-disk deployment manifest must still match.
- Only certificate.revocation, crl.initialization and crl.refresh are accepted. Events have deterministic per-operation/per-phase IDs and one immutable receipt per phase: started, result or reconciled. Exact retries return the original receipt; different content, actor/deployment, event identity or an unlinked terminal phase are rejected.

### Mutation and failure behavior

- Setup must receive Main Server acceptance of the started receipt before it invokes the remote root-only revocation or CRL helper. Failure to log the start blocks the mutation.
- Revocation result metadata is emitted only after the target operation has been validated. If the SSH outcome is uncertain, the local journal remains needs_inspection; target mutation is never replayed automatically. The journal stores the audit phase and stable result timestamp so the same terminal receipt can be retried or later reconciled after an inspection.
- CRL initialization/refresh sends a result receipt after post-operation inventory verifies issuer, freshness, monotonic CRL number and preserved revoked count. Uncertain/unverifiable outcomes submit unknown when possible; if the final receipt cannot be delivered, the central started event remains as an unresolved operation and Setup reports that state. There is no automatic second mutation.
- Stored central metadata contains public target/host-key/certificate/CRL identifiers and operation outcomes only. It excludes private key material, PEM/CRL contents, passwords, audit capabilities and SSH command output. The receipt and matching regular audit_log entry commit in one SQLite transaction.

### Validation and status

- Added contract tests for loopback enforcement, scoped capability, expiry/hash-only storage, strict action/phase validation, event identity, exact duplicate retry, conflicting replay, cross-deployment rejection, terminal/start correlation, sensitive-field exclusion, Maintenance audit visibility and rollback when audit logging fails.
- Setup tests cover stable event IDs, target/certificate/CRL binding and audit-token non-disclosure in Setup status.
- Merged from branch feature/p1-6-4-8-maintenance-pki-audit in PR #37 at merge commit 7a8761891ebca2a4414821d1c4e9289779998478; issue #33 is closed. PR-head GitHub Actions runs #46776992942 and #46776984264 both passed the complete validation workflow, including go test ./..., go vet ./..., shell/static checks, Linux packaging, NATS integration, server/PKI/Setup builds and Windows/macOS Setup cross-compilation. Post-merge main workflow #46777169645 passed. This is CI validation, not disposable Debian 13/systemd production qualification.
- Next: verify the post-merge main workflow, then select the next dependency-driven milestone. Keep disposable Debian 13/systemd qualification separate; do not infer target qualification from CI.


### P1.7.2.1 — DNF and baseline SELinux adapter (merged PR #39)

Merge commit: `09aaa9fb42c2d3abf104f1490a3ca69491f1c7f7`; PR-head CI run #46784143875 passed.

Implementation included in merged PR #39:
- APT/DNF prerequisite adapter and Go build dependency adapter; DNF package GPG checking is explicit. No OS upgrade, distro-sync or reboot operation is added.
- GitHub CLI RPM repository setup downloads the official ASCII signing key, verifies a pinned SHA-256 and expected fingerprints, validates the repository definition, then installs only GitHub CLI from that repo. Existing Euryphos release SLSA attestation verification remains unchanged.
- SELinux preflight rejects Disabled or unknown mode before dependency/package changes. It accepts Enforcing or Permissive, without changing mode; persistent file-context mappings are applied with semanage/restorecon before service activation. Label failure triggers release rollback.
- Setup SSH inspection now records distribution/package manager/SELinux mode, allows only Debian 13 or RHEL/Rocky/AlmaLinux 9/10, and adds isolated APT/DNF repository metadata preflight. DNF preflight uses temporary cache/persist/log directories with package GPG checking, and executes no package transaction.
- Deployment manifests record platform family, distribution ID, version and architecture; prior schema-1 manifests without optional distribution remain readable.
- Tests cover the explicit distribution allowlist, invalid/unsupported versions, missing tools, SELinux Disabled/unknown modes, DNF/APT operation boundaries, SELinux label idempotence and embedded Setup script Bash syntax.

Limits: P1.7.2.2's RPM build/publication and DNF staging path is merged and passed both-architecture CI round-trip validation, but no tagged release has yet exercised publication and installation from a published RPM asset. P1.7.2.3's dedicated server, root PKI-helper and NATS SELinux process domains and compiled targeted-policy module are merged in PR #41; PR-head and post-merge CI passed. No actual RHEL/Rocky/AlmaLinux target has yet been used for install, upgrade, rollback, reboot recovery, uninstall or SELinux AVC testing. Red Hat-family runtime support is not certified until those target drills pass.

### P1.7.2.2 — RPM release and verified staging (merged PR #40)

PR #40 at `82cd62cc27980a4aef7124641967380b7363b8ab` builds architecture-specific x86_64/aarch64 scriptless RPM transport payloads from the release payload, adds all Linux assets to `SHA256SUMS` and the pinned SLSA attestation subject set, and uses strict non-installing RPM extraction for DNF hosts. The installer verifies tag, checksum, provenance, RPM metadata, file inventory, modes, SHA-256 digests and CPIO members before extracting only approved files into inactive staging. It does not install the RPM into the host database or execute scriptlets. Setup's one-file transfer bootstraps helpers from the exact pinned source SHA. PR-head validation runs #46792450629 and #46792443606 passed, including both-architecture byte-for-byte round trips. A tagged release remains outstanding.

### P1.7.2.3 — SELinux process confinement (merged PR #41)

Merged in PR #41 at squash commit `aec915d8aab0dd7e306759b69f95289aad05645d`. Exact-head PR workflows #46868929931 and #46868917718 passed; post-merge `main` run #46869393001 passed.

Implementation:
- Defines distinct SELinux process domains and executable entrypoints for the Go Master, root-only PKI/recovery helper and NATS broker.
- Separates labels for release binaries, SQLite/application state, NATS data/configuration, activation journals, PKI store/private/public roots, Master service keys, NATS service keys and Euryphos systemd unit files/symlinks.
- Restricts the Master to its own application state, trust material, service identities, HTTP listener ports and NATS client port. NATS accesses only NATS-specific configuration/data, its service identity and public trust; it is not allowed to read Master private-key slots.
- Limits the root helper's systemd service-control permissions to the separately labelled Euryphos unit files and named enablement links; network probes are limited to loopback and the required Master/NATS service ports.
- Adds fail-closed module install/remove operations. SELinux Disabled/unknown state is rejected; Enforcing and Permissive are not changed. The helper checks administrator-defined mappings before managing the exact TCP 4222 NATS port label.
- Compiles the module against the AlmaLinux 9 targeted policy in CI and includes the resulting module in tar and RPM release payloads. RPM remains a scriptless transport artifact.

This is source/CI implementation, not target certification. No live RHEL/Rocky/AlmaLinux host, AVC review, service relabel/reboot, upgrade or rollback drill has been completed.

### P1.7.2.4a.1 — Tagged-release provenance gate (merged PR #42)

PR #42 merged at `c56d06572ba34c2d9bdaab84e12067a6ded24a83`. The tagged-release workflow verifies provenance after generating attestations and before publishing. It verifies each of the four Linux tar/RPM assets and `SHA256SUMS`, pinned to this repository's release workflow, exact pushed tag ref, SLSA provenance predicate, GitHub Actions OIDC issuer and GitHub-hosted runners. The Go CI workflow checks that the gate and five asset names remain present. PR validation runs #46873007453 and #46872981409 passed. Post-merge main run #46873868708 was still running at the last status check; verify its final conclusion.

This is a code/CI milestone only. No release tag was created, and no published assets or disposable VM were qualified.

### P1.7.2.4a.2 — Publish and verify an approved release candidate (next release gate)

Create one explicitly approved semantic-version tag. Confirm that the public release has both architecture tar archives, both architecture RPMs and `SHA256SUMS`; verify all five SLSA attestations against the exact tag and verify all four payload digests. Do not combine this with a target install. No production release tag is to be created without explicit version approval.

### P1.7.2.4a.3 — Disposable RPM artifact-consumption smoke

On one disposable RHEL-compatible VM with console recovery, run the normal installer path against the published RPM release. Verify correct architecture selection, provenance/checksum validation, strict RPM metadata and scriptlet rejection, safe payload staging and SELinux module handling while preserving the original SELinux mode. This does not complete full RHEL-family qualification.

### P1.7.2.4b — Debian 13 reference qualification (four gates)

- **4b.1 clean install/service smoke:** APT/tar path, service ownership, health checks and SQLite read/write; confirm no RHEL SELinux module is loaded.
- **4b.2 product upgrade/rollback:** one upgrade plus injected activation failure and rollback; no host OS or unrelated package changes.
- **4b.3 SQLite backup/restore:** restore a consistent snapshot and verify integrity, foreign keys, administrator invariants, application data and audit records.
- **4b.4 reboot recovery/uninstall:** interrupted-operation recovery, reboot behavior and removal of Euryphos-owned resources without damaging retained data or unrelated system state.

### P1.7.2.4c — First enforcing RHEL 9 qualification (four gates)

- **4c.1 clean install:** DNF, scriptless RPM staging, policy install, labels, executable transitions and startup under SELinux Enforcing.
- **4c.2 runtime confinement:** SQLite writes, NATS mTLS, PKI role isolation and expected AVC allow/deny behavior.
- **4c.3 upgrade/rollback/reboot:** upgrade, injected failure, rollback and reboot recovery.
- **4c.4 uninstall/policy cleanup:** remove Euryphos-owned services, policy and labels while preserving unrelated administrator resources.

Do not use `setenforce 0`, permissive policy declarations or generated `audit2allow` rules to make a qualification pass.

### P1.7.2.4d — Red Hat-family platform expansion (one clean-install gate per OS)

Qualify clean install separately on RHEL 10, Rocky Linux 9, Rocky Linux 10, AlmaLinux 9 and AlmaLinux 10. Record exact image/minor version, architecture, DNF/RPM/SELinux policy versions and AVC evidence. After a clean-install gate passes, run the applicable upgrade/recovery/uninstall suite for that OS. A result on one distribution never certifies another.

**External qualification prerequisites:** approved release tag/version; disposable VMs for the OS being tested; console/recovery access; test-only credentials and no production data. If a VM is unavailable, mark only that target gate blocked and continue safe independent work. CI is not a substitute for target results.

## P1.7.1 — Distribution identification and fail-closed support gate (merged PR #38)

**Branch:** `feature/p1-7-1-platform-detection`  
**Base:** main commit `36a03554f12c9a111cb02b1d1c03b11fd7e59dfb`

### Scope

This first P1.7 increment does not claim cross-distribution installation. It establishes a safe platform contract before DNF/RPM/SELinux implementation:

- `scripts/platform.sh` classifies the trusted `/etc/os-release` metadata without performing host mutations.
- Debian 13 is the only status classified as `supported` for installation.
- RHEL 9/10, Rocky Linux 9/10, AlmaLinux 9/10, Oracle Linux and CentOS Stream are recognized as the RHEL family and DNF package-manager family, but marked `recognized-unsupported`.
- Debian-like derivatives (including Ubuntu/Mint) are identified as compatible-family hints only; they are not silently accepted as Debian 13.
- Unknown IDs and missing metadata remain unsupported.
- `scripts/install.sh` uses the classifier before systemd checks, package installation, account creation, data changes or service operations. Unsupported platforms exit with a clear diagnostic.

### Tests and acceptance

- `scripts/test-platform.sh` exercises Debian 13, RHEL 9.5, Rocky 10, Ubuntu and unknown fixtures plus missing metadata.
- CI runs Bash syntax checks and the fixture contract test, followed by the existing Go tests/vet, packaging, NATS integration, static checks and builds.
- RHEL-family detection is not RHEL installation support. No DNF transaction, RPM package, SELinux policy, host update or reboot is included in this slice.
- Do not advertise RHEL-family support until the adapter and actual RHEL-family install/upgrade/recovery/uninstall qualification are complete.

### Next within P1.7

P1.7.2.1, P1.7.2.2 and P1.7.2.3 are merged (PRs #39, #40 and #41). The next work is deliberately split: P1.7.2.4a tagged RPM release/artifact-consumption smoke; P1.7.2.4b Debian 13 disposable-target regression; P1.7.2.4c first enforcing RHEL 9 target qualification; and P1.7.2.4d expansion to RHEL 10, Rocky 9/10 and AlmaLinux 9/10. The acceptance criteria, external prerequisites and safety boundaries are recorded in docs/IMPLEMENTATION_BACKLOG.md. Do not claim Red Hat-family runtime support until the real-host gates pass.




## P1.6.5.1 — Mandatory HTTPS ingress and first-run TLS (implemented on main; target qualification open)

**Implementation location:** `main`. Source changes formerly held in PR #51 were transplanted into the current main branch. PR #51 was closed as superseded because it had diverged 239 commits behind; its documentation was not copied over current project docs. PR #52 remains closed as the incomplete duplicate.
**Status:** All Server CI checks passed in [run 47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868). Disposable Debian 13 clean-install/upgrade, certificate trust, restart and recovery qualification remain open.

### Implemented on main
- Server startup requires the Master HTTPS name and protected browser identity. The browser console and administrator API use a mandatory TLS listener (default `:443`). Legacy enrollment and Agent machine API routes also remain HTTPS during transition, but DEC-085 makes NATS over WSS/TLS the intended normal Agent message channel. No standalone HTTP UI/API listener is started.
- The installer removes legacy plaintext listener configuration, preserves a complete pre-existing customer/Euryphos PKI identity, provisions first-run fallback material only when the Master key, certificate chain and trust bundle are all absent, and refuses partial PKI state.
- First-run material is a standalone, purpose-bound self-signed Master HTTPS leaf. The protected store retains the Master private key and public certificate; Setup exposes the public certificate/fingerprint for explicit administrator trust. The leaf cannot issue Agent or internal-service certificates.
- Startup blocks missing, invalid, expired or hostname-mismatched certificate material. The installer verifies both API and browser-console health through the configured hostname using the protected CA bundle.
- Browser JavaScript no longer rewrites API requests to port 80. Setup preflight checks port 443. The workstation Setup UI uses loopback HTTPS with a short-lived in-memory certificate.
- Regression tests cover the bootstrap chain and EKU/key-usage boundaries, create-once idempotence, partial-state rejection, server TLS loading, no HTTP browser downgrade, Setup TLS and port-443 preflight.

### Required review and qualification
1. **Source/CI:** the five Setup paths (post-install health, first-admin bootstrap, existing-deployment health inspection, handoff redemption and PKI audit receipt) are now on main. Server CI passed on the complete implementation. Complete disposable Debian 13 qualification.
2. **Certificate review:** the branch provisions a self-signed Master HTTPS leaf when no customer-issued certificate exists. Confirm its explicit trust/pinning and renewal/replacement workflow remains consistent with DEC-052. Agent NATS trust is separate and must not use browser hostname matching.
3. **Operator UX review:** the workstation Setup UI uses an ephemeral self-signed local certificate, so a browser warning can appear. Confirm that this is acceptable for a loopback-only, per-process Setup session.
4. **CI:** final-main `go test ./...`, `go vet ./...`, shell syntax, packaging, NATS integration, build and Setup cross-build jobs passed in run 47198769868.
5. **Target test:** run clean install and upgrade on disposable Debian 13, confirm only TLS listeners bind, verify trusted HTTPS access, and test service restart plus invalid/partial PKI failure behavior.
6. **Customer certificate path:** confirm that pre-provisioned complete customer-issued material is preserved and that the operator can import/activate a customer certificate after the initial service is available without ever opening HTTP.

Routine certificate replacement remains separate from create-once bootstrap and must satisfy the staged validation, approval, activation and rollback contract already documented in P1.6.4. The separate Agent mTLS listener is still opt-in; this milestone does not change the authentication policy or claim that mTLS is qualified.


## Owner-approved scalability objective — no fixed endpoint ceiling

**OWNER-APPROVED OBJECTIVE:** Design Euryphos for effectively unbounded horizontal growth; the eventual deployment may exceed one million managed endpoints. The previously mentioned 300,000 figure was an arbitrary example, not a ceiling, target or capacity claim.

Literal infinite capacity cannot be guaranteed. The architecture must avoid arbitrary fixed ceilings and provide a credible path to horizontal partitioning, service scaling and capacity expansion. Actual capacity must be established by load tests and operational qualification at progressively larger scales.

**Current state:** single-node Debian 13 + local SQLite reference deployment; not qualified for million-device or horizontally scaled production operation.

**Not approved:** replacing SQLite, introducing a distributed database, NATS Agent transport, a particular sharding/partitioning scheme, multi-region deployment, clustering, or a fixed endpoint capacity. Present these as options with trade-offs and obtain owner approval before implementation.

Required future design/validation:
- Define endpoint-count and growth scenarios, including >1 million.
- Model per-device state, inventory volume, telemetry, jobs, audit and certificate lifecycle at scale.
- Identify partition keys and cross-partition operations without committing to a design prematurely.
- Define service boundaries, statelessness, queueing/backpressure and failure isolation.
- Benchmark enrollment, heartbeat, inventory ingestion, job dispatch/results, certificate renewal and audit throughput.
- Test noisy-neighbor isolation, reconnect storms, server/broker/database failures, rolling upgrades and recovery.
- Publish measured limits and tested topology; never describe a target as achieved capacity without evidence.



## Standing owner working instructions

Follow [OWNER_WORKING_AGREEMENT.md](OWNER_WORKING_AGREEMENT.md) in the server repository. Owner approval labels are mandatory. Do not treat existing code or assistant proposals as approval. Keep routine progress reports concise and include completed, not completed, approval needed, validation and exact documentation links.


---

# Owner decision update — policies, instructions and integrated authoring (2026-12-03)

The owner has answered the numbered policy/instruction questions. The complete answer-by-answer record and remaining open questions are maintained in [OWNER_DECISIONS_AND_OPEN_QUESTIONS.md](OWNER_DECISIONS_AND_OPEN_QUESTIONS.md). Read that file before changing the package, policy, deployment, Agent delivery or authoring architecture.

## Confirmed direction

- The initial seven-step workflow is accepted: author, save/upload to Server, choose deployment group, deploy, Server distributes, Agent applies, Agent reports.
- The authoring direction has changed: build an integrated editor/authoring experience into the administrative UI. A VS Code extension is later work.
- Questions, Actions, Tasks and Policies are versioned; revisions are retained and rollback/restoration is required.
- Scheduled and staged rollout are future placeholders, not initial requirements.
- Offline devices receive pending work only while its TTL remains valid.
- Questions, Actions and Tasks have configurable delivery TTL and separate result-retention TTL, each 5 minutes to 10 days in minute/hour/day units.
- Installed Policies are persistent until explicitly withdrawn.
- Potential policy conflicts should be detected and warned about; exact behavior remains open.
- Groups support manual and automatic/rule-based membership plus LDAP, AD and SCCM sources. Devices may belong to multiple groups.
- Commands/instructions and persistent Policies are separate concepts.
- Device pages show deployed policy state and targeted instructions; dedicated Policies and Instructions views aggregate fleet results.
- Euryphos is not a general software distribution platform.
- Agents must download the complete policy package, verify its digest and signature before execution, and automatically retry failed/incomplete downloads.
- Unsigned instructions are not trusted. Certificate-based signing and trust are required.
- Granular RBAC is required; administrators have full access.
- Policy results/state changes are sent to the Server; Server changes are centrally audited; Agents maintain rolling detailed logs.
- Server administrators can deploy, pause, resume, cancel, roll back and withdraw policies, with granular RBAC for other users.
- Policies, Deployments, Results and Instructions are distinct UI/product concepts.

## Important transport constraint

The approved direction is JSON metadata/manifests with chunked policy/instruction package bytes carried through JetStream Object Store over the Agent's outbound NATS WSS/TLS connection. Use immutable object identifiers for exact policy revisions; preserve revision history in Euryphos. Package container/manifest details, size limits, resumability and retention remain engineering work. Do not implement a direct inbound Server-to-Agent HTTPS connection.

## Immediate design gate

Before policy implementation, settle the common object model, package/manifest format, signature/trust and key lifecycle, and Agent delivery path. Then define execution identity/privilege, failure/retry/idempotency, results, group target snapshot semantics, policy enforcement/removal, status transitions and retention details.

The implementation backlog and product manual were updated to reflect this direction. These are requirements and planning notes, not claims of completed implementation.


---

# Supplemental owner decisions — execution gates, Agent trust and live policy targeting (2026-12-03)

Read [OWNER_DECISIONS_AND_OPEN_QUESTIONS.md](OWNER_DECISIONS_AND_OPEN_QUESTIONS.md), section F, for the complete answer record.

Confirmed:
- Question collects/evaluates; Action performs an operation; Task combines Questions and Actions; Policy is persistent and defines validation/remediation.
- Approval is configurable per Action/script; only actions marked as requiring approval are gated. The approver mechanism remains open.
- Policy code defines validate-only or validate-and-fix and may include preconditions.
- Agent runs root/SYSTEM by default; user-context work is explicitly declared.
- Instructions support continue-on-failure and stop-on-error. Default logs are intentionally low-volume and omit full command output; verbose logging is a configurable Agent setting.
- Policy withdrawal removes policy-owned local artifacts/state and is logged. Whether withdrawal reverses OS configuration changes remains unresolved.
- Group sync is scheduled and has a manual trigger. A one-hour default is only a suggestion.
- Persistent policy assignments remain bound to their target groups. A background reconciler delivers an assigned policy revision to newly added group members automatically; no manual redeployment is required.
- DEC-052 requires HTTPS for browser, administrator API and Setup HTTP surfaces. DEC-085 selects Agent-to-NATS over WSS/TLS on TCP 443, while private Server-to-broker links use native NATS/TLS. JetStream Object Store is the selected direction for chunked policy/instruction package content over the broker connection.

Implement package transfer through the approved JetStream Object Store path; package format, manifest, size limits and resumability remain engineering details. Do not implement group-target policy reconciliation until group-removal behavior is clarified. Do not assume the exact approver workflow or policy withdrawal rollback behavior.


---

# Messaging platform evaluation — 2026-12-03

The owner asked whether NATS remains appropriate after the latest requirements were established. The full comparison and capacity gate are in [OWNER_DECISIONS_AND_OPEN_QUESTIONS.md](OWNER_DECISIONS_AND_OPEN_QUESTIONS.md), section H.

Historical candidate assessment (superseded by the owner-approved NATS selection below):
- NATS is owner-selected under DEC-053 for persistent Agent command-and-control because of subject routing, request/reply, Go support, JetStream durability, clustering and Object Store. The alternatives below are historical comparison references only.
- EMQX is the serious alternative to benchmark if adopting MQTT as the Agent-facing protocol. Its Enterprise concurrent-connection claims are vendor figures and must not be treated as Euryphos capacity.
- Kafka is more naturally suited to durable partitioned telemetry/event streams and analytics.
- Pulsar is a capable durable messaging/streaming platform but introduces a larger operating footprint.
- gRPC bidirectional streaming over HTTP/2/TLS was considered as a comparison alternative, but it is not the selected Agent transport. It does not provide a broker's durable routing/queue behavior by itself.

DEC-052/DEC-053/DEC-085 settle the transport boundary: HTTPS for browser/admin/Setup HTTP surfaces, Agent-facing NATS over WSS/TLS on TCP 443, and native NATS/TLS for private Server-to-broker and cluster links. The owner-approved NATS responsibilities are Core NATS for transient events, JetStream for durable instructions/acknowledgements/results, and JetStream Object Store for chunked policy/instruction packages. Agent-side digital signatures remain mandatory. Preserve immutable policy revision history independently of Object Store metadata.

Do not replace NATS or implement an alternative/hybrid transport before owner approval and equivalent workload benchmarking.


## Owner decision update — NATS selected for current architecture (2026-12-03)

**OWNER-APPROVED:** NATS is the selected messaging platform for the current Euryphos architecture. It is no longer merely the leading candidate. Do not replace it with EMQX, Kafka, Pulsar or a gRPC-only alternative without new owner approval.

DEC-052/DEC-053/DEC-085 settle the transport boundary: browser, administrator API and Setup HTTP surfaces use HTTPS; Agents use persistent outbound NATS over WSS/TLS; private Server-to-broker and broker-cluster links use native NATS/TLS. Core NATS handles transient live presence/events; JetStream carries durable instructions, acknowledgements and results; JetStream Object Store is the selected direction for chunked package content. SQLite remains authoritative for Euryphos application state.

Implementation work remains: NATS subject design, per-device authorization, JetStream stream/consumer topology, durable delivery, Object Store integration, TTL expiry and cancellation reconciliation, immutable policy revision references, flow control, reconnect behavior and realistic capacity tests. Alternatives remain reference material and should not distract from implementing the selected platform unless evidence demonstrates a concrete limitation.


---

# Owner decision update — instruction TTL and fleet-wide force cancellation (2026-12-03)

This section records the latest owner-approved instruction lifecycle behavior. It supersedes any earlier wording that left behavior after Agent receipt at delivery-TTL expiry undecided.

## Delivery TTL is not execution timeout

- Questions, Actions and Tasks retain their configured delivery TTL and separate result-retention TTL.
- Delivery TTL applies while work is pending delivery. If it expires before Agent receipt/acceptance, the Server expires that target delivery and removes or invalidates the pending JetStream delivery so it cannot be delivered later.
- The Agent independently validates the signed absolute expiry before accepting an instruction. This protects against stale broker messages, replay and cleanup races.
- Once an Agent has received/accepted the instruction before the deadline, delivery TTL expiry does not invalidate it, even if it has not started and remains locally queued. The Agent may execute/finish it and must return its output/result to the Server. The result is retained according to its separate result TTL.
- The precise receipt/acceptance boundary is an implementation contract to define and test.

## Force cancellation is a separate operator action

- The active instruction detail in the Console provides an authorized **Force cancel** control.
- A force cancellation applies to the instruction ID across all target devices currently executing it.
- The Server persists the cancellation request and publishes cancellation control through NATS. Connected Agents attempt to terminate the matching process and its managed child-process tree, then report the actual outcome.
- An Agent that is offline cannot receive the cancellation and may continue running the instruction. This is unavoidable while the endpoint is unreachable.
- The Server retains the cancellation request. On reconnect, the Agent checks outstanding force cancellations as one of its highest-priority operations, before accepting or starting ordinary queued work.
- The Agent uses its durable local execution journal to stop matching work still running, prevent matching work still pending from starting, and report work that completed while disconnected without rerunning it.
- The UI shows per-device outcomes such as cancellation requested, stopped, already completed, offline/pending reconnect and cancellation failed. A request is not proof of termination; only Agent confirmation establishes that the process stopped.
- Cancellation records remain available until affected Agents reconcile them. Exact tombstone retention, process-tree behavior per OS and retry/acknowledgment details remain engineering design work.

## NATS / JetStream responsibility

The Server's SQLite state is authoritative for instruction state, expiration and cancellation. JetStream does not automatically infer Euryphos TTLs or terminate work already delivered to an Agent. The Server owns pending-message expiry/cleanup and durable cancellation records. Agent-side expiry checks and reconnect-priority cancellation reconciliation are required safeguards. Removing a delivery message is not equivalent to canceling an instruction already running.

## Initial source review observations — not a completed audit

The main branch source has been inspected at a first-pass level. The following are confirmed from the files reviewed:

- cmd/euryphos-server/main.go is approximately 172 KB / 3,900 lines and contains the Server runtime, routes, schema initialization and substantial application logic. This is a strong refactoring candidate, subject to dependency mapping.
- cmd/euryphos-server/ui.go is approximately 88 KB and embeds the console UI in a large source constant. The UI structure and feature boundaries need a dedicated review.
- cmd/euryphos-server/main_test.go is approximately 150 KB / 2,800 lines and holds a large concentration of server tests. Test organization and coverage need review before moving implementation.
- internal/natsclient/client.go currently establishes a restricted loopback TLS connection and performs an authorized health-probe round trip. It is not yet a business-message client and does not use JetStream.
- internal/natsconfig/config.go renders a loopback-only broker configuration whose Master identity is authorized only for the health-probe subject. This is not the future Agent messaging/JetStream subject and ACL design.
- Server startup currently treats NATS as optional and opens the Master health-probe connection when enabled. Existing source comments and code constrain it to tls://127.0.0.1; remote broker connectivity and Agent-to-NATS messaging are not present in the reviewed code.
- Existing HTTP device enrollment, heartbeat, inventory and job APIs are present. The approved persistent Agent-to-NATS contract is therefore not yet implemented in the reviewed Server source.

These observations do not establish the complete status of all Server files or the companion Agent repository. Continue the audit before declaring any subsystem aligned or obsolete.

## Audit priority

The Implementation Backlog now begins with **P0 — Existing codebase rework against current requirements**. Audit both repositories first, create a file-level preserve/modify/replace/remove/missing matrix, then revise implementation sequencing based on verified dependencies and test evidence.


## Cross-repository source review — first-pass findings (2026-12-03)

The companion Agent repository was also inspected at source level. The Server and Agent currently share a transitional HTTP job protocol; the approved target is persistent outbound Agent-to-NATS WSS/TLS with Core NATS and JetStream responsibilities recorded in the owner decision register.

### Server findings confirmed from source

- The Server's main executable source file is approximately 172 KB / 3,900 lines. It contains startup, routing, schema initialization, device inventory, groups, jobs, audit and other application behavior. It should be decomposed by bounded responsibility after a dependency map and regression baseline are established.
- The console source is approximately 88 KB in one large embedded source constant in cmd/euryphos-server/ui.go. The intended Policies, Deployments, Results and Instructions areas are not yet represented as the approved product object model.
- The Server test file is approximately 150 KB / 2,800 lines and concentrates a large amount of test coverage in one file. Preserve coverage while reorganizing tests alongside implementation.
- SQLite schema initialization and upgrade logic are embedded in main.go. The current schema includes schema_migrations versions 1 through 16 and tables for devices, inventory, groups, users/sessions, jobs, job_targets and job_alerts. There is no evidence in the inspected schema excerpt of separate first-class Questions, Actions, Tasks, Policies, policy revisions, instruction cancellation records or JetStream delivery records.
- The current job API includes create/list/detail, per-device polling/claim, claim resolution and result reporting. The result endpoint accepts a terminal status named cancelled, but the inspected routes do not include a force-cancel endpoint or a Server-to-Agent cancellation control channel. Accepting a cancelled result is not a cancellation implementation. Job creation snapshots the current device membership of selected groups into job_targets.
- Current job target state and claim/lease recovery are useful reliability foundations, but they do not implement delivery TTL, cancellation controls or the approved NATS/JetStream business-message contract.
- The current NATS client is a loopback-only mTLS health-probe client. The broker configuration grants the Master identity access only to the health-probe subject. No JetStream stream/consumer/object-store integration or Agent business subjects were found in the reviewed NATS source.
- NATS is optional at Server startup today. The current implementation must not be represented as the approved Agent messaging architecture.

### Agent findings confirmed from source

- cmd/euryphos-agent/main.go contains the Agent's runtime cycle, HTTP transport, job polling, execution and result reporting in one approximately 35 KB source file.
- The Agent uses direct HTTP(S) for enrollment, heartbeat, inventory, job polling and result reporting. It does not yet connect to NATS.
- The current cycle sends heartbeat, reconciles a single PendingJob if one exists, otherwise polls the Server for the next job. There is no reconnect-priority force-cancel reconciliation.
- PendingJob execution state is now stored in an AES-256-GCM encrypted local SQLite journal, migrated from legacy JSON with conflict and missing-key fail-closed behavior. Separate claim-retirement tombstones are durable and reconciled before ordinary jobs. Force-cancel tombstones and cancellation handling remain unimplemented.
- The Agent now persists claim-retirement tombstones and reconciles them before ordinary queued work. These are not Force-cancel records. There is still no Force-cancel message handler, instruction-ID cancellation registry or process-tree termination implementation. Its current action runner uses context-bound command execution for service control.
- The current job timeout is a separate execution deadline. It must not be reused as or confused with delivery TTL.
- Current executable actions include inventory refresh and typed service control. Linux patch scan/install is implemented through apt-get, DNF and pacman; Windows/macOS patch execution remains open. General software install/uninstall is unsupported. Configuration apply, reboot, shutdown and Agent update remain unimplemented.
- Agent certificate/CSR and dedicated HTTP mTLS foundations exist, but do not satisfy the approved NATS/TLS Agent transport.

### Architecture and data-model implications

1. Preserve the existing device inventory, PKI, authentication, audit, group and job reliability foundations where tests and requirements support them.
2. Rework the generic jobs model into distinct reusable definitions and execution instances for Questions, Actions, Tasks and Policies. Keep a common execution/delivery substrate only where semantics truly match.
3. Add explicit per-target delivery/execution/result state, immutable instruction/revision identity, delivery expiry, force-cancellation state, Agent acknowledgements and cancellation reconciliation.
4. Ensure an instruction received/accepted by the Agent before expiry remains valid, including while locally queued, and is not stopped or discarded by delivery TTL expiry. Force cancel is a separate durable operator action.
5. **COMPLETE (bounded):** PendingJob execution state has moved from JSON configuration into encrypted local SQLite with crash-safe legacy migration and fail-closed recovery. **REMAINING:** extend the journal to instruction results, delivery TTL, Force-cancel tombstones, policy state and collected/exchanged data before claiming full offline execution/cancellation support.
6. The current Server embeds schema migration logic and migration version records. The earlier owner preference against a separate migration SQL file should be respected, but compatibility and preservation of existing local data must be assessed before deciding whether the in-code schema upgrade path is retained, simplified or replaced. Do not delete schema history or reset databases as part of an unreviewed refactor.

This is a source-level first pass, not a complete line-by-line audit or a test/CI qualification. Continue inspecting remaining packages, route handlers, platform-specific Agent providers, installer workflows, PKI/Setup, tests and CI before assigning final preserve/modify/replace/remove status.


## Additional first-pass cross-checks — Console, groups, enrollment and authorization

Further inspection of the Server routes, SQLite schema, embedded Console source and Agent platform providers confirms these additional gaps and foundations:

- The current Console navigation and route handling expose Overview, Devices, Groups, Jobs and Maintenance. The approved distinct Policies, Deployments, Results and Instructions sections, plus separate Questions/Actions/Tasks authoring, are not present as product areas.
- The current Console's Overview is fleet/device/audit focused. Device details expose normalized network, storage and service data, duplicate candidates and inventory history; these are useful foundations to preserve.
- Static and dynamic rule-based groups exist. Dynamic memberships are refreshed during group create/update flows. The inspected code does not provide LDAP/Active Directory/SCCM import, external-source synchronization or a scheduled group-sync worker.
- Job creation expands selected groups into job_targets at creation time. This is a one-time target snapshot; persistent policy-to-group assignment and background reconciliation for newly qualifying devices are not implemented.
- The current account model and database constraint support only admin and enroller roles. The authorization wrapper primarily requires an administrator session; granular per-capability permissions and user/group permission assignment are not implemented.
- Current enrollment accepts an administrator/enroller username and password, creates a device bearer token and marks the device pending approval. The Console exposes Approve/Revoke. This conflicts with the approved restricted shared-bootstrap flow, Server-issued device identity and no second manual approval after valid authorized enrollment.
- Historical source-audit note superseded by the DEC-052 correction: current main requires HTTPS, has no port-80/plaintext listener, and the Console no longer rewrites API requests to port 80. Retain only as history; do not treat it as a current defect.
- The Server schema includes a substantial device inventory model, duplicate-candidate tracking, merge operations, normalized network/storage/service/software inventory, inventory history and audit. Preserve these foundations while checking field completeness and collection freshness against the owner requirements.
- The Agent has Linux and Windows inventory-provider files. The Linux provider and Windows provider need separate field-by-field review against the complete hardware, OS, network, BIOS, battery and privacy matrix; the existence of both files is not proof of full platform coverage.
- General software install/uninstall actions are exposed in the legacy Server job allow-list, while the Agent reports those executors as not implemented. General application distribution is explicitly outside Euryphos scope; remove or redesign those legacy action surfaces during the product-model rework. Patch management remains a separate management capability and must not be conflated with general software distribution.
- The current Server/Agent generic job protocol has useful per-device claims, receive-lease recovery, execution heartbeats, terminal result handling and stale-job alert review. Preserve and adapt these reliability mechanisms where they fit the new instruction model; do not mistake them for TTL or force-cancel support.

These findings remain preliminary until all route handlers, group rule evaluators, auth/session paths, platform-specific inventory providers, installers and tests are reviewed.


## Repository inventory and validation architecture — first-pass review (2026-12-03)

GitHub main-branch tree inventory:

| Repository | Files | Go files | Other notable content |
|---|---:|---:|---|
| Euryphos Server | 177 | 142 | 8 Markdown files, 15 shell scripts, one embedded Setup HTML file, systemd and SELinux assets |
| Euryphos Agent | 27 | 17 | 2 Markdown files, one Linux installer, systemd service, Go CI/release workflows |

Large-file observations:
- Server: cmd/euryphos-server/main.go ~172 KB; main_test.go ~151 KB; cmd/euryphos-server/ui.go ~88 KB; cmd/euryphos-setup/ui.html ~185 KB; cmd/euryphos-pki/main.go ~47 KB; internal/pki/pki.go ~32 KB.
- Agent: cmd/euryphos-agent/main.go ~35 KB; inventory_linux.go ~19 KB; device_identity.go ~14 KB.
- Documentation is also oversized: Server Project Handoff ~315 KB, Implementation Backlog ~144 KB and System Lifecycle Flows ~78 KB. Agent Project Handoff ~142 KB. This creates a readability/continuity maintenance cost and should be considered in the documentation consolidation work, without deleting useful technical records before their content is mapped.

### Foundations to preserve pending deeper review

- The Server is Go 1.23 and uses modernc SQLite plus the NATS Go client. No Python runtime/dependency is present in the inspected module metadata.
- The Agent is Go 1.23 and currently has no third-party module dependencies. Its current source does not import a NATS client or SQLite driver.
- The Server CI workflow runs module metadata checks, Go tests, vet, shell/static safety checks, distribution/package fixtures, release packaging/provenance checks, a real NATS mTLS/subject-authorization health-probe integration test, and Server/PKI/Setup builds. It does not yet test JetStream business messaging, Agent-to-NATS transport, delivery TTL or force cancellation.
- The Agent CI workflow runs module metadata checks, installer syntax, Go tests/vet and Linux/Windows/macOS cross-builds. These cross-builds do not qualify macOS as a supported product platform; macOS remains deferred.
- The Setup application is deliberately workstation-driven and loopback-only, with remote administration over verified SSH. Its source is spread across focused workflow files for backup, upgrade, PKI, renewal, revocation and recovery. Do not collapse or replace these security-sensitive workflows without tracing their journals, approvals, recovery behavior and tests.
- The PKI helper and internal/pki package contain substantial role-specific identity, protected storage, certificate validation, revocation and activation logic. Treat this as a high-risk preserve-and-audit area, not an early cleanup target.
- NATS installation/configuration, mTLS health-probe, systemd hardening and SELinux confinement foundations are present. They establish a broker service foundation only; they do not implement the Agent messaging architecture or JetStream business behavior.

The next audit pass should map Setup/PKI workflows and test coverage, then review each Server route/schema/UI subsystem and Agent platform provider against the owner-approved matrix. The repository inventory is evidence for scope and refactoring priorities, not a complete audit result.


## PKI and certificate lifecycle correction — source implemented, remaining lifecycle open

The endpoint defaults mismatch is corrected on main:
- Endpoint device leaf lifetime defaults to 365 days via the separate endpoint issuance path; the generic internal-service leaf default remains 90 days.
- Server settings `pki.endpoint_certificate_lifetime_days` and `pki.endpoint_certificate_renewal_window_days` make the 365-day lifetime and 90-day renewal window customer-configurable.
- The renewal-staging handler reads the configured window at request time; boundary and customer-override tests cover the behavior.
- Server CI passed in [run 47199533937](https://github.com/gitarman94/Euryphos/actions/runs/47199533937), including Go tests, vet, packaging, NATS integration and Server/PKI/Setup builds.

Remaining: complete proof-of-possession activation, old/new certificate overlap, new NATS WSS/TLS connection verification, atomic cutover, old-certificate revocation/CRL publication and interrupted-rotation recovery. The Agent renewal attempt path still depends on its legacy HTTP cycle, and the current device mTLS HTTP path is Linux-only; these remain transitional foundations rather than the final cross-platform NATS identity lifecycle.

# Compliance-first refactoring directive — 2026-12-03

The immediate task is a source-backed compliance audit and correction of existing implementation, not expansion into new feature development.

Classify every finding as **FIX** (existing behavior contradicts an approved requirement), **COMPLETE** (partial implementation), **VALIDATE** (implementation exists but is not qualified), **DEVELOP** (capability is absent), or **DECISION** (owner input required). Keep the FIX list separate and ahead of the new-development backlog. Correct and test existing foundations before starting DEVELOPs. Preserve useful code and data until dependencies, security properties, migration/data-preservation needs and tests have been traced. Do not claim the audit is complete based on first-pass observations.

The current first-pass source findings in this handoff are starting evidence, not a finished compliance audit. Continue through all Server and Agent packages, runtime paths, config, database/schema, routes/UI, installers, platform-specific providers, PKI/Setup workflows and CI. Each finding must identify source evidence, requirement/decision, impact, dependencies, correction, and regression/acceptance test. Prioritize security and architecture contradictions before product/UI cleanup, then validate with CI and targeted integration/platform tests. New feature development begins only after existing implementation corrections are complete and qualified.

## Owner-approved Agent scheduling behavior

- Heartbeat and check-in intervals are configured in the Agent configuration file in seconds.
- The Agent setting random_stagger_seconds defaults to **600 seconds (10 minutes)**. Recommend **900 seconds (15 minutes) or more** for larger deployments. The Agent draws an independent cryptographic startup offset within this window.
- Each Agent draws one independent cryptographic startup/enrollment offset, establishing a distributed phase for subsequent routine check-ins without changing the configured interval. Failed cycles use bounded randomized backoff. Shared outages/restarts must not synchronize a fleet into a reconnect storm.
- Failed legacy cycles now use bounded exponential retry backoff with equal jitter. Apply the same independent load spreading to NATS reconnects, inventory and policy synchronization as those paths are implemented.
- Keep heartbeat, full inventory refresh and policy synchronization as separate schedules. Urgent server-originated messages use persistent NATS/WSS/TLS, not periodic polling.
- Existing cycle/inventory intervals remain seconds-based and retain their current compatibility defaults. Startup/retry scheduling tests passed in Agent CI [47202240587](https://github.com/gitarman94/Euryphos-Agent/actions/runs/47202240587). Periodic liveness/inventory/policy separation and fleet simulation remain unqualified.


## General software distribution boundary — source correction committed (2026-12-03)

The Server `createJob` allow-list no longer accepts `software.install` or `software.uninstall`. The Agent no longer treats those names as recognized protocol actions and returns `unsupported_action` if an older or external Server sends them. The installed-software inventory domain is unchanged. OS patch scan/install remain separate approved actions, but their Agent executors are not implemented.

Validation:
- Server CI [47200220923](https://github.com/gitarman94/Euryphos/actions/runs/47200220923) passed Go tests, vet, packaging, NATS integration and all builds/cross-builds.
- Agent CI [47200227800](https://github.com/gitarman94/Euryphos-Agent/actions/runs/47200227800) passed tests, vet, Linux build and Windows/macOS cross-builds.


## Agent implementation status update — 2026-12-03

- **Encrypted execution journal:** PendingJob is persisted in AES-256-GCM encrypted SQLite. Unix key file permissions are owner-only; Windows uses DPAPI. Legacy JSON migration, restart recovery, conflict detection and fail-closed key handling passed Agent CI [47201581587](https://github.com/gitarman94/Euryphos-Agent/actions/runs/47201581587).
- **Linux patch actions:** apt-get, DNF and pacman scan/install executors passed the same Agent CI run. Windows/macOS patch execution and Atomic Linux qualification remain open.
- **Agent scheduling:** random_stagger_seconds defaults to 600; startup offsets and bounded equal-jitter exponential retries are implemented and passed Agent CI [47202240587](https://github.com/gitarman94/Euryphos-Agent/actions/runs/47202240587).
- **Do not conflate claim retirement with Force cancel:** durable claim-retirement tombstones now block ordinary work until Server confirmation. Fleet-wide Force-cancel message handling, process-tree termination and cancellation outcome reporting are still missing.
- **Primary architecture blocker:** Agent still uses the legacy HTTP polling path; persistent NATS WSS/TLS business messaging and JetStream delivery are not implemented.


## DEC-052 HTTPS-only ingress — source correction complete (2026-12-03)

- Current `cmd/euryphos-server/main.go` requires `EURYPHOS_HTTPS_SERVER_NAME`, loads and validates the protected Master browser HTTPS identity before binding, defaults the application listener to TCP 443, and rejects port-80 listener addresses. It starts the browser/API/Setup routes only through a TLS listener; there is no plaintext compatibility listener.
- `cmd/euryphos-server/tls_runtime.go` validates the leaf identity, trust chain, validity and exact server-name SAN. Linux loads the protected identity from the PKI store. First-run self-signed browser identity support remains purpose-bound and fail-closed.
- Console/login JavaScript uses the current origin; regression tests reject port-80 URL rewriting. `tls_runtime_test.go` covers port-80 listener rejection and secure-origin behavior.
- Server CI passed in [run 47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868). The closed draft PR #51 was superseded; its needed source changes are already on main. Do not reopen or reapply that divergent branch.
- **Classification:** COMPLETE for the source-level HTTPS-only correction. VALIDATE remains open for Debian 13 clean install/upgrade, certificate replacement/recovery, reverse-proxy behavior and actual deployment firewall/service-account qualification.


## DEC-086 FOSS SBOM and vulnerability tooling — CI implementation (2026-12-03)

Both Server and Agent now have a pinned supply-chain CI script. Syft v1.57.2 and Grant v0.7.0 are downloaded from official Anchore releases; checksum-manifest digests are pinned and both archives and official release SBOM assets are verified. govulncheck v1.10.0 is installed from an exact Go module version. CI generates SPDX JSON and CycloneDX JSON source SBOMs, checks project and scanner release SBOMs with Grant against an explicit fail-closed permissive-license policy, and retains reports for 90 days. govulncheck produces a machine-readable JSON report; findings are report-only until baseline and waiver policy review. Tool code licenses are Syft/Grant Apache-2.0 and govulncheck BSD-3-Clause. The Go vulnerability database is CC-BY-4.0; attribution is required if its records are redistributed. CI has been triggered but is not yet validated until both workflows complete and license reports are reviewed.


## PR #57 integration-test correction — 2026-12-03

The current-head CI run exposed a real integration-test fixture defect after the Master NATS client began requiring an explicit broker SPIFFE allowlist: `TestConnectAndProbeAgainstPinnedNATSServer` constructed its test client without `BrokerIdentities`. Unit tests, `go test ./...`, `go vet ./...` and packaging had passed, but the real pinned-NATS mTLS integration gate correctly rejected the incomplete test configuration.

Corrected `internal/natsclient/client_integration_test.go` to supply the exact broker identity already used to issue the test server certificate: `spiffe://euryphos/integration-deployment/master-01/nats`. This changes only the integration fixture; it does not weaken production validation or relax the broker allowlist requirement.

Correction commit: `2e696e0c98ff35cdaef1c74a1d21892ce24cb1f2`. CI for this corrected head must complete before PR #57 can be considered validated. The branch remains 20 commits ahead of main and 0 behind; no upstream merge conflict is present.


## DEC-086 supply-chain gate correction — 2026-12-03

The first corrected PR #57 CI run passed the complete Go validation job, including the real pinned-NATS mTLS integration test, but failed the supply-chain job. The failure was in the license inventory construction: the script merged the Server's own Go modules with the transitive module graphs extracted from Syft, Grant and govulncheck into one synthetic source tree. Grant then reported 3,450 packages, including large numbers of packages with no discovered license metadata. This did not establish that the tools were non-FOSS; it made the product dependency gate conflate unrelated inventories and did not give a useful, attributable result.

**Correction committed:** `scripts/ci-sbom.sh` now stages only the exact modules selected by the Server's `go.mod` for the product dependency gate. Syft and Grant are checked independently against their checksum-verified official release SBOMs; govulncheck is checked against the SBOM generated from the exact pinned installed binary. Each inventory has a separate Grant report and remains subject to the same strict allow-list, with no unlicensed/unknown packages silently exempted.

The original official release SBOM downloads and checksum verification are retained. The product SPDX/CycloneDX reports and machine-readable govulncheck report are also retained. This is a correction to scan scope, not an approval of any license: if an individual scanner SBOM still contains unlicensed or unapproved packages, the gate must fail and those packages must be reviewed.

**Correction commits:** `bdaeec15705b7206f2a1dd5112af6a1524675788`, `21cbec37d2b69918ae0c30dab37a53789e7460f6`, `ee90879c8cb7ae0b4ea78281933b2ee8efed0c30`. Fresh CI is required; do not merge PR #57 until all separate inventory checks pass.


### DEC-086 follow-up — exact Go dependency inventory (2026-12-03)

The next CI run showed that copying dependency source repositories into a synthetic scan directory still pulled in their nested GitHub workflows, examples and unrelated manifests. The license gate now uses Syft's Go cataloger against the actual repository `go.mod`, with local Go module-cache license lookup enabled. The full repository SPDX/CycloneDX SBOMs remain unchanged and are retained separately.

The Go dependency SBOM includes the Euryphos root module, which is not a third-party dependency and has its own commercial-use license model. The Grant input is derived from that SBOM by removing only the single Euryphos root package and its relationships; the root package remains in the full SBOM. The script fails unless exactly one root package is present.

One transitive module, `c2sp.org/CCTV/age@v0.0.0-20240306222714-3ec4d716e805`, has no license file in its Go module subdirectory. The official C2SP manual states that code and data in the C2SP repository are BSD 1-Clause licensed. This exact package/version is recorded in `.github/sbom-license-overrides.json`; BSD-1-Clause was added to the explicit allow-list. The script requires the override to match exactly one package and writes both the declared and concluded SPDX license fields. Evidence: https://c2sp.org/-/manual

**Still pending:** fresh CI must prove the product dependency gate passes and separately evaluate Syft, Grant and govulncheck SBOMs. No scanner is accepted until its own SBOM passes the unchanged strict policy.


### DEC-086 follow-up — scanner dependency FOSS evidence (2026-12-03)

The first independent scanner-license scan correctly failed closed: Syft's Go module cataloger associated documentation, embedded license notices and generated data with several Go code packages, producing unknown LicenseRef values or unrelated documentation-license matches. It also surfaced FOSS copyleft licenses that the initial allow-list did not yet include.

This is not resolved by ignoring packages or relaxing the gate globally. The pipeline now records exact scanner, module and version overrides in .github/scanner-license-overrides.json. Each override includes its upstream evidence URL and rationale; the script requires exactly one matching package in the corresponding scanner SBOM before applying the code-license expression. Dependencies remain separately represented in the same scanner SBOM.

The reviewed set includes Apache-2.0, MIT, BSD variants, MPL-2.0, GPL-2.0-only/or-later, Unicode-DFS-2016, Unlicense/public-domain material and the documented SQLite/modernc third-party notices. CC-BY documentation matches are not treated as software-code licenses. The allow-list now includes the identified FOSS license families; unknown or non-FOSS licenses still fail closed. No package is ignored.

Still pending: fresh CI must prove both Syft and Grant dependency inventories pass the policy independently, then complete govulncheck. If additional scanner dependencies fail, review exact upstream evidence before adding any further override.


## Inventory/group refactor continuation — 2026-12-03

PR #57 has merged to main as `7d3836453ccd863d2ab890db4e0cb585b6369a12`. The inventory/group source-boundary refactor is being reapplied on top of that current main in PR #58 to avoid a divergent branch after the merge. The dynamic-group cleanup SQL now uses a correlated `devices` lookup; the empty-value regression test remains. PR #58 must pass fresh Go tests, vet, integration/build checks and the FOSS supply-chain gate before merge.

The former Agent TLS DEC-053/DEC-085 conflict is superseded by DEC-088. Standard DNS SAN + PKIX plus exact SPIFFE verification is required; `InsecureSkipVerify=true` remains prohibited.


## PR #58 validation correction — 2026-12-03

The initial PR #58 run failed from malformed Go string concatenation in the correlated dynamic-membership cleanup query; numerous later compile errors and govulncheck failure were cascades from that syntax error. The string construction is corrected. Dynamic rule predicates now explicitly reject blank/whitespace and SQL NULL attributes for all operators, including `ne`; regression coverage verifies clearing a value does not leave stale membership and does not match a not-equal rule. The corrected PR #58 head passed Go validation, Linux packaging, real NATS integration, Setup builds/cross-builds and the FOSS supply-chain gate in [run 47226328604](https://github.com/gitarman94/Euryphos/actions/runs/47226328604); PR #58 merged as `b60ed421b4f88140fa69d4a410d476b0bda4f91f`.


## Current verified implementation state — 2026-12-03

- PR #57 merged: `7d3836453ccd863d2ab890db4e0cb585b6369a12`. Master-to-NATS native TLS client supports the protected remote/private endpoint, SNI server name and exact broker SPIFFE identity allowlist; standard Go hostname verification remains enabled. Full Go validation, real NATS mTLS/subject authorization integration and FOSS supply-chain gate passed.
- PR #58 merged: `b60ed421b4f88140fa69d4a410d476b0bda4f91f`. Inventory and machine-group code extracted into focused files. Dynamic membership SQL is correlated to the `devices` row; blank/whitespace/NULL inventory values never match, including `ne`. Regression tests, Go validation, Linux packaging, NATS integration, Setup builds/cross-builds and FOSS supply-chain gate passed.
- These merges do not implement remote NATS listener provisioning, Agent WSS runtime, NATS clustering, JetStream durable workflows, remote SQL or arbitrary Setup topology placement.
Agent TLS implementation is blocked on DEC-088 engineering qualification (PQC toolchain, hybrid ML-KEM-1024, standard DNS + SPIFFE verification and real WSS proof), not an outstanding owner decision. `InsecureSkipVerify=true` is prohibited.


## Administrator-disable transaction guard — 2026-12-03

**Classification: FIX.** `disableUser` previously counted active administrators before opening its write transaction. Two concurrent disable requests could both observe multiple active administrators and then invalidate the last-admin invariant. The first write is now a single conditional SQLite `UPDATE` whose predicate includes the active-admin count. SQLite serializes that write before the count is evaluated, preventing two concurrent requests from both acting on the same stale count. Rejected requests are classified afterward without writing a success audit event. Added `TestDisableUserProtectsLastActiveAdministratorInsideTransaction` and `TestConcurrentAdministratorDisableLeavesOneActiveAdministrator`. Fresh CI is required before merge.

## Atomic administrator-demotion guard — 2026-12-03

**Classification: FIX.** Follow-up review of the account invariants found that changing the last active administrator's role to `enroller` used a transaction-local count followed by an unconditional update. Concurrent account changes could make that count stale. The role update now uses one conditional SQLite `UPDATE` that compares the expected account state and checks the active-admin count in the same write statement. Failed predicates are classified without writing a success audit event. Added `TestUpdateUserRoleProtectsLastActiveAdministrator` and `TestConcurrentDisableAndDemotionCannotRemoveLastAdministrator`; the latter races a disable against a demotion and verifies exactly one active administrator remains. Fresh CI is required before merge. The acting administrator ID is captured before target-session revocation, so self-demotion requests do not lose actor attribution in the audit record.

## Disabled-account password-reset guard — 2026-12-03

**Classification: FIX.** Password reset previously checked whether the target account was disabled before beginning its write transaction, then updated the password without repeating that condition. A concurrent disable could therefore race the preflight. The password update is now the first conditional write (`WHERE id=? AND disabled=0`); session revocation and success auditing occur only after that update succeeds. Added `TestPasswordResetRejectsDisabledAccountWithoutChangingCredential`, which verifies a disabled account's password hash is unchanged and no successful reset audit is written. Fresh CI is required before merge. The acting administrator ID is captured before session revocation, preserving audit attribution when an administrator resets their own password.


## Continuation checkpoint — 2026-12-05

- Current Server main after the account-transition fixes: `2c4023fb85fa6827d80d2ee39f45d445d7de3ab3`.
- Server CI run [47517895118](https://github.com/gitarman94/Euryphos/actions/runs/47517895118) passed both `validate` and `supply-chain`.
- PR #65 merged as `730a50b5f02ad8062d1b00a46c63f76e66c55a95`; disabled-account password resets now use a conditional first write.
- Follow-up fixes use a conditional first write for account enable, preserve actor attribution when an administrator disables their own account, and test that repeated enable requests do not create duplicate success audit events.
- Agent PR #13 remains draft and blocked: Go validation passes, but its FOSS supply-chain job fails. Its proposed `InsecureSkipVerify=true` verifier still requires explicit owner approval and must not be merged.
- Continue the source/specification audit and safe correctness work while advancing DEC-088 PQC implementation; no additional owner TLS decision is pending.


## Credential-backed operation race review — 2026-12-05

A source audit found that login and device enrollment verified credentials before opening their persistence transactions, but did not re-check the account state when persisting the resulting session or enrollment token. A concurrent password reset, account disable, or role change could win between those steps and still allow a fresh credential-derived capability to be created.

Commit `862e900fae8f28851668904311c5ad1c2f72b511` closes this gap: the current password hash is re-read and verified after legacy-hash upgrade, then a conditional account-state write is the first transaction statement before creating the session or enrollment record. The predicate requires the same hash, enabled state, and the applicable role. A focused regression test covers stale verifier rejection, administrator role loss, and valid enroller enrollment. CI run [47519170250](https://github.com/gitarman94/Euryphos/actions/runs/47519170250) was still running when this checkpoint was written; validation status must be refreshed before merge/release decisions.


## Audit query scalability checkpoint — 2026-12-05

Implemented keyset pagination for `GET /api/v1/audit` using `before_id` and `limit`, with `has_more` and `next_before_id` response metadata. Added exact actor ID and inclusive/exclusive RFC3339Nano time filters. Existing page/page_size pagination and scope/filter contracts are retained. The API rejects malformed cursors, malformed timestamps, and mixed cursor/offset pagination. Regression tests exercise a three-page result set, monotonic cursor progression, no repeated rows, actor/time filters, and invalid query combinations.

Code and tests are pushed to main in commit `14f095c0f011e8d5a80e70f2b89299c3fb22ae84`; Go validation and FOSS supply-chain CI are pending. The preceding credential-backed operation race fix is CI-qualified on commit `0de88fb0d052689a30c7621ed7629d0d0bb95488` (Go validation and supply-chain both passed).


## Inventory ordering integrity — 2026-12-05

A delayed/retried Agent inventory post could previously replace a newer category snapshot because ingestion always applied the request body regardless of its observation timestamp. The API now reads the current category timestamp inside the transaction and rejects older snapshots with HTTP 409 `stale_inventory_snapshot` before writing history or normalized inventory. A protocol regression verifies the newest payload remains current and no extra history row is written. This is per-category ordering; server-side heartbeat/receipt timestamps remain authoritative for connectivity.

## Device-list operator context — 2026-12-05

A focused Console improvement is under review on branch `feat/device-list-operator-context`: device search includes IP and hardware identity fields; the list surfaces hostname, IP, OS, directory, connection state, last-online and last-boot values. Internal database sequence is no longer the leading display column. API regression tests cover IP-based search and the additional list fields. Enrollment still has a known pending/manual-approval implementation mismatch against the owner-approved bootstrap flow; this change deliberately does not mask or silently alter that security boundary.


## Enterprise PQC and defense-contractor security — DEC-088 (2026-12-05)

The owner requires enterprise-class security with PQC as a product requirement. The target is CMMC Level 2 control coverage, Level 3-relevant safeguards where practical, and CNSA 2.0-aligned algorithms where the customer's contract/system category requires them. This is not a certification claim.

The new [Security and Cryptographic Baseline](SECURITY_BASELINE.md) defines TLS 1.3, hybrid P-384 + ML-KEM-1024, AES-256-GCM/SHA-384, ML-DSA-87 artifact signing, standard DNS SAN + exact SPIFFE verification, FIPS/CMVP provider requirements, protected key management and qualification gates. The previous DEC-085 no-DNS exception is superseded. `InsecureSkipVerify=true` remains prohibited. Server and Agent currently declare Go 1.23 and are not PQC-ready; toolchain upgrade and end-to-end TLS/provider qualification are outstanding.


## CMVP provider research checkpoint — 2026-12-05

The security baseline now records the active NIST CMVP Go Cryptographic Module v1.26.0 certificate #5581 and OpenSSL FIPS Provider 3.5.9 certificate #5586. The primary integration candidate is the Go-native module: its approved algorithms include AES-GCM, SHA2-384/512, TLS 1.3 KDF, ML-KEM and ML-DSA. The current pinned Go 1.27.4 toolchain does not yet carry the validated v1.26.0 snapshot; Go 1.27.5 is scheduled for 2026-12-08. After publication, update both repos to the patched toolchain, build the certified FIPS profile and verify embedded module metadata. Both certificates are Level 1 and have caveats; neither validates the Euryphos TLS protocol or application. The Go module policy also leaves hybrid key-establishment composition to the caller, and Debian 13 is not a listed tested environment. See [SECURITY_BASELINE.md](SECURITY_BASELINE.md), section 7. Do not make a FIPS claim from the module certificate alone.


**Debian 13 environment nuance:** the Go Cryptographic Module v1.26.0 CMVP #5581 policy lists Debian GNU/Linux 13 (Trixie), generic ARM64/AMD64, in its **vendor-affirmed** operational environments, not in the lab-tested OE table. The Proxmox CT host/hypervisor combination is not a tested configuration. Treat vendor affirmation accurately; qualify the exact deployment before any deployment-specific FIPS claim.


## PQC implementation checkpoint — 2026-12-05

**Merged:** PR #69 (enterprise PQC/security baseline) and PR #70 (Master-to-NATS hybrid TLS enforcement).

**Implemented and CI-verified:** Server Go module language floor Go 1.27.0 / pinned Go 1.27.4 toolchain; Master-to-NATS mTLS is TLS 1.3 only and offers exactly `tls.SecP384r1MLKEM1024` with no classical-only fallback. Standard PKIX/DNS verification, exact broker SPIFFE URI allowlisting, client mTLS identity and `InsecureSkipVerify=false` remain intact. The pinned real-NATS integration test verified the actual negotiated TLS version and hybrid key exchange, mTLS authentication, and NATS subject authorization. Full Server CI passed: module tidy, tests, vet, installer/deployment checks, release packaging, NATS integration, Server/PKI-helper/Setup builds and cross-builds, plus FOSS SBOM/license/vulnerability checks.

**Not complete:** Browser HTTPS, Setup/API TLS, Agent API mTLS, Agent WSS/NATS transport, NATS listener and cluster/gateway TLS, certificate/PKI algorithm migration, ML-DSA integration, signer/trust-key lifecycle, revocation/recovery, and performance/interoperability qualification. The Go standard TLS API does not allow TLS 1.3 cipher-suite pinning through `tls.Config.CipherSuites`; AES-256-GCM/SHA-384 enforcement remains a separate transport-stack/provider gate. Do not claim the complete CNSA 2.0 profile or production PQC readiness from the Master-NATS slice.

**ML-DSA implementation status:** Server PR #73 is merged and provides a Go-native purpose-bound ML-DSA-87 detached-signature primitive. Agent PR #19 remains a draft verifier/parser and has not yet merged. Neither side is integrated into live policy, instruction, update or release flows. Key custody, trusted-key distribution, rotation/revocation, canonical manifest schemas and replay/rollback controls remain open.

**FIPS path:** Go Cryptographic Module v1.26.0 / NIST CMVP #5581 is the leading native candidate; OpenSSL FIPS Provider #5586 remains secondary. Go 1.27.5 is scheduled for 2026-12-08 and must replace 1.27.4 after publication. Build against the exact certified module version and verify build metadata. Debian 13 Trixie is vendor-affirmed in the Go module operational-environment table, not independently lab-tested; the Proxmox CT/hypervisor combination still requires qualification. No FIPS claim is permitted from the certificate alone.


## ML-DSA-87 manifest-signing primitive — 2026-12-05

**Implemented on branch `security/mldsa87-manifest-signing-clean` (draft PR #73).** Added a Go-native FIPS 204 ML-DSA-87 detached-signature primitive. Signature context binds protocol version, artifact purpose (policy, instruction, update manifest, release manifest) and signer key ID. Verification requires the caller to provide the expected trusted key ID and purpose; envelope metadata cannot select a trust key. The package rejects non-ML-DSA-87 keys, unknown purposes, malformed envelopes, non-canonical base64, invalid signature lengths and empty/oversized manifests. Tests cover round-trip, tampering, cross-purpose reuse, wrong key IDs and malformed envelopes.

**Not integrated:** canonical manifest encoding/schema, trusted-key registry/distribution, signer key custody, key rotation/revocation, anti-replay/anti-rollback policy, release pipeline, policy/instruction delivery, Agent-side verification, HSM/KMS and FIPS runtime qualification. The primitive signs exact caller-provided bytes; it does not by itself make any live product artifact signed or trusted.

## Master NATS durability foundation — 2026-12-05

**Implemented on `feat/master-nats-reconnect-resilience`; CI pending.** The internal NATS service configuration now enables JetStream with persistent storage under `/var/lib/nats/jetstream`; the systemd unit provisions a private `nats` state directory. The Master client now retries a dropped established broker session indefinitely using NATS reconnect jitter rather than abandoning the connection after five attempts. Startup still requires an initial authenticated mTLS health-probe success, and health remains degraded while disconnected. This enables the broker's durable-storage capability but does not yet create Euryphos streams, consumers, Object Store buckets, business publishers/subscribers or Agent WSS transport. Stream/consumer topology and storage quotas remain unselected engineering details; the Agent-edge TLS verifier conflict remains blocked by the explicit owner policy and DEC-053.


## Master-to-NATS post-quantum TLS floor — 2026-12-05

The internal Master-to-NATS mTLS connection and NATS listener now explicitly require TLS 1.3 and the single `SecP384r1MLKEM1024` hybrid key exchange. The client sets `tls.Config.MinVersion` and `CurvePreferences`; the generated broker configuration sets matching `min_version` and `curve_preferences`, with no classical-only fallback. Configuration tests assert the broker-side policy. The pinned NATS 2.15.3 integration test must confirm runtime compatibility before this change is considered validated. This covers the current local Master-to-NATS link only; Agent WSS transport remains unimplemented and must adopt the controlled P-384 + ML-KEM-1024 profile when added.

## Agent crash outcome classification — 2026-12-05

**Implemented on the active enrollment/delivery branch; CI pending.** The Server result API now accepts the explicit terminal status `indeterminate`. The Agent reports `indeterminate`—not `failed`—when its execution deadline expires with an unknown side-effect outcome or it restarts with a persisted `starting`/`executing` claim. The encrypted local journal remains authoritative until the Server acknowledges the exact claim result; no interrupted action is automatically replayed. The Server stores the terminal state and audit event transactionally and aggregates it as completed-with-errors. This is not a force-cancel confirmation and does not claim the process stopped.

## Agent API mTLS post-quantum floor — 2026-12-05

The dedicated Agent API listener now requires TLS 1.3 only and the single `SecP384r1MLKEM1024` hybrid key exchange. Its Agent client transport enforces the same version and group, and integration/unit tests assert the profile. This applies to the dedicated device mTLS channel; the transitional HTTPS bootstrap/polling origin and browser HTTPS listener use the browser compatibility profile described below.

The browser HTTPS listener (including the transitional HTTPS bootstrap/API routes) also now requires TLS 1.3 and the browser-compatible `X25519MLKEM768` hybrid key exchange only; no classical-only fallback is configured. The controlled Agent mTLS listener and Master-to-NATS link retain the stronger `SecP384r1MLKEM1024` profile. Browser compatibility target is current Chrome/Edge/Firefox/Safari builds with standardized X25519MLKEM768 support; legacy clients and TLS inspection middleboxes without hybrid support will fail closed.

## SBOM and FOSS inventory deferred — 2026-12-05

SBOM generation, constituent-component inventory, FOSS license policy enforcement, and automated dependency vulnerability reporting are enterprise-release requirements, not active development CI gates. The existing `scripts/ci-sbom.sh` and related policy material are retained for later completion and qualification. Reintroduce the pipeline before production release and corporate procurement/security review. Current CI remains focused on application tests, static analysis, secure packaging, provenance checks, and supported builds.


## Dedicated Agent API mTLS listener activation — 2026-12-06

Server branch `feature/activate-dedicated-agent-mtls-listener` implements Setup-controlled activation and recovery for the existing dedicated Agent API mTLS listener.

- Uses the pre-existing protected PKI slot `service=agent, purpose=internal_service_server`. The activation request requires exactly one DNS SAN and an exact installed leaf SHA-256 fingerprint.
- Validates the installed server identity, trusted chain and current CRL before changing configuration.
- Validates a separate IP/wildcard listen address and forbids port 80 or collision with the HTTPS listener.
- Writes `EURYPHOS_AGENT_MTLS_ENABLED`, listener address, DNS identity, deployment ID and node ID to the protected Server environment.
- A root-only activation journal retains the exact previous environment bytes and systemd state. Systemd runs `recover-agent-mtls-activation --pre-start` before Server startup.
- After restart, Setup requires a real TLS 1.3 / P-384 + ML-KEM-1024 mTLS handshake using an ephemeral in-memory endpoint certificate issued from the protected internal CA and checked against the current CRL. It is not inserted into device inventory.
- A failed post-restart health/handshake check attempts to restore the exact previous environment and service state; incomplete recovery leaves the protected journal in place.
- Setup UI offers dedicated Agent service identity selection, fingerprint confirmation, activation and recovery.

This remains under CI review and requires clean Debian 13 / Proxmox CT qualification. It does not implement persistent Agent WSS/NATS transport or replace the transitional restricted HTTPS enrollment path.

## Loopback NATS WSS listener foundation — 2026-12-06

**Implemented on branch `feature/server-nats-wss-listener-foundation`; Server CI run 47683573564 passed.**

- The rendered NATS configuration retains native Master-to-NATS TLS on `127.0.0.1:4222` and adds a separate WebSocket-over-TLS listener on `127.0.0.1:4223`.
- WSS uses the existing dedicated NATS server identity and protected trust bundle; mutual TLS client certificate verification and URI-to-user mapping are mandatory.
- WSS requires TLS 1.3 and only the P-384 + ML-KEM-1024 hybrid group. The endpoint is loopback-only; public binding, DNS certificate identity, load balancing and external broker placement are deliberately not enabled by this increment.
- Existing static NATS authorization remains unchanged: only the Master service identity can publish/subscribe to the health probe subject. Device certificates do not receive bootstrap or device subjects from this configuration.
- Setup's NATS configuration receipt reports the WSS bind address and explicit loopback-only exposure.
- SELinux policy lifecycle now accounts for both NATS listener ports (4222 and 4223), with the same dedicated NATS domain and loopback-only interface boundary.
- The pinned NATS 2.15.3 integration test now exercises the real WSS HTTP Upgrade and NATS protocol, mTLS client authentication, authorized health-probe round trip and negotiated TLS 1.3/P-384+ML-KEM-1024 group.
- CI passed Go tests, vet, installer/deployment adapter checks, SELinux lifecycle tests, release packaging, real NATS native-mTLS and WSS integration, all builds, SBOM generation, FOSS license policy and vulnerability reporting.

**Not complete:** this is a loopback-only transport foundation, not Agent enrollment or management messaging. No Agent bootstrap auth-callout, NATS account-key signer, restricted request/reply authorization, per-device subject ACL, durable business streams/consumers or public WSS listener exists yet. Agent PR #23 adds the client-side WSS security primitive but does not switch the runtime away from HTTPS polling. The next required Server increment is an authenticated NATS auth-callout/authorization service that grants only the requesting Agent's scoped reply inbox during bootstrap and per-device subjects after certificate enrollment. External WSS exposure requires a separate DNS-SAN certificate/provisioning and routing qualification. Debian 13 / Proxmox CT qualification remains open.
