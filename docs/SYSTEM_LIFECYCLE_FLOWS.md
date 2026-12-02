# Euryphos — System Lifecycle and Flow Diagrams

**Snapshot:** 2026-12-02  
**Purpose:** Explain how an administrator installs, secures, connects, manages and maintains Euryphos without requiring the administrator to understand its internal services.  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)

> **Start here.** The first sections describe the normal operator experience. The later engineering reference explains internal implementation details and unfinished work. You do not need to understand every internal component to operate the product.

## The simple operating model

Euryphos has three things the operator interacts with:

- **Setup** — a temporary tool used when installing, repairing or upgrading the server.
- **Server Console** — the normal web interface for managing computers.
- **Server Maintenance** — a section of the Server Console for server accounts, certificates, settings, health and backups.

The **Agent** is installed on each managed computer. It runs quietly as a background service and communicates directly with the server over HTTPS. It does not open a browser or use an administrator's browser session.

~~~mermaid
flowchart TD
    A["1. Install server"] --> B["2. Secure server with HTTPS"]
    B --> C["3. Install and approve Agents"]
    C --> D["4. Manage the computer fleet"]
    D --> E["5. Maintain server and Agents"]
    E --> D
    Admin["Administrator"] --> A
    Admin --> D
    Admin --> E
    Agent["Headless Agent on each computer"] <-->|"HTTPS"| Server["Euryphos Server"]
    D <--> Server
~~~

## The five normal workflows

### 1. Install the server — Setup

1. Install Euryphos on the server host.
2. Launch Setup and select the installation task.
3. Setup checks the host and required settings, then shows what it will change.
4. Review and approve the installation.
5. Setup installs and starts the server, then confirms that it is healthy.

The normal reference deployment is a Debian 13 server or Proxmox container. Advanced deployment layouts must not be presented as available choices until they are implemented and qualified.

### 2. Secure the server — HTTPS

HTTPS is mandatory from the first launch. Port 80 and plaintext HTTP are not permitted.

During initial Setup:
1. Supply a server certificate and matching private key issued by a trusted CA; or
2. If one is not available, ask Setup to generate and install a self-signed server certificate.
3. Setup validates the certificate and confirms the server name it covers.
4. Setup starts the server using HTTPS and displays the certificate identity/fingerprint and trust instructions.

A self-signed certificate encrypts the connection but is not automatically trusted. Administrators and Agents must explicitly trust the certificate or its issuing authority. Certificate and hostname verification must never be disabled to make a connection work.

### 3. Connect computers — install and approve Agents

1. Install the Euryphos-Agent on each supported computer.
2. Point it at the server's HTTPS address and provide the approved enrollment credential.
3. The Agent registers and appears as **Pending** in the Server Console.
4. An administrator reviews and approves the device.
5. The Agent begins sending inventory and checking for authorized work.

The Agent is headless. It communicates directly with the server over HTTPS; no browser login, cookie or administrator session is involved.

### 4. Manage the fleet — Server Console

The normal daily workflow is:

1. Open the device list or dashboard.
2. Search, filter or group computers.
3. Open a device to inspect its inventory, health and connection history.
4. Select approved devices and create a supported management action.
5. Review the target set and action, authorize it, then monitor results.

Only implemented actions should be offered as executable. Patch deployment, software deployment and full desired-state policy management remain development work until their complete workflows are implemented and qualified.

### 5. Maintain the server — Server Maintenance and Setup

Use **Server Maintenance** for routine tasks:
- Review server health and deployment status.
- Manage administrator/enroller accounts and operational settings.
- Inspect certificate expiry and trust status.
- Replace or renew server certificates.
- Create and verify backups; perform controlled database maintenance.
- Review audit history.

Use **Setup** only for deployment-level tasks such as initial installation, repair or coordinated server upgrades. Setup should show a clear review of changes, expected impact and recovery plan before applying them.

Server certificate replacement should follow one predictable process: upload/provide or generate the replacement, validate it, stage it, activate it, verify a new HTTPS connection, and retain rollback capability. Routine replacement must not require reinstalling the server.

## What administrators should not have to manage

The administrator should not need to configure or understand internal queues, database tables, broker subjects, certificate-signing internals, API routes or Agent polling mechanics for normal operation. Those are engineering concerns. Expose only the settings and decisions that materially affect the customer's deployment or security.

Server PR #51 now contains the HTTPS-only ingress, certificate bootstrap, HTTPS health-check and Setup handoff changes. Initial CI found several compile/test/script defects; fixes are pushed and validation is running again. Do not treat the PR as merged or production-qualified until CI passes, the changes are merged, and Debian 13 installation/upgrade, trust and certificate-replacement paths are exercised. Routine server-certificate replacement and parts of the Agent lifecycle remain separate qualification work.

## Engineering reference

The sections below explain internal components, current code paths, trust boundaries, incomplete flows and validation gaps. They are for engineering, troubleshooting and implementation planning; they are not a checklist of steps every administrator must perform.

## 1. How to read the diagrams

| Label | Meaning |
|---|---|
| **Implemented** | Code and a documented local contract exist. |
| **Opt-in** | Code exists, but the runtime path is disabled unless explicitly configured and enabled. |
| **Partial** | Some stages exist, but the complete lifecycle is not implemented. |
| **Not implemented** | No working runtime path is available. |
| **CI verified** | Automated tests/builds passed for the identified source. This is not live-host qualification. |
| **Qualification pending** | The actual disposable target or complete server-Agent exercise remains outstanding. |

Important distinctions:
- A queued job is not a dispatched job.
- A delivered job is not an executed job.
- A process exit code is not proof that the desired state was achieved.
- A certificate present on disk is not necessarily active or trusted by a running service.
- A compiled Windows or macOS binary is not proof of platform support.
- CI success is not production qualification.

## 2. Whole-system architecture

At the operator level, the architecture is intentionally simple:

~~~mermaid
flowchart LR
    Browser["Administrator browser"] -->|"HTTPS"| Server["Euryphos Server"]
    Setup["Setup tool"] -->|"Authorized deployment connection"| Server
    Agent["Euryphos-Agent on each endpoint"] -->|"HTTPS"| Server
    Server <--> DB[("Local SQLite database")]
~~~

The Server provides the administrator console and machine API. The Agent is a headless service on each endpoint. SQLite stores the server's durable data. Setup is used only for deployment lifecycle work. Internal services and security helpers are implementation details and should not become routine customer configuration tasks.

The current reference deployment is one server host with local SQLite. Horizontal scale and additional deployment roles are future architecture work, not options that Setup should imply are already available. NATS is not the Agent communication path and persistent Agent NATS transport is not approved.

### Flow directory — each interaction has its own lifecycle

This document is the single reference, but the flows below are intentionally separate. Do not infer that one subsystem's transport or authentication automatically applies to another.

| Flow | Initiator → destination | Lifecycle details |
|---|---|---|
| Administrator console | Browser → Server HTTPS ingress | [Sign-in, session, CSRF, role authorization and browser API](#4-administrator-sign-in-and-browser-request-lifecycle) |
| Deployment and Setup | Setup workstation → Server host | [SSH host verification, installation, bootstrap, maintenance handoff and HTTPS control requests](#5-setup-workstation-and-server-handoff-lifecycle) |
| Enrollment and identity | Agent → Server enrollment API | [Account authentication, pending device, approval, device identity and revocation](#6-device-enrollment-approval-and-identity-lifecycle) |
| Device API requests | Agent → Server machine API | [HTTPS transport, bearer authentication or separately configured mTLS](#7-device-api-ingress-and-authentication-decision) |
| Inventory and presence | Agent → Server → SQLite | [Heartbeat, collection, validation, normalized persistence and history](#8-heartbeat-inventory-and-data-persistence-lifecycle) |
| Jobs and results | Administrator → Server; Agent polls Server | [Targeting, claims, execution, result reporting and reconciliation](#10-job-lifecycle-create-claim-execute-report-and-reconcile) |
| Durable server data | Server → local SQLite | [Startup, transactions, persistence, backup, restore and recovery](#8a-server-to-sqlite-lifecycle) |
| Broker health | Server → NATS | [Optional Master mTLS connection and narrow health probe](#12-nats-and-point-to-point-messaging-state) |
| Broker endpoint transport | Agent → NATS | [Explicitly not implemented and not owner-approved](#12a-agent-to-nats-lifecycle-not-implemented) |
| Certificate trust and issuance | Setup/PKI helper ↔ Server; Server ↔ Agent | [Server identity, endpoint identity, issuance, renewal, revocation and trust](#11-certificate-authority-and-certificate-lifecycle) |
| Server operations | Setup/installer ↔ systemd, SQLite and PKI | [Install, upgrade, backup, restore, validation and rollback](#13-deployment-upgrade-backup-and-restore-lifecycle) |

Every flow section states who initiates the interaction, what is authenticated, what state is changed, how failures are handled and whether the path is implemented, partial, or only proposed. A dotted/proposed arrow is never an active runtime connection.

### Communication map

| Initiator | Destination | Purpose | Operator-facing rule |
|---|---|---|---|
| Administrator browser | Server Console and Maintenance | Sign-in, fleet and server administration | HTTPS only. |
| Agent | Server machine API | Enrollment, heartbeat, inventory, jobs and results | Headless, direct HTTPS. No browser session or cookies. |
| Setup | Server host | Install, repair and upgrade | Explicitly launched by an authorized operator; not a permanent service. |
| Server | Local SQLite | Store devices, inventory, jobs, accounts and audit | Local server-managed storage; administrators use Maintenance for supported backup/restore tasks. |

**Security requirement:** every application endpoint uses HTTPS. No port 80 listener, plaintext fallback or HTTP loopback exception is permitted. The exact TLS listener layout and whether Agent mTLS becomes mandatory remain separate engineering decisions; neither changes the HTTPS-only requirement.

## 3. Server startup and ingress lifecycle

**CURRENT IMPLEMENTATION IN PR #51 — CI/merge and target qualification pending:** the Go server binds one mandatory HTTPS application listener for the browser console, browser API, enrollment, Agent machine API and Setup handoff routes. The optional dedicated Agent mTLS listener remains separate and opt-in. The optional Master NATS health-probe connection remains separate.

~~~mermaid
flowchart TD
    Start["systemd starts euryphos.service"]
    Env["Read environment and paths"]
    DB["Open local SQLite database"]
    Migrate["Run in-code schema initialization / upgrades"]
    Config["Load persisted server settings"]
    NATS{"EURYPHOS_NATS_ENABLED true?"}
    Probe["Load Master NATS identity and run authorized mTLS probe"]
    HTTPS["Require HTTPS server identity"]
    HCert["Load and validate Master browser identity"]
    MTLS{"Agent mTLS enabled?"}
    MCert["Load and validate Agent API server identity, trust and CRL"]
    Bind["Bind configured listeners"]
    Serve["Serve requests with bounded HTTP timeouts"]
    Fail["Abort startup; do not silently downgrade"]

    Start --> Env --> DB --> Migrate --> Config --> NATS
    NATS -- yes --> Probe
    NATS -- no --> HTTPS
    Probe --> HTTPS
    HTTPS --> HCert
    HCert --> MTLS
    MTLS -- yes --> MCert
    MTLS -- no --> Bind
    MCert --> Bind
    Bind --> Serve
    DB -. error .-> Fail
    Migrate -. error .-> Fail
    Probe -. invalid / unavailable .-> Fail
    HCert -. missing / invalid / expired .-> Fail
    MCert -. missing / invalid .-> Fail
~~~

### Listener roles

| Listener | Default / configured address | Traffic |
|---|---|---|
| Mandatory application HTTPS | Normally :443; configured by `EURYPHOS_HTTPS_LISTEN` | One listener serves the console, browser API, enrollment, Agent machine API, health and Setup handoff routes. One validated server certificate and SAN identity are required. |
| Optional Agent mTLS HTTPS | Normally :8443 when explicitly enabled | Separate device API listener requiring verified client certificates. This remains optional and does not replace mandatory HTTPS on the main application origin. |
| Plaintext HTTP / TCP 80 | **Prohibited** | No app listener, API fallback, loopback exception or HTTP redirect listener is permitted. |

The server checks for listener collisions. HTTPS is mandatory. Setup must provision a server certificate before first service start: use a customer-provided trusted certificate when supplied, otherwise generate a self-signed certificate. Missing, invalid, expired or hostname-mismatched certificate material must block startup; never fall back to HTTP. This prohibition also applies to loopback application endpoints: health checks and Setup handoffs must use HTTPS (including when carried inside the verified SSH tunnel), not HTTP on port 80.

**OWNER-APPROVED target:** enrollment/bootstrap and all normal Agent requests use direct HTTPS to the machine API. Browser UI routes, cookies and administrator sessions are not Agent authentication. PR #51 serves the machine API from the mandatory HTTPS application listener and removes the plaintext compatibility listener. This is the current implementation path, not approval of a permanent shared-vs-separate hostname topology; DEC-006 remains open.

## 3A. Initial HTTPS certificate provisioning and routine replacement

**OWNER-APPROVED REQUIREMENTS:** HTTPS is available from the first launch. During initial Setup, the operator may provide a customer-issued certificate and matching private key. If none is provided, Setup generates and installs a self-signed server certificate before starting application services. Setup must provide a later workflow to replace/update certificates on each server as routine maintenance.

A self-signed certificate encrypts traffic but is not automatically trusted by browsers or Agents. Setup must make the certificate fingerprint and trust-establishment instructions available to the operator. Until trust is established, clients must not silently ignore certificate warnings or disable certificate/hostname verification. The current Setup handoff pins the installed CA bundle or exact server certificate during the SSH-authenticated request; the broader browser and Agent trust-distribution workflow still requires qualification. The same HTTPS-only rule applies to local health checks and Setup handoff APIs; SSH tunneling does not justify exposing a plaintext HTTP application listener on loopback.

PR #51 adds first-start self-signed server leaf provisioning when neither customer trust material nor an existing Master identity is present, validates existing certificate/key material against the configured DNS/IP identity, and exposes the public certificate fingerprint for trust establishment. The installer and activation transaction use verified HTTPS health checks. Setup Maintenance handoff and PKI audit requests use HTTPS inside the already verified SSH session, pinning either the configured trust roots or the exact self-signed server certificate. Routine certificate replacement continues through the existing staged activation/rollback workflow. The complete customer-issued certificate import path, browser/Agent trust distribution, live replacement/reload rollback and Debian 13 qualification still require verification; do not describe them as fully qualified yet.

**OPEN OWNER DECISIONS:** whether fallback should be a self-signed leaf or a Setup-generated local CA with a server leaf; how trust is distributed to browsers and Agents; SAN/DNS/IP collection and changes; supported certificate formats; private-key custody; overlap/reload behavior; and whether updates require one or two-person approval.

## 4. Administrator sign-in and browser request lifecycle

**Implemented:** local accounts, hashed server-side sessions, CSRF material, role checks, account enable/disable and session revocation after sensitive account changes.

~~~mermaid
sequenceDiagram
    actor Operator
    participant Browser
    participant Ingress as Browser UI / HTTPS ingress
    participant Auth as Main Server authentication
    participant DB as SQLite
    Operator->>Browser: Open Euryphos
    Browser->>Ingress: Request console
    Ingress-->>Browser: UI assets
    Operator->>Browser: Submit credentials
    Browser->>Ingress: Sign-in request
    Ingress->>Auth: Authenticate account
    Auth->>DB: Load account and password verifier
    DB-->>Auth: Account, role and enabled state
    alt Valid, enabled account
      Auth->>DB: Store hashed session and CSRF material
      Auth-->>Browser: Session cookie and response
      Browser->>Ingress: Authenticated API request
      Ingress->>Auth: Validate session, CSRF and role
      Auth->>DB: Read or update authorized records
      Auth-->>Browser: JSON response
    else Invalid, disabled or unauthorized
      Auth-->>Browser: Reject request
    end
~~~

The first primary administrator is created during initial Setup. Subsequent account creation, role changes, enable/disable, administrator-driven resets and self-service password changes belong in Main Server → Maintenance → Accounts. Password or role changes revoke affected browser sessions. Host-side primary-account recovery is a separate interactive root operation.

## 5. Setup workstation and server handoff lifecycle

Setup is an on-demand Go application launched locally by the operator. Its local browser UI binds only to loopback and uses mandatory HTTPS with an ephemeral self-signed certificate; the operator verifies the displayed SHA-256 fingerprint before establishing local browser trust. Setup reaches the Linux target through SSH; the operator separately verifies the SSH host-key fingerprint before trusting it.

~~~mermaid
sequenceDiagram
    actor Operator
    participant Setup as Setup workstation app
    participant SSH as Verified SSH connection
    participant Host as Target Linux host
    participant PKI as Protected server PKI
    participant HTTPS as Main Server HTTPS API
    participant DB as SQLite
    Operator->>Setup: Launch Setup locally
    Setup->>Operator: Display target and SSH host fingerprint
    Operator->>Setup: Verify and approve fingerprint
    Setup->>SSH: Connect using approved host identity
    SSH->>Host: Run constrained remote Setup/helper operation
    alt Initial installation
      Setup->>Host: Run preflight and present exact plan
      Operator->>Setup: Approve plan
      Setup->>Host: Execute pinned installer bytes
      Host->>PKI: Import trusted certificate or create self-signed leaf
      PKI-->>Host: Protected key/certificate and public trust pin
      Host->>HTTPS: Start service and probe /api/health over verified HTTPS
      HTTPS->>DB: Create/preserve database state
      Setup->>HTTPS: Create first administrator over verified HTTPS
      HTTPS->>DB: Persist administrator credentials
    else Pair Setup to existing deployment
      Operator->>HTTPS: Request one-time handoff code in Maintenance
      HTTPS->>DB: Store hash of short-lived single-use code
      HTTPS-->>Operator: Display code; five-minute validity
      Operator->>Setup: Enter code
      Setup->>SSH: Request HTTPS operation on target
      SSH->>PKI: Read trust roots or export public server leaf
      SSH->>HTTPS: Redeem code using HTTPS, exact SAN and pinned trust
      HTTPS->>DB: Validate hash, expiry and unused state; consume once
      HTTPS-->>Setup: Authorized deployment handoff
    end
~~~

The handoff code is not an administrator password or SSH key. The stored value is a hash; redemption is single-use and audited. The Master does not remotely launch Setup on the workstation. Setup maintains a local operation journal and does not blindly replay uncertain operations. The local Setup UI and its APIs are also HTTPS-only; the SSH channel does not permit a plaintext HTTP exception.

## 5A. Setup workstation browser lifecycle — Browser ↔ local Setup

**CURRENT IMPLEMENTATION IN PR #51 — CI/merge pending:** the workstation Setup UI itself is served only over HTTPS on a loopback listener. It creates an ephemeral P-256 self-signed server leaf for `localhost` and loopback IPs, keeps the private key in memory, writes only the public certificate to a temporary file, and displays the SHA-256 fingerprint in the terminal. The listener is not exposed to the network.

~~~mermaid
sequenceDiagram
    actor Operator
    participant Setup as Local Setup process
    participant TLS as Loopback HTTPS listener
    participant Browser as Operator browser
    Operator->>Setup: Launch Setup
    Setup->>Setup: Generate ephemeral self-signed HTTPS leaf
    Setup->>Setup: Bind loopback-only TCP listener
    Setup->>Operator: Print HTTPS URL, certificate path and SHA-256 fingerprint
    Operator->>Browser: Open HTTPS URL
    Browser->>TLS: TLS handshake and certificate presentation
    Operator->>Operator: Compare browser certificate fingerprint with terminal value
    Operator->>Browser: Explicitly establish trust for this temporary certificate
    Browser->>TLS: HTTPS UI and same-origin API requests
    TLS->>Setup: Validate loopback peer and HTTPS before handling requests
    Setup-->>Browser: UI/API responses over HTTPS
    Operator->>Setup: Exit Setup
    Setup->>Setup: Stop listener and delete temporary public certificate
~~~

**Security boundary:** Setup accepts only loopback peers and rejects requests without a TLS connection. The certificate private key is not written to disk. The temporary public certificate is available to the operator for explicit trust establishment; its fingerprint must be verified before trusting it. There is no HTTP fallback or plaintext loopback listener.

**Setup target preflight:** Setup checks whether the configured Euryphos HTTPS listener port (443 by default, or the existing configured port) is available. It does not require unused ports 80 or 8080, because Euryphos does not use those ports for application ingress.

## 6. Device enrollment, approval and identity lifecycle

**Implemented:** enrollment, unique device identity and bearer credential, pending state, administrator approval, device revocation, duplicate candidate review and canonical/alias merge foundations.  
**Qualification pending:** complete live enrollment-to-mTLS sequence.  
**Caution:** the documented API contract lists approve and revoke routes; do not assume a separate explicit reject state/API without source-level confirmation.

~~~mermaid
flowchart TD
    Install["Install and configure Agent"]
    Trust["Configure server HTTPS trust / optional custom CA"]
    Enroll["POST /api/v1/enrollment with account credentials and host metadata"]
    Auth["Server validates active admin/enroller account"]
    Create["Create device UUID, unique bearer credential and pending record"]
    Persist["Agent stores server URL, device ID and token"]
    Queue["Device appears as pending in Console"]
    Decision{"Administrator review"}
    Approve["Approve device"]
    Reject["Reject / cancel: exact behavior needs confirmation"]
    Denied["Normal device access not granted"]
    CSR["Linux Agent submits local CSR using bearer over HTTPS"]
    Issue["Server validates approved device and CSR; signs device certificate"]
    Store["Agent verifies certificate and stores public chain"]
    MTLST["Agent uses dedicated mTLS API when configured"]
    Revoke["Administrator revokes device"]
    Block["Server denies device; credential and certificate revocation state applied"]

    Install --> Trust --> Enroll --> Auth
    Auth -->|valid| Create --> Persist --> Queue --> Decision
    Auth -->|invalid| Denied
    Decision -->|approve| Approve --> CSR --> Issue --> Store --> MTLST
    Decision -->|reject / cancel| Reject --> Denied
    Approve -->|later revoke| Revoke --> Block
~~~

### Enrollment exchange

1. The installer/operator supplies the Agent server URL and an active server account with the admin or enroller role.
2. The Agent sends a one-shot POST /api/v1/enrollment request containing account credentials and initial host metadata.
3. The server authenticates the account, allocates the Agent-facing device UUID and per-device bearer credential, creates a pending record and returns identity material.
4. The Agent stores the server URL, device ID and device credential. The enrolling account password is not retained in Agent configuration.
5. The endpoint remains pending until an administrator approves it. Enrollment does not itself authorize ordinary inventory or job access.

### Approval, rejection and revocation

- **Approve:** changes a pending device to approved, permitting normal authenticated device requests.
- **Reject/cancel pending:** the published API list does not identify a dedicated rejection endpoint. The exact UI/handler behavior should be source-verified before documenting rejection as a distinct lifecycle state.
- **Revoke:** administrator action blocks further device use, invalidates the stored bearer-token hash and marks the associated endpoint certificate revoked where one exists. Updates are audited.
- **Merge duplicate:** the server creates reviewable candidate pairs; it does not merge automatically. An administrator selects the canonical record. History, relevant child rows, memberships and job associations are preserved, and an alias remains for identity continuity.

### Linux device certificate issuance

1. After approval, the Linux Agent generates its own ECDSA P-256 private key locally. The private key does not leave the endpoint.
2. The Agent creates a PKCS#10 CSR with a fixed endpoint-device identity and exact URI SAN urn:euryphos:device:<device-id>.
3. It sends the CSR to POST /api/v1/devices/{id}/identity/certificate using the existing per-device bearer credential over HTTPS.
4. The server validates the device association, CSR signature, key type, URI identity and permitted certificate purpose.
5. The server returns the public leaf-plus-intermediate chain.
6. The Agent checks identity, EKU, validity, issuer chain and public-key/private-key match, then stores the certificate chain separately from the private key and JSON configuration.

Windows DPAPI-backed and macOS Keychain-backed private-key lifecycles are not complete. Do not assume the Linux file-based identity workflow is implemented on those platforms.

## 7. Device API ingress and authentication decision

**CURRENT IMPLEMENTATION:** the legacy per-device bearer credential remains the default unless the dedicated mTLS URL is configured. The dedicated mTLS path is opt-in and fails closed, with no bearer fallback on that listener. **OPEN OWNER DECISION:** whether mTLS is mandatory for all normal Agent requests after HTTPS enrollment/bootstrap.

~~~mermaid
flowchart TD
    Req["Agent request"]
    Route{"Configured destination"}
    Compat["HTTPS enrollment / compatibility API origin"]
    Bearer["Read Authorization: Bearer device token"]
    BCheck["Resolve device UUID or alias; verify token and device state"]
    Dedicated["Dedicated Agent mTLS listener"]
    TLS["TLS verifies client certificate chain and client-auth purpose"]
    Bind["Bind certificate URI SAN to device and certificate database record"]
    CRL["Check certificate validity, revocation and current CRL state"]
    MCheck["Check device approved and not revoked/merged-invalid"]
    Accept["Authorize the exact device route"]
    Deny["Reject request"]
    Req --> Route
    Route -->|legacy| Compat --> Bearer --> BCheck --> Accept
    Route -->|mTLS| Dedicated --> TLS --> Bind --> CRL --> MCheck --> Accept
    BCheck -->|failure| Deny
    TLS -->|failure| Deny
    Bind -->|mismatch| Deny
    CRL -->|revoked / invalid| Deny
    MCheck -->|not permitted| Deny
~~~

### Important mTLS boundaries

- The server mTLS listener is separate from browser HTTPS and is disabled by default.
- The listener requires a valid client certificate and verifies the exact endpoint URI identity against the device/certificate records.
- Current CRL revocation state is checked on the device path.
- The Agent presents its protected certificate/key on the dedicated route and sends no bearer Authorization header.
- Missing, malformed, expired or untrusted client identity results in failure; the mTLS route does not retry via bearer.
- Server and Agent code and CI coverage exist, but actual disposable Debian 13 server-Agent qualification remains outstanding.
- The current Agent key-file implementation is Linux-specific. Native Windows/macOS protected identity storage is not complete.

## 7A. Server-to-Agent job delivery and response lifecycle

**Current implementation:** the Server does not open a connection to an idle Agent, push a job, or hold a permanent Agent session. The Server persists work and waits for the Agent's next outbound HTTPS poll. The HTTP response to that poll is the current dispatch mechanism; this is request/response, not server-initiated push.

~~~mermaid
sequenceDiagram
    actor Admin as Administrator
    participant UI as Server Console
    participant Server as Server job service
    participant DB as SQLite
    participant Agent as Headless Agent
    participant OS as Endpoint OS
    Admin->>UI: Create action for selected device/group
    UI->>Server: Submit authorized job request
    Server->>DB: Persist job and target records
    Note over Server,Agent: No connection is pushed to an idle Agent
    loop Agent check-in / poll interval
      Agent->>Server: Outbound HTTPS GET next job
      Server->>DB: Find and claim one eligible target
      DB-->>Server: Job, claim ID and attempt
      Server-->>Agent: HTTPS response with job or no work
    end
    Agent->>Server: HTTPS report started with same claim
    Server->>DB: Validate claim and persist running state
    Server-->>Agent: Acknowledge start
    Agent->>OS: Execute supported typed action
    OS-->>Agent: Result / exit state
    Agent->>Server: HTTPS submit terminal result
    Server->>DB: Validate active claim, save result and audit
    Server-->>Agent: Acknowledge result
    Server-->>UI: Updated job and device status
~~~

**Failure and recovery**
- If an Agent is offline, the Server retains the job/target state; no outbound connection is opened to the endpoint.
- If an Agent polls but has no eligible work, the Server returns an empty/no-work response.
- Claims and leases prevent stale responses from overwriting newer attempts.
- If the response is lost, the Agent's local journal and server claim state are reconciled; uncertain execution is not automatically replayed.
- The current polling interval is approximately 30 seconds. The exact interval is an implementation default, not a universal product guarantee.
- Immediate push, persistent WebSocket, NATS delivery, and one-to-many streaming are not active features. Agent-to-NATS is separately documented as not implemented and not approved.

## 8. Heartbeat, inventory and data persistence lifecycle

**Implemented:** heartbeat, five initial inventory categories, current category payloads, change-history snapshots and several normalized child tables.  
**Not implemented:** high-frequency performance telemetry/time-series collection.

~~~mermaid
sequenceDiagram
    participant Agent
    participant API as Server API ingress
    participant Auth as Device authentication
    participant Core as Inventory service
    participant DB as SQLite
    loop Approximately every 30 seconds
      Agent->>API: POST /devices/{id}/heartbeat
      API->>Auth: Authenticate device
      Auth->>Core: Accept heartbeat for authorized device
      Core->>DB: Update server receipt / last-seen state
      Core-->>Agent: Acknowledge
      Agent->>API: GET /devices/{id}/jobs/next
      API->>Auth: Authenticate device
      Auth->>Core: Atomically claim next eligible target
      Core-->>Agent: One job + claim ID, or no job
    end
    loop Scheduled inventory (default approximately 15 minutes)
      Agent->>Agent: Collect system, network, storage, services, software
      Agent->>API: POST /devices/{id}/inventory for each category
      API->>Auth: Authenticate device
      Auth->>Core: Validate category, envelope and payload
      Core->>DB: Store latest payload and meaningful-change history
      Core->>DB: Replace normalized child rows only on valid collection
      Core-->>Agent: Acknowledge category
    end
~~~

### Current inventory categories

| Category | Current data examples | Known gaps |
|---|---|---|
| System | Host/OS identity, manufacturer/model/serial/SMBIOS, CPU/memory facts, uptime/boot, root filesystem, timezone and some directory facts | Coverage differs by OS/provider; some platform facts are best-effort. |
| Network | Interfaces, local addresses, MAC, DNS, default gateway and some DHCP lease facts | More network providers, Wi-Fi details, complex DHCP/network transitions and performance counters. |
| Storage | Physical disks and mounted volumes, model/serial/capacity/filesystem/free space where exposed | SMART/NVMe, RAID/controllers, LVM/device mapper, encryption and predictive health. |
| Services | Linux systemd units and Windows services | Runtime/provider edge cases, privileges and broad OS qualification. |
| Software | DPKG, RPM, pacman and Windows machine uninstall registry inventory | Per-user apps, MSIX/AppX, portable software, provenance, package architecture and deployment catalog. |

### Persistence model

| Storage | Purpose |
|---|---|
| devices | One row per device. Internal database key is distinct from the Agent-facing UUID. |
| device_inventory | Latest accepted JSON category payload per device/category. |
| device_inventory_history | Meaningful-change snapshots with endpoint observation and server receipt timestamps. Not a high-frequency metrics store. |
| device_network_interfaces | Normalized network interface records. |
| device_storage_disks / device_storage_volumes | Normalized physical disks and volumes. |
| device_services | Normalized service records. |
| installed_software | Normalized software/package records. |
| device_duplicate_candidates | Reviewable potential duplicate pairs. |
| machine_groups / device_group_memberships | Static/dynamic groups and resolved membership. |
| jobs / job_targets / job_group_targets | Job definitions, per-device targets and immutable target snapshots. |
| job_alerts | Durable claim-specific stale/overdue review records. |
| audit_log | Operator and system actions, outcomes, alert transitions and Maintenance events. |
| admin_sessions | Hashed browser sessions and CSRF state. |
| schema_migrations | Startup schema version markers; schema definitions are in Go, not a separate SQL file. |

The server records its own receive timestamp. It does not trust an Agent-supplied remote IP as authoritative; connecting IP must be derived at the server ingress/proxy boundary. Unsupported, unavailable, failed or permission-denied inventory must not erase last-known-good child rows.

### What this data model does not currently provide

- A CPU, memory, disk-I/O, network-throughput or process-usage time-series system.
- Historical performance graphs or a metrics sampling pipeline.
- Automatic retention/partition management for every history/telemetry category.
- Complete, uniform provider coverage for all supported Linux/Windows derivatives.
- A guarantee that every original requested device field is populated on every platform.

## 8A. Server-to-SQLite lifecycle

**Current architecture:** SQLite is embedded in the Euryphos Server process. There is no Agent-to-database path, no browser-to-database path and no network database listener. The database file and its WAL/SHM sidecars remain on the server host.

~~~mermaid
flowchart TD
    Start["systemd starts Euryphos Server"] --> Open["Open configured local SQLite file"]
    Open --> Ping["Ping database and verify read/write access"]
    Ping --> Schema["Initialize or upgrade schema in Go"]
    Schema --> Settings["Load database-backed runtime settings"]
    Settings --> Ready["Start HTTPS application listener"]
    Ready --> Request["Authenticated application request"]
    Request --> Validate["Validate session/device identity and authorization"]
    Validate --> Read["Read or query required records"]
    Validate --> Tx["Begin bounded SQLite transaction"]
    Tx --> Mutate["Write device, inventory, group, job, setting or audit state"]
    Mutate --> Commit["Commit transaction"]
    Read --> Response["Return bounded API response"]
    Commit --> Response
    Maint["Authorized Maintenance operation"] --> Backup["Create consistent SQLite backup"]
    Backup --> Check["Integrity and application invariant checks"]
    Check --> Store["Retain verified backup"]
    Restore["Approved restore operation"] --> Stop["Stop application and preserve pre-restore snapshot"]
    Stop --> Replace["Restore selected database snapshot"]
    Replace --> Verify["Run integrity and application checks"]
    Verify --> Restart["Restart and verify HTTPS health"]
    Verify --> Rollback["Restore pre-restore snapshot if verification fails"]
~~~

**Normal request path:** the Server authenticates and authorizes the request before database reads or mutations. Writes are performed by server-owned code inside transactions; the Agent never receives database credentials or direct file access. Audit records are written by the Server alongside the applicable operation where the implementation supports it.

**Startup failure:** database open, ping, schema initialization or configuration loading errors prevent the application from serving requests. The Server must not open an alternate database or silently create a second data location to recover.

**Backup/restore:** backups are a separate Maintenance/Setup lifecycle. A backup must be consistent with SQLite WAL state and validated before being reported as usable. Restore requires an explicit operator-selected snapshot, a preserved pre-restore copy, application shutdown, validation after restore and a compensating rollback when verification fails.

**Boundary:** the current deployment is a single Server process with local SQLite. A shared SQLite file across multiple Server replicas, a remote SQL backend, or a distributed database is not part of this active flow and must not be presented as an available Setup selection.

## 9. Groups, targeting and device presence

**Implemented:** static and dynamic groups, bounded rule fields/operators, parameterized query compilation, device presence grace period and job staleness thresholds.

~~~mermaid
flowchart TD
    Inventory["Accepted device identity and inventory"]
    Static["Static group: explicit administrator membership"]
    Dynamic["Dynamic group: typed allowlisted rules"]
    Resolve["Resolve current matching device IDs"]
    Preview["Show eligible targets / selection snapshot"]
    Job["Create job target set"]
    Presence["Heartbeat updates server last-seen"]
    Grace{"Last seen within online grace?"}
    Online["Report online"]
    Offline["Report offline"]
    Stale{"Job target not progressing beyond stale threshold?"}
    Alert["Create claim-specific overdue alert"]
    ResolveAlert["Recover / acknowledge / resolve through operator workflow"]
    Inventory --> Static
    Inventory --> Dynamic
    Static --> Resolve
    Dynamic --> Resolve
    Resolve --> Preview --> Job
    Presence --> Grace
    Grace -->|yes| Online
    Grace -->|no| Offline
    Job --> Stale
    Stale -->|yes| Alert --> ResolveAlert
    Stale -->|no| Job
~~~

Device presence and job staleness are separate concepts:
- Device presence asks whether a device checked in recently enough to be considered online.
- Job staleness asks whether a particular job target has stopped progressing.
- Current settings include online grace and job stale-after thresholds. Environment-variable overrides can supersede stored values.
- The current defaults and allowed ranges are documented in Project Handoff and runtime settings. They are not an Agent performance-monitoring interval.

Duplicate matching uses normalized SMBIOS UUID as a strong signal and serial + manufacturer + model as a fallback. Placeholder identifiers must not be treated as reliable matches. An administrator reviews candidates and selects a canonical device.

## 10. Job lifecycle: create, claim, execute, report and reconcile

**Server implemented:** job creation/targeting, claims, attempts, stale alerts, claim resolution and audit.  
**Agent implemented:** inventory refresh and constrained service control executors, local in-flight job journal and result reporting.  
**Missing:** most management executors, push delivery, robust automatic retry and complete live operational qualification.

~~~mermaid
sequenceDiagram
    actor Operator
    participant UI as Main Console
    participant Server as Job API / scheduler
    participant DB as SQLite
    participant Agent
    participant OS as Endpoint OS
    Operator->>UI: Select device/group and create action
    UI->>Server: POST /api/v1/jobs
    Server->>DB: Authorize, resolve targets and persist job/target snapshot
    Server-->>UI: Job accepted and target states
    loop Agent poll cycle
      Agent->>Server: GET /devices/{id}/jobs/next
      Server->>DB: Atomically claim one queued target
      DB-->>Server: Claim ID and attempt
      Server-->>Agent: Job payload, claim ID and attempt
    end
    Agent->>Agent: Persist received phase in local journal
    Agent->>Server: POST job result status=started
    Server->>DB: Validate current claim and record start
    Server-->>Agent: Started acknowledgement
    Agent->>Agent: Validate typed action and execution parameters
    Agent->>OS: Run implemented executor only
    OS-->>Agent: Exit/result information
    Agent->>Agent: Persist reporting phase and final result
    Agent->>Server: POST result with same claim ID
    Server->>DB: Validate claim; persist terminal outcome and audit
    Server-->>Agent: Acknowledge / already_recorded
    Agent->>Agent: Clear local journal after acknowledgement
    Server-->>UI: Updated per-device status
~~~

### Current job request/result rules

The documented Agent API includes:
- POST /api/v1/enrollment
- POST /api/v1/devices/{id}/heartbeat
- POST /api/v1/devices/{id}/inventory
- GET /api/v1/devices/{id}/jobs/next
- POST /api/v1/devices/{id}/jobs/{job}/result
- GET /api/v1/devices/{id}/jobs/{job}/claims/{claim}

The Agent polls approximately every 30 seconds and claims at most one job per poll. The server assigns a claim ID and attempt number. Old claim results are rejected; duplicate terminal results for the same claim and same outcome can be acknowledged as already recorded. This does not guarantee exactly-once execution.

The Agent persists job phases in its existing protected configuration file. It does not blindly repeat an uncertain action after restart. If a claim is stale, server-authorized reconciliation determines whether the exact local journal entry can be retired. An administrator's alert acknowledgement is not the same as deciding that a job executed successfully.

### Current executor coverage

| Action | State |
|---|---|
| inventory.refresh | Implemented; uploads the five current inventory categories. |
| service.control | Initial implementation; constrained start/stop/restart/enable/disable operations. |
| patch.scan / patch.install | Not implemented in Agent. |
| software.install / software.uninstall | Not implemented in Agent. |
| configuration.apply | Not implemented in Agent. |
| device.reboot / device.shutdown | Not implemented in Agent. |
| agent.update | Not implemented in Agent. |

The server may validate or queue an action name even when the current Agent cannot execute it. Unsupported actions return an executor-not-implemented outcome. No unrestricted remote shell is provided or intended by default.

### Current reliability boundaries

- The server has a 10-minute receive lease for targets claimed but not acknowledged as started.
- Stale claim IDs prevent a late response from overwriting a newer attempt.
- The Agent persists received/starting/executing/reporting phases.
- An uncertain in-progress action is reported as unknown rather than automatically replayed.
- Current retry after an operator resolution is manual and limited to selected safe operations.
- No immediate push channel delivers operator decisions to a running Agent.
- General automatic retry/backoff/jitter, job expiry, cancellation/pause, per-action idempotency and full network partition recovery are incomplete.

## 11. Certificate Authority and certificate lifecycle

**Implemented foundations:** purpose-bound X.509 validation, two-tier CA generation/storage, Setup CSR/import/issuance workflows, browser HTTPS runtime, certificate/CA metadata inventory, CRL foundations and operator-reviewed revocation.  
**Partial:** renewal staging and runtime integration/qualification.  
**Not complete:** Agent rotation, proof-of-possession cutover, full old-certificate revocation workflow and recovery qualification.

~~~mermaid
flowchart TD
    Root["Offline root CA generated on trusted Setup workstation"]
    Export["Encrypted offline-root backup kept separately"]
    IntCSR["Master generates online intermediate key and CSR"]
    Sign["Offline root signs intermediate CSR"]
    Install["Install public root/intermediate trust chain on Master"]
    LeafCSR["Target service or Agent generates key and CSR locally"]
    Validate["Validate CSR signature, exact SAN, EKU, purpose, key and identity"]
    Issue["Issuing intermediate signs leaf certificate"]
    Store["Store private key in role-protected location; store public chain"]
    Inspect["Maintenance inspects public metadata, trust, expiry and activation"]
    Use["Runtime presents certificate for its specific purpose"]
    Stage["Create replacement key/CSR and stage candidate"]
    Activate["Prove possession and activate replacement"]
    RevokeOld["Revoke old certificate and publish updated CRL"]
    Recover["Inspect and explicitly recover interrupted rotation"]
    Root --> Export
    Root --> Sign
    IntCSR --> Sign --> Install
    Install --> Validate
    LeafCSR --> Validate --> Issue --> Store --> Inspect --> Use
    Use --> Stage
    Stage -. "Agent-side renewal/activation incomplete" .-> Activate
    Activate --> RevokeOld --> Recover
~~~

### Certificate purpose separation

| Identity | Use |
|---|---|
| Master browser HTTPS | Browser console and same-origin browser API TLS. |
| Master internal-service client | Master to local NATS mTLS client identity. |
| NATS internal-service server | NATS TLS server identity. |
| NATS internal-service client | Prepared internal service / cluster-client role; not general Agent identity. |
| Endpoint device | Per-device client-auth identity for the dedicated Agent mTLS API. |

X.509 validation checks the certificate chain, validity period, key pair, SAN identity, role-specific EKU/key usage and strength. A valid certificate for one purpose must not be accepted as a different purpose. CA signing keys and leaf private keys are not exposed to the Maintenance UI.

### Owner-approved certificate policy and current implementation mismatch

**OWNER-APPROVED policy:** a 365-day endpoint leaf lifetime default and a 90-day-before-expiry renewal window default, both customer-configurable through server-side settings. **CURRENT IMPLEMENTATION — NOT APPROVED POLICY:** code currently uses a hard-coded 90-day leaf lifetime and a 30-day renewal-staging window. This mismatch must be corrected before the certificate lifecycle is considered complete.

The owner's intended policy is:
- 365-day leaf lifetime as a default;
- renewal starts 90 days before expiry as a default;
- both values are customer-configurable from server-side settings;
- if a certificate is already inside the renewal window, renewal should be eligible as soon as possible.

This policy is not yet implemented as a complete configurable lifecycle. Do not silently treat the present 90-day/30-day code values as the approved final customer policy.

### Renewal/rotation steps still required

1. Agent generates and securely stores a second private key and CSR.
2. Agent submits the CSR over the currently valid device identity.
3. Server validates and stages a replacement certificate.
4. Agent verifies the candidate against its staged private key and persists operation/rotation identity.
5. Agent proves possession of the new private key.
6. Server atomically activates the replacement identity with defined overlap/recovery semantics.
7. Old certificate is revoked only after the new identity works.
8. Updated CRL is published and all relevant validators reject the old identity.
9. Interrupted stages can be inspected and explicitly recovered without discarding the only working identity.

The Agent-side staging, proof-of-possession activation and complete end-to-end revocation/recovery lifecycle remain incomplete. CA root/intermediate backup interoperability and disaster recovery require real qualification.

## 12. Server-to-NATS lifecycle — optional internal health channel only

**Current scope:** the Master Go process can create an optional outbound mTLS client connection to the local NATS service. Its current business purpose is a narrow, authorized health probe. NATS is not the Agent command channel and does not replace the direct HTTPS machine API.

~~~mermaid
sequenceDiagram
    participant Setup as Setup / installer
    participant Files as Protected PKI and NATS configuration
    participant NATS as Local NATS service
    participant Master as Euryphos Server
    Setup->>Files: Provision NATS service identity, config and subject ACL
    Setup->>NATS: Validate config and perform approved service activation
    NATS-->>Setup: Service readiness
    Note over Master: EURYPHOS_NATS_ENABLED is false by default
    alt Master NATS explicitly enabled
      Master->>Files: Load Master client key, certificate and trust
      Master->>NATS: Open TLS connection with client certificate
      NATS->>NATS: Validate client identity and authorization ACL
      Master->>NATS: Publish/request only the health-probe subject
      NATS-->>Master: Authorized health-probe response
      Master->>Master: Continue application startup
    else Disabled
      Master->>Master: Skip NATS connection entirely
    end
    Note over Master,NATS: Broker unavailable or invalid identity while enabled: startup fails closed
~~~

**Flow details**
1. Setup/installer prepares the pinned NATS binary, dedicated OS account, root-protected configuration and role-specific certificate files.
2. The NATS server presents its own TLS server identity. The Master uses a distinct internal-service client identity and validates the broker trust chain and hostname.
3. NATS validates the Master client identity and applies the configured subject ACL. Trust in the CA does not grant arbitrary publish/subscribe permission.
4. The current Master integration performs a narrow authorized health-probe round trip. It does not produce jobs, consume endpoint results or maintain Agent subscriptions.
5. If NATS is disabled, the Master does not connect. If explicitly enabled but the connection, certificate or health probe fails, the Master startup path fails rather than silently claiming broker health.

**Current status:** NATS packaging, protected identity/configuration and Master mTLS health-probe foundations exist. The application-level connection remains optional and disabled by default. The exact use of NATS beyond this narrow check is not established.

## 12A. Agent-to-NATS lifecycle — not implemented and not approved

<badge>NOT IMPLEMENTED</badge>

There is no working Agent-to-NATS transport in either repository. The Agent has no NATS client configuration, broker credential, persistent subscription, publish/subscribe subject or NATS reconnection lifecycle. No Agent message should be routed through NATS in diagrams as though it were operational.

~~~mermaid
flowchart LR
    Agent["Headless Euryphos-Agent"] -->|"Current active path: outbound HTTPS polling"| API["Euryphos Server machine API"]
    Agent -.->|"No NATS session, publish or subscription exists"| NATS["NATS broker"]
    NATS -.->|"No broker dispatch to Agent"| Agent
~~~

**Current operational path:** the Agent initiates HTTPS requests to the Server for enrollment, heartbeat, inventory, job polling and result reporting. The Server returns a job only when the Agent polls and a target is eligible. There is no server-push or broker-based dispatch to an idle Agent.

**Owner decision required before any Agent-to-NATS implementation:** whether a persistent channel is required at all; what latency and offline/durable-delivery behavior is needed; how per-device identity and subject authorization work; how endpoint certificates are provisioned/revoked; and how reconnect, acknowledgement, replay protection, backpressure and broker failure behave. Do not add Agent NATS transport, shared fleet credentials or per-device subjects until explicitly approved.


## 13. Deployment, upgrade, backup and restore lifecycle

**Implemented foundations:** Setup-driven SSH deployment, installer, service unit, SQLite maintenance/backup/restore paths, release verification machinery and single-node application update transactions.  
**Qualification pending:** actual disposable target installation, upgrade, restore, reboot and failure/recovery drills.

~~~mermaid
flowchart TD
    Workstation["Setup on administrator workstation"]
    Verify["Verify SSH host key and target identity"]
    Preflight["Inspect OS, resources, ports, repositories and existing state"]
    Plan["Generate exact plan and source/artifact fingerprints"]
    Approve["Operator reviews and approves exact plan"]
    Install["Install application files, service and local data paths"]
    Bootstrap["Start Master, health-check, initialize SQLite and create first admin"]
    Backup["Create verified SQLite online backup"]
    Update["Stage verified application release in inactive location"]
    Inspect["Inspect staged release and target state"]
    Activate["Explicit approval-bound activation transaction"]
    VerifyAfter["Health-check app, API, SQLite and deployment invariants"]
    Rollback["Restore prior release/config/database state when verified safe"]
    Recovery["Inspect interrupted state; explicit recovery/reconciliation"]
    Workstation --> Verify --> Preflight --> Plan --> Approve --> Install --> Bootstrap
    Bootstrap --> Backup --> Update --> Inspect --> Activate --> VerifyAfter
    VerifyAfter -->|pass| Done["Record success and audit outcome"]
    VerifyAfter -->|fail| Rollback --> Recovery
    Activate -. interruption .-> Recovery
~~~

### Database and restore constraints

- SQLite is embedded and local to the Main Server host.
- WAL mode and a bounded connection pool support the current single-node design.
- SQLite writes are serialized; multiple server replicas must not share the same SQLite database file.
- Use SQLite's online backup API or a tested quiesced procedure. Copying only the main DB file while WAL is active can omit data.
- Backup verification includes integrity and foreign-key checks and required application invariants.
- Host-side restore is a deliberate operation with a pre-restore snapshot and post-restart health check; failed health checks should trigger compensating rollback.
- An off-host copy is required for protection against CT/host/storage loss. A label supplied by an operator does not prove physical off-host separation.

### Deployment qualification still required

- Run the full install, upgrade, repair, uninstall, restore and reboot cases on disposable Debian 13.
- Exercise the current DNF/RPM/SELinux paths on actual RHEL/Rocky/AlmaLinux targets before claiming support.
- Verify installed release artifacts and provenance through an actual approved tagged release.
- Run failure injection for interrupted writes, service restart, activation and rollback.
- Record real target results separately from CI results.

## 14. Audit and trust boundaries across all flows

Audit should make it possible to reconstruct:
- which administrator requested an operation;
- which role or authorization permitted it;
- which devices/groups were selected at the time;
- which immutable target snapshot was created;
- when each device claimed and started its operation;
- which attempt/claim ID was used;
- what the Agent reported;
- whether a result was verified or remains unknown;
- who acknowledged, resolved or retried an exception;
- whether a device/certificate/account was revoked or changed.

The current server includes administrator session/account auditing, fleet audit events, job/alert events and a separate Maintenance audit for Setup PKI operations. The remaining work is to verify that every new management executor and every state-changing cross-component path produces complete, correlated evidence.

## 15. Missing functionality and recommended correction order

This section is a gap assessment from the 2026-12-02 repository documentation and implementation checkpoints. It is not an instruction to expand scope beyond the product owner's requirements. Items described as conditional should be approved before implementation.

### Priority 1 — Complete and prove the secure end-to-end device lifecycle

- Execute the full install → enroll → pending → approve → certificate issue → mTLS → heartbeat → inventory → job → result → revoke sequence on a disposable Debian 13 server and endpoint.
- Verify valid identity succeeds, while bearer-only on the mTLS listener, missing certificate, wrong device, pending device, merged alias where disallowed, expired certificate and CRL-revoked certificate fail.
- Verify browser HTTPS and Setup continue working independently.
- Keep the Agent mTLS listener disabled for live endpoints until this qualification passes.

### Priority 2 — Enforce a production-safe API ingress

- Make production Agent enrollment and device API traffic use a TLS-protected ingress.
- Verify after PR #51 that no plaintext compatibility listener, HTTP health check or HTTP Setup handoff remains; qualify this on Debian 13.
- Do not confuse browser HTTPS with Agent API transport security.
- Complete the opt-in mTLS cutover and document a safe migration from bearer-based API access.
- Verify actual listener exposure, firewall behavior, certificate trust and host restart behavior.

### Priority 3 — Complete and correct certificate policy and rotation

- Replace hard-coded certificate lifetime and renewal eligibility with centrally managed, validated customer settings.
- Implement the owner's stated defaults: 365-day lifetime and a 90-day renewal window, configurable by the customer.
- Implement Agent-side staged renewal, proof of possession, safe activation, old-certificate revocation, CRL publication and interrupted-rotation recovery.
- Exercise root/intermediate backup, recovery and key compromise procedures on disposable targets.
- Do not revoke the last working identity before the replacement identity is proven usable.

### Priority 4 — Make job delivery dependable

- Implement bounded retry/backoff/jitter and clear job deadlines/expiry.
- Add cancellation/pause where a safe action-specific interruption contract exists.
- Define idempotency and retry safety per action. Do not automatically replay non-idempotent actions with an unknown outcome.
- Add fleet concurrency limits, staged deployment/rollout controls and maintenance-window behavior.
- Improve disconnected endpoint and server-restart reconciliation.
- Provide immediate command delivery only after an approved, authenticated persistent transport exists.

### Priority 5 — Implement the management operations

- Patch scan and patch install for the supported package/update mechanisms.
- Approved software installation and removal.
- Desired-state configuration application and drift verification.
- Safe reboot/shutdown with reconnect and post-action verification.
- Signed Agent self-update with artifact verification, staging, rollback and recovery.
- Each executor requires server-side authorization, typed validated arguments, bounded execution, timeouts, truthful results and audit evidence.

### Priority 6 — Complete inventory and performance visibility

- Fill the originally required device fields consistently across supported platform providers.
- Improve Wi-Fi, DHCP, network transitions, disk health, storage topology and Windows software coverage.
- Add a separate performance telemetry pipeline for CPU, memory pressure, disk I/O and network rates; do not overload inventory snapshots or heartbeat.
- Add time-range storage/query/rendering, freshness states, collection failure states and bounded retention.
- Preserve unknown/unavailable values as unknown; never convert missing facts to false or zero.

### Priority 7 — Complete endpoint platform lifecycles

- Replace the Linux Agent's root-running service model with least-privilege execution and narrowly scoped privileged operations.
- Complete the Windows installer/service lifecycle, ACL hardening, DPAPI-backed secret/key storage and actual endpoint tests.
- Qualify Debian, Ubuntu, Arch/CachyOS and Fedora/Nobara on real VMs; add image-aware Bazzite handling before claiming Atomic compatibility.
- Keep macOS as a later native implementation with Keychain, LaunchDaemon and signed/notarized packaging.
- Do not claim support from cross-builds or package-manager detection alone.

### Priority 8 — Finish server deployment and operational recovery

- Qualify Debian 13 install/upgrade/restore/reboot and failure recovery.
- Qualify RHEL/Rocky/AlmaLinux DNF/RPM/systemd/SELinux paths on real hosts.
- Publish approved tagged releases and verify the actual release artifacts/provenance through installers.
- Run restore, activation, interrupted-update and reboot drills; preserve evidence for each supported platform.
- Establish supported fleet capacity through workload and scale tests.

### Priority 9 — Mature the API and enterprise data controls

- Define a versioned server-Agent API contract and compatibility policy.
- Add structured errors and consistent request/response validation.
- Implement token rotation, replay resistance and idempotency protections.
- Complete rate/request-size/resource limits and supported custom CA/proxy behavior.
- Implement and document inventory-history and audit retention controls.
- Validate data access/export permissions and audit coverage for sensitive endpoint information.
- Benchmark SQLite under realistic inventory/job/reporting workloads before asserting a supported fleet size.

### Priority 10 — Decide whether persistent NATS is actually required

The packaged NATS runtime and optional Master health probe exist; Agent persistent messaging does not. **Agent NATS/WSS transport is not owner-approved.** The owner-approved direction is direct HTTPS machine API communication. Do not build Agent NATS transport unless the owner changes that decision. Whether the server-internal NATS service should remain is still open (DEC-012).

## 16. Documentation and scope discrepancies to reconcile

The current repository handoffs should be synchronized before using them as the sole implementation status source:

1. The server handoff describes schema migration markers through version 15 in one section, while the staged device certificate renewal checkpoint describes schema version 16. Confirm the actual current schema version and correct the older statement.
2. Some server README statements describe NATS as not integrated into the Master runtime, while later checkpoints document an optional Master mTLS client and authorized health probe. The accurate distinction is that the optional Master probe exists; Agent persistent/business messaging does not.
3. Some older deployment wording calls Debian the only implemented installer target, while later work adds DNF/RPM/SELinux source paths. The accurate distinction is that Red Hat-family implementation foundations exist, but runtime qualification and release consumption remain pending.
4. The Agent handoff contains older statements about the Agent mTLS client not being merged, followed by newer sections recording its merged implementation. Remove or clearly mark the stale statements.
5. Current certificate lifetime and renewal thresholds (90-day leaf / 30-day eligibility) do not match the owner's stated desired customer-configurable defaults (365-day leaf / 90-day renewal window).
6. The current handoff describes Euryphos as 100% free in one place, while the Agent handoff describes personal-use material with a separate corporate license. The owner's stated licensing preference is personal use free and corporate use licensed. Reconcile server and Agent license documentation and source provenance before any release.
7. The server handoff refers to a future external database backend candidate. SQLite remains the current embedded database. Do not implement or promise another database backend without an explicit product decision.

## 17. Recommended milestone sequence

Use one independently testable outcome per milestone. Keep implementation, focused tests and required documentation together. Keep CI verification separate from real-target qualification.

1. Disposable Debian 13 end-to-end qualification of the already-implemented Agent mTLS lifecycle.
2. Production API ingress restriction and verified secure Agent enrollment/API configuration.
3. Customer-configurable certificate lifetime/renewal settings using the owner's policy defaults.
4. Agent-side certificate renewal staging and proof-of-possession activation.
5. Old-certificate revocation, CRL publication and interrupted-rotation recovery.
6. Agent communication reliability and claim/job reconciliation improvements.
7. First complete patch discovery and reporting executor.
8. First controlled patch deployment executor with reboot-required handling.
9. Approved software deployment/removal.
10. Desired-state configuration and drift verification.
11. Separate performance telemetry vertical slice.
12. Windows native Agent service/identity lifecycle and qualification.
13. Linux distribution qualification batches.
14. Server release, recovery and platform qualification gates.
15. Scale, retention, reporting and optional persistent NATS decision.

This is a dependency-oriented order, not authorization to add features that were never part of the approved product requirements. Reconcile each item against the original project plan before expanding scope.

## 18. Production-readiness rule

Euryphos must not be called production-ready or a platform supported until its real installation, service lifecycle, secure enrollment, identity validation, inventory, job execution, result verification, upgrade, rollback and recovery paths pass documented target qualification.

Passing CI proves the tested code passed automated checks. It does not prove a server and endpoint can be installed, communicate, operate and recover safely in a real environment.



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


## Scalability flow — target architecture, not current deployment

The following is a **conceptual scaling flow**, not a claim that these distributed components are implemented or owner-approved. It illustrates the scaling concerns to be resolved before selecting a topology.

```mermaid
flowchart TD
    A[Admin Console] -->|HTTPS admin operations| B[Control Plane API]
    C[Endpoint Agents] -->|Outbound HTTPS machine API| D[Ingress and Identity Validation]
    D --> E[Device and Policy Services]
    E --> F[Durable Job and State Store]
    E --> G[Inventory Ingestion]
    G --> H[Partitioned Inventory Storage]
    F --> I[Job Dispatch and Result Reconciliation]
    I --> D
    E --> J[Certificate and Identity Lifecycle]
    E --> K[Audit Pipeline]
    F --> L[Horizontal partition / shard boundaries]
    H --> L
    K --> M[Retention, export and security monitoring]
```

**Owner decisions still required:** whether this logical separation maps to processes, services or deployment tiers; how data is partitioned; whether/where a broker is used; consistency and failover guarantees; and which database/storage technologies are acceptable. Direct Agent HTTPS is the approved communication direction; the specific dispatch mechanism beyond the current polling implementation remains open.

