# Euryphos Product Manual

**Status:** early development; this manual describes the current Server Console and Maintenance implementation. It is not a production-readiness claim.

This manual explains the operator-facing application: what each area is for, what its controls do, how endpoint data reaches the Server, and which capabilities are still incomplete. It is separate from the engineering handoff and the component lifecycle reference.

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
    Agent["Agent on each endpoint"] -.->|"Target: NATS/TLS"| NATS["NATS broker"]
    NATS -.->|"Commands and results"| Master
~~~

**Status at a glance:** the Console, Maintenance, Setup and Agent have implementation foundations, but the product is early development and not production-ready. Normal Agent messaging is designed for outbound NATS/TLS; current Agent code still uses HTTP polling. Remote/clustered broker operation is not implemented.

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

The list is paginated and supports searching and filtering by device attributes, registration status and connection state. Select a hostname to open its device record.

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

**Owner-approved target:** Server/database maintenance jobs identify duplicate or stale device records using hostname and/or serial number, including records created by volatile VMs. Matching precedence, treatment of missing/duplicated serials and VM identities, and automatic-merge versus review behavior remain open. **Current implementation:** possible duplicates are presented for operator review; the current merge workflow is not yet the final approved reconciliation design.

**Device access controls — current implementation mismatch**

The current code exposes device approval and revocation controls. Revocation is a supported security action: it disables the device credential and prevents subsequent authenticated use. The current pending/Approve gate is not part of the intended Agent deployment model. The owner-directed model is that Agents are installed externally and a successfully authorized enrollment establishes the endpoint identity without a separate manual approval step. The current gate is recorded as a correction item; do not mistake it for Agent installation.

### 2.3 Groups

Groups provide reusable device targeting.

- **Static groups:** an operator maintains membership by adding or removing device IDs.
- **Dynamic groups:** membership is calculated from stored device attributes using configured rules.
- **Group editing:** update the name, description, type-specific membership or dynamic rules.
- **Group inventory refresh:** request an inventory refresh for the current group membership.

A dynamic group's membership can change when device attributes change. Jobs created against a group retain their target snapshot/history so later membership changes do not silently rewrite an earlier job's target.

Dynamic rules are currently edited as a JSON array. Validate rule structure and confirm the resulting membership before using a group for high-impact fleet work.

### 2.4 Jobs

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

The installation process must run locally with the operating-system privileges required to create and start the Agent service. The Server cannot install the Agent on an endpoint that has no running Agent and cannot independently obtain local OS privileges.

The target Agent transport is a persistent outbound NATS connection over TLS (DEC-053). The Agent connects to its assigned broker cluster and subscribes to its device-scoped subjects. The Master publishes jobs, commands and policy updates through NATS and receives Agent heartbeat, inventory, telemetry, acknowledgements and results through the same broker. Agents do not poll the Master API or accept inbound connections. Newly assigned policies, administrator information requests and urgent commands are pushed to connected Agents immediately; scheduled check-in is reconciliation, not the gate for new work. The Agent compares policy revisions with encrypted local SQLite, downloads and validates changes, stores/activates a revision and runs it immediately. If there is no change, it loops through the policies already stored locally and evaluates them.

The Agent verifies the NATS server certificate against a dedicated broker trust root, checking the chain, validity and server-authentication purpose. It does not perform hostname matching. The broker trust root must be dedicated to NATS server certificates; it is not the browser HTTPS CA.

### 3.2 Enrollment and identity

The target enrollment flow uses NATS/TLS. Installation provisions the public Euryphos trust chain, XML Agent configuration and a reusable bootstrap credential specific to the Euryphos Server deployment. The public trust chain lets the Agent verify the Server; it does not authenticate the Agent to the Server. The shared credential authorizes initial creation of a new device identity and issuance of its permanent device certificate only.

The same package credential supports Configuration Manager distribution, manual installation and non-domain-joined devices. CM is a software distribution method; Euryphos does not require a CM-to-Server API call or a per-machine secret delivery channel. Anyone who obtains the package can extract the credential and simulate enrollment, so it must be treated as exposed. This is an accepted enrollment risk, limited by the Server issuing a new identity for that endpoint, strict per-device authorization, rate limiting, monitoring and credential rotation. The credential must not permit impersonating an existing device, accessing its data or issuing it commands.

After valid restricted bootstrap, the Server creates the Euryphos device UUID and issues the unique device certificate. There is no second manual device approval step. The certificate is used for subsequent Agent-to-NATS authentication.
### 3.3 Device certificate status

The Server has certificate issuance and certificate inspection foundations. On Linux, the Agent generates its private key locally and submits a CSR; the private key is not sent to the Server. The Server returns the public certificate chain, which the Agent validates and stores.

The current release still uses the legacy HTTPS Agent API, and its dedicated Agent mTLS API listener remains disabled pending qualification. This is transitional implementation, not the DEC-053 target. NATS transport, broker-side device identity mapping, per-device subject permissions and reconnect delivery are not yet implemented. Windows and macOS protected-key lifecycles are not complete.

### 3.3a Check-in staggering and fleet load

The Agent XML configuration includes a client-side check-in stagger window and startup/reconnect jitter. This spreads routine synchronization and reconnect activity across time. The same schedule should be stable per Agent where practical, rather than making the whole fleet choose the same random delay after every restart.

A stagger window smooths peak traffic; it does not reduce the average work required by a given check-in interval. NATS and the Server also need bounded queueing, backpressure and controlled bulk policy download/application. New-work notifications remain immediate, while large non-urgent rollouts may be paced. Exact ranges and defaults must be set from measured fleet load, not guessed.

### 3.4 Agent identity and certificate lifecycle — target behavior

The endpoint installer provisions the Agent configuration, public Euryphos trust material and a reusable shared bootstrap credential (recommended to be specific to one Euryphos Server deployment; final scope remains to be confirmed). The Agent uses the public trust material to verify the Euryphos broker. The shared bootstrap credential authorizes initial enrollment only; it is not a device identity or a normal communications credential. CM deployment, manual installation and non-domain-joined machines use the same enrollment process. No CM-to-Euryphos API integration or per-machine secret delivery is required. The credential is extractable by anyone who obtains the package, so its permissions are deliberately limited.

After authorized enrollment, the Server issues an individual certificate for the endpoint, associates it with the device record and signs it using the Euryphos issuing CA. Subsequent Agent-to-NATS communication uses that individual certificate. Certificate lifetime and renewal eligibility window are configured centrally. The Agent checks renewal at least daily and when a new Server connection is established.

The reusable shared bootstrap credential in the Agent package/configuration is owner-approved; its exact scope remains open. The recommended model is one credential per Euryphos Server deployment, not one universal credential shared by all Euryphos installations. Anyone with the installer/package can simulate enrollment and create a new device identity; that is the accepted residual risk of supporting CM, manual and non-domain installation without a separate provisioning channel. It must not permit impersonating or accessing an existing device. The Server generates the permanent Euryphos device UUID and issues an individual certificate. The UUID is the certificate's cryptographic identity; the hardware serial is a signed device attribute, with a separate CA-assigned certificate serial. For VMs or devices without a usable serial, the best available stable hardware/platform identifier is recorded as a signed attribute; the exact fallback hierarchy and clone/restore behavior remain open. Credential package scope, rotation/revocation, enrollment abuse controls and lost/expired identity recovery remain open. The issuing CA private key must remain on the Server or its protected key service; it is never installed on endpoints.

**Current status:** individual certificate foundations exist, but the complete NATS bootstrap and certificate-authenticated Agent message plane are not implemented.

### 3.5 Agent check-in and policy lifecycle — target behavior

The Agent keeps its outbound NATS/TLS connection established. At the configured logical check-in interval, it synchronizes:
- Server information requests awaiting execution and their results
- newly assigned or revised policies
- certificate renewal eligibility/status
- the default core device-information payload
- queued acknowledgements, task output and other locally persisted results

The Agent also reports relevant changes to core device facts without waiting for the next scheduled check-in. Newly assigned policies, administrator information requests and urgent commands are pushed over NATS immediately; the scheduled check-in is reconciliation, not the gate for new work.

The Agent persists policy state and information it collects or exchanges in encrypted local SQLite database file(s). Policies are maintained on the Server and assigned to groups. During check-in or after an immediate NATS policy-change notification, the Agent compares assigned revisions with local SQLite. A new or changed policy is downloaded, validated, stored/activated and then executed immediately. If there is no change, the Agent loops through its existing local policy set for evaluation. Each policy may run at Agent service start, on specified system events, or both, and may explicitly skip service-start execution. Its purpose can be continuous desired-state enforcement, not just one-time execution.

The exact unchanged-policy loop semantics remain open: it is not yet decided whether every policy runs on every check-in or only policies whose triggers are due. The policy language/runtime is deliberately deferred. The Agent must eventually support execution as its privileged service identity and as the logged-in user where appropriate, but the exact per-policy execution-context setting and multi-session behavior remain open.

**Current status:** check-in orchestration, encrypted local SQLite, system-event monitoring and the general policy engine are not yet implemented.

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

Setup manages Euryphos components; it does not upgrade Debian or another host operating system. Current supported operation is the single-Master/local-SQLite deployment profile. Remote SQL/NATS placement and multi-node orchestration are not yet supported.

### 4.7 Maintenance audit

The Maintenance audit view lists recorded account, authentication, Server configuration, PKI/Setup and database-administration events. Use it to investigate who performed a recorded administrative action and its outcome.

The current audit feature is not a claim of immutable or externally retained audit storage. Tamper-evident audit, SIEM export, long-term retention and alerting need further implementation.

## 5. Euryphos Setup

Setup is a separate workstation-run administrative tool. It is not a background service on every managed endpoint and it is not the Agent.

Its current responsibilities include the implemented Server install, inspection, upgrade, maintenance/recovery and deployment operations. It connects to target hosts using verified SSH and applies changes through host-side operations. It journals work so interrupted operations can be inspected before recovery.

**OWNER-APPROVED TARGET SCOPE (not yet fully implemented):** Setup must manage the complete Euryphos Server stack across its servers. That includes server-to-server certificate issuance/replacement, service start/stop/restart, stack-wide settings, coordinated Euryphos version updates and server reboots. The exact supported cluster topology, node discovery, rolling-operation order, availability behavior and recovery after a partial multi-server change remain open design decisions. Do not mistake the current single-host Setup foundation for completed cluster management.

For an existing deployment, the operator generates a one-time handoff code in Maintenance and redeems it from Setup. SSH host-key verification remains mandatory. Setup must not bypass host identity checks or copy administrator private keys between machines.

The retained HTTPS ingress workstream is [PR #51](https://github.com/gitarman94/Euryphos/pull/51). It includes the old Setup loopback health, bootstrap, inspection, handoff and PKI receipt migrations to CA-verified HTTPS. Both checked CI jobs passed on its checked head, but GitHub currently reports the branch non-mergeable against main. Reconciliation and Debian 13 target qualification remain.

## 6. Security and trust boundaries

- **Browser:** administrator account, secure session and CSRF protections.
- **Agent:** endpoint-specific device identity and route-level authorization.
- **Setup:** verified SSH host identity plus a short-lived one-time handoff for an existing deployment.
- **SQLite:** Server-owned durable state on the local Master host; Agents never connect to it directly.
- **NATS:** intended Agent message switch and independently scalable broker tier. The current release only has a local Master health probe; Agent connections and business messaging are not implemented.
- **PKI:** separate certificate purposes and protected private-key storage. Public certificate metadata may be displayed; private keys must not be exposed.

Owner requirement DEC-052 mandates HTTPS for all HTTP-based administrator and Setup surfaces from first launch. Agent management traffic uses NATS over TLS under DEC-053. On the current `main` branch, browser HTTPS remains opt-in and a plaintext compatibility API listener remains. PR #51 implements mandatory HTTPS ingress and includes the Setup HTTPS migrations. Both checked CI jobs passed on its checked head, but GitHub currently reports the branch non-mergeable against main; reconciliation and Debian 13 target qualification remain. PR #52 was closed as an incomplete duplicate. Do not treat the draft branch as production-ready.

## 7. Features not yet complete

The following are not complete product capabilities and must not be represented as available merely because a related page, setting or job structure exists:

- Patch assessment, approval workflow, deployment, reboot handling and compliance reporting.
- General software installation, update and removal.
- Server-authored, group-targeted code policies with periodic and system-event-triggered evaluation and continuous desired-state enforcement; the policy authoring/runtime, trust model and event monitor are not implemented.
- Broad OS-specific on-demand information queries beyond the current inventory providers.
- High-frequency performance telemetry and historical performance dashboards.
- Broad privileged endpoint operations beyond the currently implemented executors.
- Full endpoint certificate rotation, activation, revocation publication and recovery.
- Fine-grained per-capability RBAC for individual administrators and groups, including Active Directory integration; the final directory/authentication protocols, MFA and federation remain open.
- Signed Agent updates and complete Windows Agent service installation/upgrade/uninstall.
- Native macOS Agent service support.
- Remote SQL/NATS node orchestration, distributed Master, HA and large-fleet qualification.

The current inventory includes system, network, storage, services and installed software snapshots. GPS collection is not implemented. Client-level GPS opt-out remains a required privacy boundary before any future GPS capability is introduced.

## 8. Where to find the technical detail

- [Component lifecycle reference](SYSTEM_LIFECYCLE_FLOWS.md) — separate runtime/operational diagrams for the Server, Agent, database, NATS, ingress, Setup, jobs, PKI and deployment.
- [Certificate renewal flows](CERTIFICATE_RENEWAL_FLOW.md) — server and endpoint certificate staging/activation/recovery boundaries.
- [Project handoff](PROJECT_HANDOFF.md) — architecture decisions, source facts and continuation state.
- [Implementation backlog](IMPLEMENTATION_BACKLOG.md) — implementation work, milestone sequencing and acceptance criteria.
