# Euryphos Product Manual

**Status:** early development; this manual describes the current Server Console and Maintenance implementation. It is not a production-readiness claim.

This manual explains the operator-facing application, the purpose of each area, the actions administrators can perform, and how device information and management work move through Euryphos. Engineering implementation status and detailed component flows are maintained in the technical references.

## Read this first

**Euryphos has three operator areas and one endpoint service:**

| Area | Use it for |
|---|---|
| **Console** | See devices, inventory, groups, jobs and results |
| **Maintenance** | Manage Server accounts, database, certificates, settings and audit |
| **Setup** | Install, inspect, upgrade or recover the Server from an administrator workstation |
| **Agent** | Collect endpoint information and perform supported local actions |

~~~mermaid
flowchart LR
    Admin["Administrator"] --> Console["Server Console"]
    Admin --> Maintenance["Server Maintenance"]
    Admin --> Setup["Setup workstation"]
    Console --> Master["Euryphos Master"]
    Maintenance --> Master
    Setup -->|"Verified SSH"| Master
    Master <-->|"Durable records"| DB[("Local SQLite")]
    Agent["Agent on each endpoint"] -.->|"Target: NATS/WSS/TLS · TCP 443"| NATS["NATS broker tier"]
    NATS -.->|"Commands and results"| Master
~~~

**Maturity:** Euryphos is in early development and is intended for development and controlled testing. The approved architecture uses persistent outbound NATS over WSS/TLS connections from Agents to the NATS broker tier. NATS remains the connection switch; Agents do not hold their fleet connection in the Master HTTP process.

**Find a task quickly:** use the Console for fleet work, Maintenance for Server administration, and Setup for host-level deployment or recovery. Use the lifecycle reference only when you need to understand internal system behavior.

## 1. Product layout

Euryphos has three distinct operator surfaces:

| Surface | Where it runs | Purpose |
|---|---|---|
| **Server Console** | Browser, connected to the Euryphos Master over HTTPS | Fleet visibility, device records, groups, jobs and results |
| **Server Maintenance** | Browser, within the authenticated Console | Accounts, database operations, certificates, settings, deployment status and audit |
| **Euryphos Setup** | Administrator workstation | Install, inspect, upgrade and recover Euryphos server components through verified SSH |

The Agent is a separate program installed on managed endpoints. The Master does not install the Agent on Windows or Linux endpoints and does not grant local root/Administrator privileges. Deploy the Agent through the endpoint software deployment method already used by the organization.

## 2. Server Console

### 2.1 Overview

The Overview page gives a fleet-level snapshot:

- **Managed devices:** registered device records.
- **Online:** devices seen within the configured Server heartbeat grace period.
- **Offline:** previously connected devices outside that grace period.
- **Machine groups:** available static and dynamic groups.
- **Recent audit activity:** recent recorded actions and authentication/administration events.
- **Quick actions:** shortcuts to Devices, Groups and Jobs.

Online means recently observed by the Server. It does not mean that every inventory field is fresh or that every management action is supported on that endpoint.

### 2.2 Devices

The Devices page is the central endpoint inventory.

**Device list**

The list is paginated and supports searching by hostname, IP address, serial number, manufacturer, model, operating system and directory attributes, with filters for enrollment and connection state. It shows hostname, IP address, operating system, distribution, directory, connection state, last online time and last boot time. Select a hostname to open its device record.

**Device details**

The detail page displays stored device attributes and the latest available inventory. Secret values such as the device token hash are not shown. Available inventory is grouped by category, with observation timestamps.

Current inventory categories are:

- **System:** operating system, host and machine attributes collected by the Agent.
- **Network:** available network interface and address information.
- **Storage:** detected storage devices and capacity information.
- **Services:** discovered operating-system services.
- **Installed software:** software inventory reported by the Agent.

The exact fields depend on the Agent platform/provider, endpoint permissions and the data available from the operating system. A missing field is not proof that the device lacks that component.

**Inventory history**

The device page lists recent inventory snapshots by time and category. This is a record of collected snapshots, not a continuous performance time series.

**Refresh inventory**

The page can request an inventory refresh through a Server job. The job must still be delivered to the Agent and executed successfully. A queued refresh is not proof that the endpoint has refreshed.

**Duplicate review and merge**

Euryphos identifies potential duplicate or stale device records for review. An administrator selects the canonical device when records need to be combined. Supported history and relationships are preserved as part of the merge.

**Enrollment and revocation**

An Agent is installed on the endpoint and establishes its device identity through authorized enrollment. Once enrollment succeeds, the device is available in the fleet without a separate manual approval step. Revocation is an explicit security action that disables the device identity and prevents subsequent authenticated communication.

### 2.3 Groups

Groups are optional collections of connected devices. A device is part of the fleet whether or not it belongs to a group. Groups make it easier to select target devices for policies, information queries/questions and tasks/actions; group membership does not itself grant permissions.

- **Static groups:** an operator maintains membership by adding or removing devices.
- **Dynamic groups:** membership is calculated from device attributes using configured rules.
- **Group editing:** update the collection name, description, membership or dynamic rules.
- **Group inventory refresh:** request an inventory refresh for the devices currently matching the group.

Dynamic group membership can change when device attributes change. Jobs created against a group retain their target snapshot/history, so later membership changes do not rewrite an earlier job's targets.

### 2.4 Jobs and instructions

Jobs represent typed operations requested by an operator and targeted at one or more devices or groups.

A job record and its per-device execution records expose the operation's status and result. The system distinguishes queued, claimed, running, completed, failed and uncertain/indeterminate states where applicable.

**Important:** creating a job does not execute it. The Agent must be online, authorized, capable of the requested action and able to report its result. An accepted or queued job must never be presented as a successful endpoint change.

**Job alerts**

The Jobs page includes alerts for executions requiring operator attention:

- **Acknowledge review:** record that an operator has reviewed an open alert.
- **Mark indeterminate:** close the alert as indeterminate when the outcome cannot be established.
- **Retry safely:** shown only when the Server's retry rules allow a retry. A retry is not offered for every uncertain or side-effecting operation.

Use the per-device execution details to distinguish a Server-side dispatch problem from an Agent executor failure.

**Current executor boundary**

Inventory refresh and limited service-control operations have initial implementation. Patch installation, general software deployment, desired-state configuration, arbitrary command execution, reboot/shutdown and many privileged system operations are not complete. The UI must not imply that a queued operation is supported merely because it can be represented as a job.

## 3. Agent installation, enrollment and communication

### 3.1 Installation responsibility

Install the Agent on each endpoint independently using the organization's approved deployment tooling. Examples include Group Policy, Intune, software distribution platforms, configuration-management tools or a local administrator/root-driven installation.

Run the installation with the local operating-system privileges required to create and start the Agent service. After installation, the Agent starts independently and establishes its connection to the assigned Euryphos broker.

The Agent maintains a persistent outbound NATS connection over WSS/TLS on TCP 443 (DEC-053/DEC-085) to its assigned broker cluster and subscribes to its device-scoped subjects. The Master publishes jobs, commands and policy updates through NATS and receives Agent heartbeat, inventory, telemetry, acknowledgements and results through the same broker. Newly assigned policies, administrator information requests and urgent commands are pushed to connected Agents immediately. Scheduled check-in reconciles requests, policy revisions, certificate status, device facts and queued results. When a policy revision changes, the Agent downloads and validates it, stores/activates it in encrypted local SQLite, and runs it immediately. If no revision changed, the Agent evaluates its locally stored policy set according to each policy's triggers.

The Agent verifies the NATS broker certificate using standard PKIX chain, validity, ServerAuth EKU and DNS hostname/SAN verification against the configured broker endpoint, then independently requires the exact provisioned SPIFFE URI. SNI identifies the intended broker endpoint and must match its DNS SAN. The Agent presents its individual device certificate for mutual TLS. `InsecureSkipVerify` is prohibited. The broker trust root is dedicated to NATS server certificates and is not the browser HTTPS CA. Each Agent presents its individual device certificate for mutual TLS.

**Agent transport:** WSS (WebSocket Secure) begins with an HTTPS-style HTTP Upgrade, then maintains a persistent, encrypted, full-duplex connection carrying the NATS protocol. It is not an ordinary HTTPS API request. Private Master-to-NATS and broker-to-broker links remain native NATS/TLS. An optional external L4 load balancer may inspect SNI and distribute new Agent connections across healthy NATS nodes behind one stable public NATS URL. The NATS path must pass TLS through unchanged; the load balancer must not terminate/re-originate Agent TLS or replace the broker identity. Each Agent is provisioned with the explicit set of broker SPIFFE identities permitted for its deployment.

### 3.2 Enrollment and identity

The Agent installer provisions the public NATS trust chain, XML configuration and reusable shared bootstrap credential. The same enrollment path supports Configuration Manager/software distribution, manual installation and non-domain-joined endpoints, without a Configuration Manager-to-Euryphos API integration or per-machine secret delivery. The current transitional HTTPS enrollment endpoint accepts the credential in a bearer header; the Server reads it from `EURYPHOS_AGENT_BOOTSTRAP_TOKEN` in its protected environment file. The configured value must contain 32–256 characters. An unset value disables enrollment, and invalid credentials are rejected and audited. Never place the credential in URLs, logs, or the Agent's persistent configuration.

The package credential is extractable and is restricted to first enrollment. It authorizes the creation of a new device identity and receipt of the response associated with that enrollment request. It does not authorize normal device communication, fleet-data access, commands to other devices or Agent-to-Agent communication.

After the Server validates the bootstrap request, it assigns the permanent Euryphos device UUID and creates the device as approved in the same SQLite transaction as its enrollment audit event. The Agent generates its private key locally and submits a CSR bound to that UUID. The Server validates the CSR and issues the endpoint's individual X.509 certificate. The private key remains on the endpoint. No separate manual approval step is used. The current HTTP polling path still returns a per-device bearer credential as a transitional mechanism; that credential is distinct from the shared bootstrap secret and is not the approved normal NATS identity. It will be retired when the NATS Agent message path is complete.

### 3.3 Device identity

Each endpoint has a permanent Server-assigned Euryphos UUID. Its individual X.509 certificate uses that UUID as the cryptographic identity. The hardware serial number, or best available stable hardware/platform identifier, is included as a signed device attribute. The certificate also has its own separate CA-assigned serial number.

The Agent uses its individual certificate for normal NATS WSS/TLS mutual-TLS authentication. The Server and broker authorize the Agent only for that device's identity and assigned work. Private keys are generated and retained on the endpoint; CA private keys remain under Server control.

### 3.3a Check-in staggering and fleet load

The Agent XML configuration includes a client-side check-in stagger window and startup/reconnect jitter. This spreads routine synchronization and reconnect activity across time. The same schedule should be stable per Agent where practical, rather than making the whole fleet choose the same random delay after every restart.

A stagger window smooths peak traffic; it does not reduce the average work required by a given check-in interval. NATS and the Server also need bounded queueing, backpressure and controlled bulk policy download/application. New-work notifications remain immediate, while large non-urgent rollouts may be paced. Exact ranges and defaults must be set from measured fleet load, not guessed.

### 3.4 Agent certificate renewal

The Server configures the endpoint certificate lifetime and renewal eligibility window. The owner-approved defaults are a 365-day certificate lifetime and a 90-day renewal window; both are customer-configurable. The Agent checks renewal eligibility at least daily and when it establishes a new Server connection.

Renewal is automatic. The Agent stages a replacement key and certificate, proves possession of the new private key, and establishes a new NATS WSS/TLS connection using the replacement certificate. The previous certificate remains usable until the new connection has been verified. Only then is the previous certificate retired and its revocation published.

### 3.5 Agent check-in and policy lifecycle — target behavior

The Agent keeps its outbound NATS WSS/TLS connection established. At the configured logical check-in interval, it synchronizes:
- Server information requests awaiting execution and their results
- newly assigned or revised policies
- certificate renewal eligibility/status
- the default core device-information payload
- queued acknowledgements, task output and other locally persisted results

The Agent also reports relevant changes to core device facts without waiting for the next scheduled check-in. Newly assigned policies, administrator information requests and urgent commands are pushed over NATS immediately; the scheduled check-in is reconciliation, not the gate for new work.

The Agent persists policy state and information it collects or exchanges in its own encrypted local SQLite database. Policies are maintained on the Server and can target individual devices directly or optional groups. The Agent compares assigned policy revisions with its local records, validates and activates changed revisions, then immediately evaluates each newly accepted revision. Existing policy revisions continue to be evaluated according to their service-start and system-event triggers. Policies may explicitly skip service-start execution. Actions run with the service identity or logged-in user context appropriate to the operation.

## 4. Server Maintenance

Maintenance contains administrative and operational tasks for the Server itself. It is not the fleet device-management area.

### 4.1 Accounts & access

The current local account model has two coarse roles:

- **Administrator:** server and fleet administration.
- **Enroller:** restricted enrollment role; it is not a second full administrator role.

An administrator can create accounts, change non-primary account roles, reset passwords, disable or re-enable accounts, and review status and last sign-in information. The primary administrator has additional protection and cannot be disabled or demoted through the ordinary account controls.

Disabling an account revokes its active sessions. Re-enabling it permits authentication again according to the assigned role.

Fine-grained RBAC, delegated device/group scopes, MFA, SSO and enterprise directory integration are not complete.

### 4.2 Change password

An authenticated user can change their own password by providing the current password and a new password. The current UI enforces a minimum new-password length of 15 characters. A successful change signs out active sessions, requiring a fresh login.

### 4.3 Database maintenance

The Database Maintenance page exposes operational inspection and controlled maintenance for the local SQLite database.

- **Database status:** inspect database file and WAL usage and the reported database health.
- **Integrity checks:** run read-only database integrity and foreign-key checks.
- **Optimize:** run SQLite optimization and a passive WAL checkpoint. This is not a full VACUUM operation.
- **Create verified backup:** create a server-managed backup and verify it before cataloguing it as a verified backup.
- **Backup list:** inspect available verified backups and their metadata.
- **Delete backup:** deletion requires the explicit safeguards shown by the UI, including confirmation that an off-host copy exists. Keep an independent copy outside the Server host.

The live SQLite database is local to one host. Do not put it on NFS, SMB or another shared network filesystem and do not let multiple Masters open the same file.

Restore is a host-level operation with pre-restore validation and recovery safeguards. Use the supported Setup/host workflow; do not replace the live database file manually while the service is running.

### 4.4 Certificates and trust

The certificate inventory shows public certificate metadata and validation state, including identity, issuer, validity period, fingerprint and applicable CA/CRL information.

Private keys are not displayed. A certificate shown as valid is not necessarily the certificate currently active in a service. Expired, not-yet-valid, stale, missing or invalid trust material must be investigated.

The current Console view is for inspection. It does not itself issue, replace, renew, rotate, revoke or delete certificates. Those operations use separate protected PKI and Setup lifecycles; several renewal, activation and recovery steps remain incomplete.

### 4.5 Server settings

Settings are grouped by category and show the current value, default, description and last update.

Only settings explicitly connected to runtime behavior are editable. Values marked **Planned** are read-only and are not active runtime controls. Environment overrides are shown as such and must be changed on the host using the named environment variable. The UI does not expose bootstrap secrets or private keys.

Do not assume a persisted setting changes behavior unless the UI identifies it as editable and connected to an active runtime consumer.

### 4.6 Deployment status and Setup handoff

Deployment Status displays the Master-held deployment manifest, including deployment identity, profile, recorded nodes, roles, component state and version observations.

For an existing deployment, Maintenance can generate a short-lived, single-use handoff code for the separate workstation Setup application. The Setup workstation connects to the target host using verified SSH host identity and redeems the code through the Server. The code is scoped to the handoff and does not contain SSH credentials or private keys.

Setup manages Euryphos components; it does not upgrade Debian or another host operating system. Master, SQL and NATS are independent deployment components and may be co-located or separated in any supported combination. Current Setup implementation still installs Master with local SQLite and optionally one local NATS node; remote SQL, remote NATS, multi-node orchestration and load-balancer provisioning are not yet supported.

### 4.7 Maintenance audit

The Maintenance audit view lists recorded account, authentication, Server configuration, PKI/Setup and database-administration events. Use it to investigate who performed a recorded administrative action and its outcome.

The current audit feature is not a claim of immutable or externally retained audit storage. Tamper-evident audit, SIEM export, long-term retention and alerting need further implementation.

## 5. Euryphos Setup

Setup is a separate workstation-run administrative tool. It is not a background service on every managed endpoint and it is not the Agent.

Its current responsibilities include the implemented Server install, inspection, upgrade, maintenance/recovery and deployment operations. It connects to target hosts using verified SSH and applies changes through host-side operations. It journals work so interrupted operations can be inspected before recovery.

Setup's full product responsibility is to manage the complete Euryphos Server stack across its servers. That includes server-to-server certificate issuance/replacement, service start/stop/restart, stack-wide settings, coordinated Euryphos version updates and server reboots. The exact supported cluster topology, node discovery, rolling-operation order, availability behavior and recovery after a partial multi-server change remain open design decisions. Do not mistake the current single-host Setup foundation for completed cluster management.

For an existing deployment, the operator generates a one-time handoff code in Maintenance and redeems it from Setup. SSH host-key verification remains mandatory. Setup must not bypass host identity checks or copy administrator private keys between machines.

The HTTPS ingress workstream is [PR #51](https://github.com/gitarman94/Euryphos/pull/51). It includes the Setup health, bootstrap, inspection, handoff and PKI receipt migrations to CA-verified HTTPS. The branch has been reconciled with `main` and GitHub reports it mergeable. Final-head CI is running; Debian 13 clean-install and upgrade qualification remain.

## 6. Security and trust boundaries

- **Administrator:** authenticated browser session and role-based permissions control Console and Maintenance actions.
- **Agent identity:** every endpoint uses its own Server-issued device certificate for normal NATS WSS/TLS communication.
- **Bootstrap:** the package-shared credential is restricted to initial enrollment and is not a normal Agent identity.
- **Device scope:** an Agent reports its own data and executes only work assigned to its device identity. Group membership selects targets; it does not grant permissions.
- **Setup:** verified SSH host identity and a short-lived one-time handoff protect existing-deployment operations.
- **Database:** Server-owned SQLite stores authoritative fleet and application state. Each Agent uses its own encrypted local SQLite database for locally persisted data and policies.
- **Transport:** administrator and Setup HTTP surfaces use HTTPS. Agent communication uses persistent outbound NATS over WSS/TLS on TCP 443.
- **PKI:** certificates have role-specific purposes and protected private keys. Public certificate metadata may be displayed; private keys must not be exposed.

## 7. Fleet management model

### Connected devices

Each successfully enrolled endpoint appears as a device in the fleet. Its identity, presence, inventory, software and hardware information are managed as an individual device record.

### Optional groups

Groups are named collections that simplify target selection. They can be maintained through explicit membership or rules based on device attributes. A device can be targeted directly or through any group that contains it.

Groups are used to target:
- **Policies:** server-authored instructions that evaluate endpoint state and enforce desired configuration.
- **Information queries/questions:** requests for system facts, configuration details and diagnostic information.
- **Tasks and actions:** requested endpoint operations, including inventory refresh and supported management actions.

Group membership does not replace administrator permissions or per-device authorization. The system records which devices were selected for a task and reports each device's result.

### Result and audit history

Management work is tracked per device. Operators can review whether work was queued, received, running, completed, failed or left with an uncertain outcome. Administrative and endpoint actions produce correlated audit and result records.

## 8. Where to find the technical detail

- [Component lifecycle reference](SYSTEM_LIFECYCLE_FLOWS.md) — separate runtime/operational diagrams for the Server, Agent, database, NATS, ingress, Setup, jobs, PKI and deployment.
- [Certificate renewal flows](CERTIFICATE_RENEWAL_FLOW.md) — server and endpoint certificate staging/activation/recovery boundaries.
- [Project handoff](PROJECT_HANDOFF.md) — architecture decisions, source facts and continuation state.
- [Implementation backlog](IMPLEMENTATION_BACKLOG.md) — implementation work, milestone sequencing and acceptance criteria.


## Policy authoring and management direction

**Product direction; implementation status must be checked against the backlog.**

Euryphos separates persistent **Policies**, temporary **Instructions**, **Deployments** and **Results**.

- **Policies** are long-lived definitions. Once installed, an Agent keeps evaluating, reporting or enforcing the policy until the Server directs its removal.
- **Instructions** comprise Questions, Actions and Tasks. They are temporary work items with configurable delivery TTLs.
- **Deployments** record the act of targeting and distributing a particular immutable revision to devices or groups.
- **Results** record per-device execution/check/remediation outcomes and feed device-level and aggregate views.

The owner-approved initial policy workflow is: author; save to Euryphos Server; choose a deployment group; deploy; Server distributes; Agent verifies and applies; Agent reports results. Devices can belong to multiple groups. Groups may be manually maintained, rule-based, or sourced from LDAP, Active Directory and SCCM collections.

### Authoring experience

The intended product direction is an integrated authoring environment inside the administrative UI, with code editing, saving and deployment in the same product. Native platform components must support PowerShell, Windows CMD, Linux commands/scripts and macOS commands/scripts. The exact Euryphos package format and whether it includes a higher-level orchestration language remain open. A VS Code extension is a later enhancement, not a prerequisite.

### Package transfer and trust

The approved direction is to carry chunked policy/instruction package content through JetStream Object Store over the Agent's outbound NATS WSS/TLS connection. Use JSON metadata/manifests and immutable object identifiers for exact revisions. The Agent must obtain the complete package, validate its digest and digital signature, and only then execute it. Failed or incomplete downloads are retried automatically by the Agent. Unsigned instructions are not trusted. Package manifest, archive format, size limits, resumability and retention remain engineering details.

**Important architecture constraint:** Agents initiate outbound NATS WSS/TLS connections on TCP 443. Do not create a direct inbound Server-to-Agent HTTPS connection or bypass the approved broker path.

### Expiration and retention

Questions, Actions and Tasks have configurable delivery TTL and result-retention TTL, each from 5 minutes through 10 days, configurable in minutes, hours or days. Undelivered temporary work expires when its delivery TTL elapses. Persistent Policies do not expire on that schedule; they remain installed until explicitly withdrawn.

### Operator views

The intended UI keeps Policies, Deployments, Results and Instructions distinct. Device details show deployed policy health and instructions targeting that device. The Policies view aggregates policy health across devices. The Instructions view aggregates instruction runs and opens a per-device execution breakdown. Exact status names and transitions are not yet finalized.

### Scope boundary

Euryphos is not a general software distribution platform. Application deployment and bulk software distribution remain the responsibility of dedicated tools such as SCCM. Policy scheduling and staged rollout are future possibilities, not initial implementation requirements.

For the complete numbered owner answers and open design questions, see [Owner Decisions and Open Questions](OWNER_DECISIONS_AND_OPEN_QUESTIONS.md).


## Latest owner decisions: action approval, execution and live group policy assignment

**Product requirements; implementation status must be checked separately.**

### Actions and Tasks

The accepted object model is Question (collect/evaluate), Action (perform an operation), Task (combine Questions and Actions), and Policy (persistent validation/remediation definition).

Each Action/script definition can specify whether approval is required. Harmless actions may run without approval; sensitive operations such as broad fleet reboots can require a gate. The actual approver workflow (second-person approval, step-up MFA, or both) is not yet selected. Email can notify an approver; the approval itself must be authenticated and auditable.

### Policy behavior

Policy code determines whether it validates only or validates and fixes. It can include preconditions that must pass before remediation is allowed. There is no universal product-level Report/Enforce/Manual mode selector.

### Execution and logs

The Agent runs as root on Linux/macOS or SYSTEM on Windows by default. User-context execution must be requested explicitly by an instruction. Task execution supports stop-on-error or continue-on-failure; exact scope/default remains open. Default logs capture lifecycle and relevant errors but do not dump every command's output. Verbose output capture is an optional Agent setting.

### Signing and offline operation

Signing certificates are administered through Server Settings > Certificates. Agents retain trusted public verification material locally so an installed/cached signed policy can be verified and run while offline, subject to the policy's validity and local state.

### Group synchronization and policy reconciliation

Groups synchronize on a configurable schedule and offer a manual Sync now action. One hour is a suggested default only. A persistent Policy assigned to a group remains assigned to that group; the Server periodically reconciles membership changes and automatically delivers the active Policy revision to newly matching devices without requiring another manual deployment.

What happens when a device leaves a policy-target group remains an open product decision.

### Transport status

DEC-052 requires HTTPS for browser, administrator API and Setup HTTP surfaces. DEC-085 selects persistent outbound NATS over WSS/TLS for Agent management traffic on TCP 443; private Server-to-broker and broker-cluster links use native NATS/TLS. Core NATS handles transient presence/events; JetStream carries durable instructions, acknowledgements and results; JetStream Object Store is the selected direction for chunked package content. SQLite remains authoritative. See [Owner Decisions and Open Questions](OWNER_DECISIONS_AND_OPEN_QUESTIONS.md), section H.


## Messaging architecture — NATS selected

**NATS is the owner-selected messaging platform for the current architecture.** It is the broker for the persistent Agent messaging design. EMQX, Pulsar and Kafka are not selected alternatives at this stage.

Agent transport is NATS over WSS/TLS under DEC-085; native NATS/TLS remains for private server-to-server and broker-cluster links. Core NATS handles transient presence/events, JetStream handles durable instructions/acknowledgements/results, and JetStream Object Store is the selected direction for chunked packages. SQLite remains authoritative. These are approved architecture responsibilities, not a claim that the Agent transport or JetStream business messaging is already implemented. See [Owner Decisions and Open Questions](OWNER_DECISIONS_AND_OPEN_QUESTIONS.md), section H.


## Instruction delivery TTL and force cancellation

Questions, Actions and Tasks are temporary instructions with a delivery TTL and a separate result-retention TTL.

**Delivery TTL**
- If an instruction has not reached an Agent before its delivery TTL expires, the Server expires that pending target delivery and removes or invalidates its pending JetStream message. The Agent also validates the signed expiry before accepting work.
- If the Agent received/accepted the instruction before the deadline, delivery TTL expiry does not invalidate it, even if it has not started and remains locally queued. It remains eligible to execute and finish, and its output is returned to the Server. Result retention follows the separate result TTL.
- Delivery expiration must never be represented as cancellation of an instruction already running.

**Force cancel**
- The active instruction detail provides an authorized **Force cancel** control applying to the instruction across all target devices.
- The Server persists the cancellation request and sends cancellation control through NATS. Connected Agents attempt to terminate the matching process and child-process tree and report the actual result.
- An offline Agent cannot receive the request and may continue running. This cannot be prevented remotely while it is disconnected.
- On reconnection, the Agent checks outstanding force cancellations before accepting or starting ordinary queued work. It stops still-running matching work, does not start matching work still pending, and reports work that already completed while offline without rerunning it.
- The UI shows the per-device outcome. A cancellation request is not proof of termination; only an Agent confirmation establishes that the process stopped.

The Server's SQLite state is authoritative. JetStream is a delivery mechanism and does not automatically expire Euryphos instructions or cancel processes. Pending message cleanup, durable cancellation records, Agent-side deadline checks and durable local execution journals are all required. Cancellation records remain available until affected Agents reconcile them; exact tombstone retention and OS-specific process-tree behavior are engineering details still to be specified.


## Security and cryptographic target

Euryphos is being engineered toward a high-assurance enterprise baseline with post-quantum cryptography as a required product capability. The target includes TLS 1.3, hybrid P-384 + ML-KEM-1024 key establishment, AES-256-GCM/SHA-384, ML-DSA-87 artifact signatures, strict certificate identity validation and CMVP-validated cryptographic modules for FIPS deployments. The intended defense-contractor control target is CMMC Level 2, with Level 3 safeguards designed in where practical; this does not mean the product is currently certified, FIPS-validated or authorized for CUI/classified use. See [Security and Cryptographic Baseline](SECURITY_BASELINE.md) for requirements and qualification status.
