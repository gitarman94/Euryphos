# Euryphos — Component Lifecycle Reference

**Snapshot:** 2026-12-03  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)

This reference documents the system's separate runtime and operational flows. Each section identifies the participants, transport, identity, state changes, failure behavior and implementation status.

## One-minute orientation

**This is a technical reference, not an operator walkthrough.** Each flow below stands on its own; read only the component involved in the question.

| Need to understand | Go to |
|---|---|
| Agent connection, enrollment and message delivery | **2A, 2D, 6–8, 10, 12** |
| Server storage and durable state | **2B, 8, 13** |
| NATS routing, broker scale and recovery | **2C, 2D, 12** |
| HTTPS ingress and administrator sessions | **3–4** |
| Setup install, upgrade and recovery | **5, 13** |
| Device identity, certificates and revocation | **6–7, 11** |
| Jobs, results and reconciliation | **10** |
| Audit, missing functionality and implementation order | **14–18** |

**Read every status label literally:** approved target, current implementation, CI-passed and production-qualified are different states.

~~~mermaid
flowchart LR
    Admin["Administrator"] -->|"HTTPS"| Master["Master"]
    Master <-->|"Durable state"| DB[("SQLite")]
    Agent["Endpoint Agent"] -.->|"Approved target: NATS/WSS/TLS · TCP 443"| NATS["NATS broker tier"]
    NATS -.->|"Events / commands"| Master
    Setup["Setup workstation"] -->|"Verified SSH + HTTPS handoff"| Master
~~~

**Current gap:** the Agent-to-NATS path is approved but not implemented. Main still uses legacy HTTP polling; NATS is currently only a local Master health-probe foundation.

## Deployment baseline

Euryphos has three independently deployable server-side components: **Master**, **SQL database** and **NATS**. They may all run on one server, each run on its own server, or use any supported combination of co-location and separation. Placement is determined by the deployment environment; there are no fixed small-department and enterprise architectures. The current implementation still supports Master + local SQLite and an optional local NATS node. Remote SQL, remote NATS and multi-node orchestration are not yet implemented or qualified.

**OWNER-APPROVED TARGET (DEC-053; Agent edge transport refined by DEC-085):** Agents initiate and maintain persistent outbound NATS over WSS/TLS connections to the NATS tier on TCP 443. WSS starts with an HTTPS-style HTTP Upgrade handshake, then carries the NATS protocol over a persistent encrypted full-duplex WebSocket; it is not ordinary HTTPS request/response traffic. NATS remains the message switch between Agents and Master services. Master publishes jobs, commands and policies; Agents publish heartbeat/presence, inventory, telemetry, acknowledgements, progress and results. Private Server-to-broker and broker-cluster links use native NATS/TLS. The broker routes messages; SQLite remains authoritative for Server device and application state.

For scale, use multiple independent NATS clusters rather than one enormous flat cluster. Each cluster accepts Agent connections. NATS gateways connect clusters into a supercluster; leaf nodes are available for remote/edge networks that can only establish outbound broker links. When an external load balancer is deployed, Agents use one stable public NATS URL and reconnect through that same endpoint; internal backend addresses must not be advertised to endpoint clients. The load balancer distributes new TCP/TLS connections across healthy NATS nodes. Cluster size, gateway count and Agent distribution are selected by load tests, not fixed assumptions.

NATS' default `max_connections` is 65,536 active client connections **per server process**. It is configurable and is not a universal hard limit or a million-client-per-node promise. Practical capacity depends on file descriptors, memory, TCP buffers, TLS handshake/reconnect rate, CPU, packet rate and message throughput. One NIC and one listening TCP port can serve many simultaneous connections; NIC count is driven by throughput, redundancy and network design, not one NIC per Agent.

The Agent broker trust contract requires validation against the dedicated provisioned NATS trust bundle using standard Go TLS verification: PKIX chain, certificate validity, ServerAuth EKU and DNS/IP SAN matching against the configured broker endpoint. The Agent then independently requires the exact provisioned SPIFFE URI identity. DEC-088 supersedes the former DEC-085 no-DNS-match exception. Keep `InsecureSkipVerify=false`; do not use a blank ServerName, custom verifier that replaces hostname verification, or any TLS bypass. The NATS trust bundle remains scoped to broker certificates, and the Agent presents its unique device certificate for mutual TLS with device-scoped broker permissions. Normal Agent authentication is a unique Server-issued per-device X.509 certificate, with strict per-device subject authorization. **Initial bootstrap uses the owner-approved reusable shared credential shipped in the installer/package or XML configuration.** It is deliberately extractable and authorizes only restricted enrollment; it is never a normal Agent identity and does not grant fleet, other-device, arbitrary Server API, command, Agent-to-Agent or relay/proxy access. Credential scope, rotation and abuse controls remain open; lost-device identity recovery is a separate open decision.

**CURRENT IMPLEMENTATION (2026-12-07):** one-time Agent WSS/NATS bootstrap enrollment, UUID-bound CSR/certificate issuance and certificate-authenticated per-device ACLs are merged and live-qualified. Agent PR #30/Server PR #84 provide the normal service's opt-in long-lived device-certificate NATS session, readiness, bounded retry, broker reconnect, broker-restart recovery and graceful shutdown. Server PR #85 adds a transactional per-device Core NATS work-notification outbox and exact application-receipt tracking; Agent PR #31 adds encrypted message-ID inbox deduplication and immediate wake-up, and PR #32 adds regression coverage. The pinned NATS Server 2.15.3 live test proves durable inbox receipt, broker restart, duplicate replay and re-acknowledgement. The Server WSS listener remains loopback-only. The notification only wakes the Agent: SQL job/claim state and HTTPS start/heartbeat/final-result handling remain authoritative. NATS result/progress transport, logical check-in/policy/event delivery, external broker ingress, clustering and scale qualification remain unimplemented.

## Deployment placement and boundaries

- **Master:** application logic, authorization, job orchestration, device state transitions, admin/web endpoints and audit orchestration. The Master is an NATS client and SQL client; it does not maintain the fleet's TCP sessions itself.
- **SQL database:** authoritative device, inventory, job, claim, audit and policy state. Current implementation is local SQLite on the Master host. SQLite must never be placed on a network share or opened by multiple Masters. A separate SQL deployment requires a supported client/server backend; no replacement engine is selected or implemented.
- **NATS:** persistent Agent connection termination and message routing. It may run on the Master host or on separate nodes, as a single broker or a cluster. The Agent-facing listener accepts WSS/TLS on TCP 443; private Master-to-broker and broker-cluster links use native NATS/TLS. An external SNI-aware L4 load balancer is optional for shared-IP ingress and distributing new Agent connections across healthy NATS nodes.
- **Agent:** establishes only outbound connections to its assigned broker endpoints. It never connects directly to SQLite or requires a Server-initiated TCP connection.
- **Administrator browser / Setup:** uses HTTPS to the Master or the loopback-only Setup interface. This is separate from Agent NATS transport.

## System connection map

| Initiator | Destination | Purpose | Transport and identity |
|---|---|---|---|
| Administrator browser | Master Console / Maintenance | Fleet and server administration | HTTPS; administrator session and CSRF validation |
| Setup workstation | Server host | Install, inspect, upgrade and recover deployment | Verified SSH; Setup's local UI uses loopback HTTPS; remote Setup API operations use CA-verified HTTPS |
| Agent | Stable public NATS endpoint | Enrollment after bootstrap, liveness, inventory, telemetry, jobs, policy, acknowledgements and results | Persistent outbound NATS over WSS/TLS on TCP 443; SNI routing only; provisioned CA + exact SPIFFE broker identity allowlist; per-device mTLS and scoped subjects |
| Master services | NATS cluster(s) | Publish commands/jobs/policies; consume Agent events/results | Master service identity over TLS/mTLS; server-side subject permissions |
| Master | Database | Durable system-of-record reads/writes | Local SQLite today; separate backend required for remote deployment |
| NATS cluster | Other NATS clusters | Inter-cluster message routing | NATS gateways; topology and trust policy to be implemented |
| Edge NATS node (optional) | Regional NATS cluster | Outbound broker bridge for constrained/remote sites | NATS leaf-node connection; optional, not one per Agent |

## Reading status

- **Implemented:** runtime behavior and tests exist.
- **Partial:** some steps exist; the complete lifecycle is unfinished.
- **Proposed / not approved:** no implementation should proceed without an owner decision.
- **CI passed:** automated checks passed for the named commit; target qualification is separate.
- **Qualification pending:** real target or end-to-end validation remains outstanding.

For asynchronous work, distinguish queueing, claim, execution and verified result. For certificates, distinguish stored material from the identity currently loaded by the service.

## 2. Runtime lifecycles

### 2A. Endpoint management — Agent ↔ NATS ↔ Master

**OWNER-APPROVED TARGET (DEC-053/DEC-085):** the Agent maintains an outbound NATS over WSS/TLS connection to its assigned broker cluster on TCP 443. NATS, not the Master HTTP process, terminates and maintains the fleet's persistent sessions. The Master also connects to NATS over its private native NATS/TLS service path. The broker routes messages between them. There is no Agent job-poll request to the Master, and the Master never opens an inbound connection to an endpoint.

#### Agent connection and authentication

1. The endpoint deployment system installs and configures the Agent locally.
2. The Agent loads its dedicated public NATS trust root and XML configuration. For a not-yet-enrolled endpoint, the configuration/package also carries the reusable shared bootstrap credential; treat it as extractable by anyone who obtains the package, even though installed files should be protected from ordinary local users. After enrollment, the Agent uses its protected individual device private key and issued certificate instead.
3. The Agent opens an outbound WSS/TLS connection to one of its configured NATS broker WSS URLs on TCP 443. It performs an HTTPS-style WebSocket Upgrade; after the upgrade, the persistent connection carries the NATS protocol.
4. It validates the broker certificate chain, validity and server-authentication purpose using the dedicated provisioned NATS trust root, using standard DNS/IP SAN verification plus an exact provisioned SPIFFE URI check. Normal certificate verification remains enabled.
5. NATS authenticates a unique Server-issued device certificate for normal Agent operation and enforces permissions scoped to that device's subjects. During first enrollment only, the package-shared bootstrap credential is accepted on a separate restricted bootstrap path; it cannot authenticate as a normal device or subscribe to ordinary device subjects.
6. The Agent subscribes to its device-scoped command/policy subjects and publishes its connect/resume event.
7. The Master receives the event through NATS, validates the device state and reconciles any durable work from the database.

**First enrollment is owner-decided:** the reusable package-shared credential authorizes restricted enrollment only; its exact scope, rotation, quota and abuse controls remain open. **Existing-device identity recovery is still open** and must use a separately designed, audited recovery proof. Enrollment is authenticated and restricted; successful authorized new enrollment does not require manual device approval.

#### Live message flow

The Master writes job/policy intent and target state to the database before dispatch. It publishes a delivery event to the Agent's NATS subject. The Agent receives the event on its already-open connection, validates the message and local action contract, journals it, and publishes receipt/start/progress/result events back through NATS. The Master validates the correlation IDs and current device/job state, commits updates and publishes acknowledgements or further commands.

**Message classes:** enrollment request/response; Agent connect/disconnect and liveness; heartbeat/presence; inventory batches; telemetry batches; job/policy delivery; received/started/progress/terminal acknowledgements; result/error; certificate renewal and revocation notices; server-directed control notices.

**Delivery contract:** Core NATS is the live switch; it does not retain messages for disconnected subscribers. Euryphos keeps durable job/claim state and a dispatch outbox in Server SQLite, plus accepted notifications and pending execution state in the Agent encrypted SQLite journal. The first live-qualified slice implements stable message IDs, per-device work-available notifications, application receipts, bounded retry, reconnect replay and duplicate suppression. A receipt confirms that a wake notification is durably journaled; it does not mean the job has been claimed or completed. Next, add progress/final-result messages and acknowledgements backed by the existing claim IDs and pending-job journal. Evaluate JetStream only for explicitly retained/replicated workloads after capacity and topology tests; do not create one durable consumer per Agent by default. SQL and the local Agent journal remain the sources of truth.

#### Current implementation — not the target

The Agent now enrolls through the restricted NATS bootstrap exchange and can hold a persistent certificate-authenticated WSS session. For jobs, the Master persists a per-device `work_available` wake-up in its SQL outbox and publishes it over Core NATS; the Agent validates and encrypts the event, deduplicates by stable ID, returns an application receipt and wakes its existing claim loop. After waking, the Agent still uses the HTTPS API to claim the SQL job and submit start/heartbeat/final results. The Agent's encrypted pending-job journal and Server SQL claim/lease state protect interrupted execution. Durable NATS progress/final-result events and logical check-in/policy/event delivery are the next transport work. The WSS listener remains loopback-only; external/clustered broker topology is not yet implemented or qualified.

### 2B. Durable data — Server ↔ SQLite

**CURRENT IMPLEMENTATION:** SQLite is the durable system of record on the Master host. The Server owns normal application writes; Agents send data through the HTTPS API and never connect directly to the database.

#### Startup and readiness

~~~mermaid
flowchart TD
    Start["Master process starts"] --> Open["Open protected local SQLite file"]
    Open --> Configure["Enable WAL, foreign keys and bounded connection pool"]
    Configure --> Ping["Verify database connection"]
    Ping --> Schema["Run in-code schema initialization and upgrades"]
    Schema --> Ready["Database ready; application startup continues"]
    Open -->|"Failure"| Stop["Abort startup"]
    Ping -->|"Failure"| Stop
    Schema -->|"Failure"| Stop
~~~

#### Request write transaction

~~~mermaid
flowchart TD
    Request["Authorized request reaches business handler"] --> Validate["Validate input"]
    Validate -->|"Invalid"| Reject["Return validation error; no commit"]
    Validate -->|"Valid"| Begin["Begin SQLite transaction"]
    Begin -->|"SQL error"| Error["Return error; no success response"]
    Begin --> Read["Read current records and constraints"]
    Read --> State{"Current state permits change?"}
    State -->|"No"| Rollback["Rollback transaction"]
    State -->|"Yes"| Write["Apply related state changes"]
    Write --> Audit{"Coupled audit record required?"}
    Audit -->|"Yes"| AuditWrite["Write audit event in the same transaction"]
    Audit -->|"No"| Commit["Commit transaction"]
    AuditWrite --> Commit
    Commit -->|"Success"| Success["Return success after commit"]
    Commit -->|"Failure"| Error
    Read -->|"SQL error"| Rollback
    Write -->|"SQL error"| Rollback
    AuditWrite -->|"SQL error"| Rollback
    Rollback --> Error
~~~

**Database behavior:** the current SQLite configuration uses WAL, foreign keys, a 10-second busy timeout, synchronous NORMAL and a bounded eight-connection pool. WAL permits concurrent readers; SQLite still serializes writers. The schema is defined and initialized in Go; there is no separate SQL migration file.

Handlers use explicit transactions where related state changes must commit or roll back together. Audit records are included in that transaction when the operation requires coupled business and audit persistence. Read-only requests do not need a write transaction.

**Backup and recovery:** use SQLite's online backup API or a tested quiesced procedure. Verify integrity, foreign keys and required application invariants before restore activation. Preserve file ownership and permissions. A database failure, failed startup check or schema initialization error blocks readiness; an uncommitted operation must never be reported as successful.

**Placement boundary:** SQLite is a single-host database, not a network database server. Multiple Master processes must not share the same SQLite file. The owner-directed option to place the SQL role on a dedicated node requires a separate supported SQL backend, dialect-aware schema and query behavior, protected remote credentials, connection handling, backups and end-to-end failure testing. That backend is not implemented today.

### 2C. Broker routing — Master ↔ NATS

**OWNER-APPROVED TARGET:** NATS is the Agent message switch and the Master communicates with endpoint Agents through NATS. Master workers publish to device-scoped subjects and subscribe to authorized Agent event/result subjects. The Master remains responsible for authorization, state transitions, policy/job evaluation and database commits.

**CURRENT IMPLEMENTATION:** the Master connects to a loopback NATS service using its protected mTLS identity, runs the auth-callout, publishes transactional per-device `work_available` notifications from the SQL outbox and subscribes to per-device `work_received` application receipts. The dispatcher retries with bounded backoff and recovers pending/published events after broker reconnect. NATS result/progress consumers, logical check-in/policy/event subjects, external broker addresses, clustered operation and remote broker trust are not yet implemented.

Master NATS identity and permissions are distinct from Agent device identity. The Master must not reuse an Agent identity or a generic shared credential. Subject permissions must constrain Master services to required publish/subscribe patterns; the broker must not replace application-level authorization or database validation.

For larger deployment, the Master connects to one or more NATS clusters using configured seed addresses and a service identity. NATS gateways route traffic between independent clusters. Broker failure, reconnect, duplicate delivery, slow consumers and backpressure must be handled explicitly. A Master restart must reconstruct outstanding work from the database, not assume an in-memory publish succeeded.

### 2D. Agent connection — Agent ↔ NATS

**OWNER-APPROVED TARGET; NOT IMPLEMENTED:** each Agent opens and maintains an outbound NATS over WSS/TLS connection to its assigned broker cluster on TCP 443. The WSS listener accepts the WebSocket Upgrade and carries NATS protocol frames on the persistent connection. It subscribes only to device-specific subjects and publishes only to its authorized event/result subjects. NATS authenticates the unique device identity using mutual TLS and enforces per-device permissions. The Agent does not open a connection to the Master HTTPS listener for normal device operations and does not poll for jobs.

The Agent validates the broker certificate chain, validity, server-authentication purpose using its dedicated provisioned NATS trust root, using standard DNS/IP SAN verification plus an exact provisioned SPIFFE URI check. Each Agent presents its own Server-issued device certificate. The trust root must be limited to NATS server certificates. Device identity and broker authorization must be revocable and auditable.

**Ingress and load-balancing requirements:** externally expose Agent WSS on TCP 443; do not expose the native NATS client listener to endpoint networks. An optional external L4 load balancer may inspect SNI and route new TLS connections to the Master HTTPS endpoint or a pool of healthy NATS WSS nodes. For NATS, use TLS passthrough so the Agent-to-NATS TLS session remains end-to-end; do not terminate/re-originate Agent TLS at the load balancer. The load balancer distributes TCP/TLS connections, not NATS messages, and cannot move an established persistent connection between nodes. NATS clustering and JetStream replication provide inter-node routing and durability. The public DNS hostname is sent as SNI for routing only; it is not the broker certificate identity. The Agent validates the provisioned trust chain, validity, ServerAuth EKU and exact SPIFFE URI, and presents its individual device certificate for mTLS. Each Agent is provisioned with an explicit allowlist of permitted NATS node identities. A WebSocket proxy, if used in a separately reviewed path, must pass Upgrade/Connection headers and use idle timeouts longer than NATS WebSocket pings. Test explicit HTTP CONNECT proxy behavior without TLS interception, reconnect storms, health checks and backend-node failure recovery.

Reconnect behavior uses configured WSS broker URLs, exponential backoff and jitter. An established session cannot be moved transparently to another broker process if its node fails; the Agent reconnects to another configured/advertised WSS endpoint. On reconnect, the Agent publishes a resume event, the Master reconciles durable work, and the Agent reports locally journaled uncertain or unsent outcomes. No message may be assumed delivered solely because a publish call returned.

## 3. Server startup and ingress lifecycle

**Main branch status (2026-12-02):** browser HTTPS is still opt-in and the legacy plaintext API listener remains.  
**Implementation branch:** `security/https-only-ingress` (PR #51) removes the plaintext listener and makes administrator HTTPS mandatory. It also migrates the five Setup operations from port 80 to verified HTTPS. The branch has been reconciled with `main` and GitHub reports it mergeable. Final-head CI and Debian 13 qualification remain; `main` is unchanged until merge.

The browser console and administrator-facing APIs use the mandatory HTTPS ingress. Agent management traffic uses the separate NATS WSS/TLS ingress on TCP 443 and does not traverse the Master HTTPS listener. Legacy Agent machine API routes remain only as transitional current implementation and must be retired as NATS message contracts become complete.

~~~mermaid
flowchart TD
    Start["systemd starts euryphos.service"]
    Env["Read environment and protected paths"]
    DB["Open local SQLite database"]
    Migrate["Run in-code schema initialization / upgrades"]
    Config["Load persisted server settings"]
    NATS{"EURYPHOS_NATS_ENABLED true?"}
    Probe["Load Master NATS identity and run authorized mTLS probe"]
    HTTPS["Require HTTPS ingress configuration"]
    HCert["Load Master browser leaf, key and trust bundle"]
    Validate["Validate key match, chain, SAN, EKU, validity and trust"]
    MTLS{"Dedicated Agent mTLS enabled?"}
    MCert["Load dedicated Agent API server identity, trust and CRL"]
    Bind["Bind TLS listeners only"]
    Serve["Serve with bounded HTTP timeouts"]
    Fail["Abort startup; no HTTP fallback"]

    Start --> Env --> DB --> Migrate --> Config --> NATS
    NATS -- yes --> Probe
    NATS -- no --> HTTPS
    Probe --> HTTPS
    HTTPS --> HCert --> Validate --> MTLS
    MTLS -- yes --> MCert --> Bind
    MTLS -- no --> Bind
    Bind --> Serve
    DB -. error .-> Fail
    Migrate -. error .-> Fail
    Probe -. invalid / unavailable .-> Fail
    HCert -. missing .-> Fail
    Validate -. invalid / expired / wrong name .-> Fail
    MCert -. missing / invalid .-> Fail
~~~

### Listener roles

| Listener | Default / configured address | Traffic |
|---|---|---|
| Mandatory HTTPS ingress | `:443` by default; configured by `EURYPHOS_HTTPS_LISTEN` | Administrator browser console, same-origin browser APIs and server administration routes over TLS. Legacy Agent API routes are transitional, not the target device transport. |
| Dedicated Agent mTLS API | `:8443` by default when explicitly enabled | Restricted device routes using verified client certificates; remains separately gated and is not made mandatory by this ingress change. |
| Plaintext HTTP | **Prohibited** | No application listener, port-80 compatibility route, browser downgrade, or plaintext fallback is permitted. |

The mandatory listener binds once and serves the browser console plus the server API routes over the same TLS connection. Device authentication remains separate from administrator session authentication. Mandatory HTTPS does not enable the optional mTLS listener.

The installer removes retired `EURYPHOS_LISTEN`, `EURYPHOS_API_LISTEN` and `EURYPHOS_HTTPS_ENABLED` settings, provisions or verifies the Master browser identity, and uses CA-verified HTTPS health checks for both `/api/health` and `/login`. A configured HTTPS port of 80 is rejected. Server startup fails if the server name or certificate is missing/invalid; there is no plaintext compatibility listener.

**Setup integration state in PR #51:** the branch converts the five Setup paths—post-install health, first-admin bootstrap, existing-deployment inspection, handoff redemption and PKI audit receipt—from port 80 to verified HTTPS through the SSH tunnel. The branch is reconciled with `main` and reported mergeable. Review and final CI are underway; Debian 13 qualification is the remaining host-validation gate.

### 3A. First-launch HTTPS identity provisioning

**Owner-approved requirement:** administrator/browser and Setup HTTP surfaces must use HTTPS from first launch. Preserve an existing valid customer certificate and matching key. Otherwise, the clean-install path creates a purpose-bound self-signed Master HTTPS identity before starting the service.

~~~mermaid
flowchart TD
    Install["Setup prepares protected PKI layout"]
    Inspect["Inspect Master private key, certificate and trusted CA roots"]
    State{"Existing identity state"}
    Preserve["Key and certificate exist: validate and preserve"]
    Empty["Key and certificate absent: create self-signed HTTPS identity"]
    Partial["Only key or certificate exists: stop for explicit recovery"]
    Generate["Generate purpose-bound self-signed Master HTTPS leaf"]
    Store["Store protected private key and public certificate"]
    Export["Expose public certificate and fingerprint for administrator trust provisioning"]
    Start["Start service"]
    Validate["Validate key, certificate, SAN, purpose, dates and trust/pin"]
    TLS["Bind mandatory HTTPS listener"]
    Abort["Abort; no HTTP fallback"]

    Install --> Inspect --> State
    State -- complete --> Preserve --> Start
    State -- empty --> Empty --> Generate --> Store --> Export --> Start
    State -- partial --> Partial --> Abort
    Start --> Validate
    Validate -- valid --> TLS
    Validate -- invalid / expired --> Abort
~~~

The retained HTTPS branch provisions a standalone self-signed Master HTTPS leaf when no customer-issued certificate exists. It stores the protected Master leaf key and public certificate; the public certificate/fingerprint is exported for explicit administrator trust. The leaf is purpose-bound to browser HTTPS and cannot issue device or service certificates. Existing customer-issued certificates are preserved. Certificate renewal and replacement are separate PKI lifecycles.

Provisioning is create-once and fail-closed:
- If the Master key and certificate are both absent, Setup creates the standalone self-signed browser identity.
- If both are present, Setup preserves them and the server validates the identity against installed customer trust roots or the self-signed identity rules.
- If the key/certificate pair is partial, Setup refuses to overwrite or supplement it automatically. Explicit certificate recovery is required.
- A malformed, expired, key-mismatched, wrong-purpose or hostname-invalid browser identity blocks startup. It never enables HTTP as a recovery path.

Browsers and administrator clients use normal HTTPS server-name and chain verification or explicitly provision the self-signed public certificate as a trust pin. Agents do not use the Master HTTPS certificate for their normal message channel; they validate the NATS broker certificate against the separate dedicated NATS trust root, including chain, validity, server-auth purpose using standard DNS/IP SAN verification plus an exact provisioned SPIFFE URI check.

### 3B. Routine certificate replacement and recovery

Routine replacement is a separate PKI lifecycle. The existing Setup workflow creates CSRs, imports or issues purpose-bound certificates, stages renewal candidates, binds activation to review/approval, validates the replacement, and retains recovery material. Replacement must not overwrite the active identity until the candidate chain, key, SANs, trust and expiry have been validated. A failure must leave the prior identity usable or produce an explicit recoverable failure; it must never trigger plaintext operation.

The current server-side Master activation foundation is implemented, but real target qualification and complete operator-driven replacement/recovery remain release gates. See the dedicated certificate authority and renewal sections below for the separate root, intermediate, leaf, CRL and Agent rotation flows.


## 4. Administrator sign-in and browser request lifecycle

**IMPLEMENTED:** local administrator accounts, password verification, hashed server-side sessions, CSRF validation, login auditing, role checks and session revocation after sensitive account changes.

~~~mermaid
flowchart TD
    Operator["Administrator"] --> Browser["Open Console over HTTPS"]
    Browser --> Login["Submit username and password"]
    Login --> Rate{"Login rate limit allows attempt?"}
    Rate -->|"No"| Limited["Return rate-limit response"]
    Rate -->|"Yes"| Verify["Load account and verify password"]
    Verify --> Valid{"Enabled administrator account?"}
    Valid -->|"No"| AuditFail["Record login failure"]
    AuditFail --> Deny["Return unauthorized response"]
    Valid -->|"Yes"| Begin["Begin SQLite transaction"]
    Begin --> Store["Store hashes of session and CSRF tokens"]
    Store --> Update["Update last-login time and write success audit"]
    Update --> Commit["Commit session transaction"]
    Commit --> Cookie["Return session and CSRF cookies"]
    Cookie --> Browser

    Browser --> Request["Send later API request with session cookie"]
    Request --> Ingress["HTTPS ingress"]
    Ingress --> Session{"Session hash, expiry and account status valid?"}
    Session -->|"No"| Unauthorized["Return unauthorized response"]
    Session -->|"Yes"| Mutation{"State-changing request?"}
    Mutation -->|"No"| Handler["Run authorized handler"]
    Mutation -->|"Yes"| CSRF{"CSRF cookie and header match stored hash?"}
    CSRF -->|"No"| Forbidden["Return forbidden response"]
    CSRF -->|"Yes"| Handler
    Handler --> Response["Return API response"]
~~~

A successful login creates a random session token and CSRF token. Only their hashes are stored in SQLite; the session, last-login update and success audit are committed together before the cookies are returned. The session cookie is HttpOnly, Secure and SameSite Strict. The CSRF cookie is readable by the browser code and is paired with the request header on state-changing requests.

Failed credentials or a disabled/non-administrator account are rejected and audited. Subsequent requests must present a live session for an enabled administrator. State-changing requests must also pass CSRF validation. The route's administrator authorization runs before its handler.

The first primary administrator is created during initial Setup. Ongoing account creation, role changes, enable/disable, administrator-driven resets and self-service password changes belong in Main Server → Maintenance → Accounts. Password or role changes revoke affected browser sessions. Host-side primary-account recovery is a separate interactive root operation.

## 5. Setup workstation and server handoff lifecycle

Setup is a workstation-run Go application. It displays the plan locally and uses verified SSH for host operations. The two Setup paths are separate: fresh installation and pairing with an existing deployment.

### Fresh installation

~~~mermaid
flowchart TD
    Launch["Operator launches Setup"] --> Target["Select target host"]
    Target --> Fingerprint["Review SSH host-key fingerprint"]
    Fingerprint --> Approved{"Operator approves host identity?"}
    Approved -->|"No"| Stop["Stop; do not connect"]
    Approved -->|"Yes"| SSH["Connect over verified SSH"]
    SSH --> Preflight["Inspect host and prepare exact install plan"]
    Preflight --> Plan{"Operator approves plan?"}
    Plan -->|"No"| Stop
    Plan -->|"Yes"| Install["Execute pinned installer on target"]
    Install --> Service["Start Master service"]
    Service --> Health["Verify HTTPS health endpoint"]
    Health --> Admin["Create first administrator"]
    Admin --> Done["Installation complete"]
~~~

PR #51 contains the post-install health and first-administrator bootstrap migration to CA-verified HTTPS, as well as the existing-deployment inspection, handoff and PKI receipt migrations. The branch has been reconciled with `main` and is reported mergeable. Final CI and Debian 13 qualification must pass before the HTTPS milestone can be accepted.

### Pair Setup with an existing deployment

~~~mermaid
flowchart TD
    Operator["Operator opens Maintenance on existing Server"] --> Request["Request one-time Setup handoff code"]
    Request --> Store["Server stores only the code hash and expiry"]
    Store --> Display["Display short-lived code"]
    Display --> Enter["Operator enters code in workstation Setup"]
    Enter --> SSH["Setup connects over verified SSH"]
    SSH --> Tunnel["Open SSH loopback tunnel"]
    Tunnel --> Redeem["Redeem code through Server API"]
    Redeem --> Validate{"Hash matches, unexpired and unused?"}
    Validate -->|"No"| Deny["Reject handoff"]
    Validate -->|"Yes"| Consume["Consume code once and audit"]
    Consume --> Handoff["Return scoped deployment handoff"]
~~~

Handoff redemption and PKI audit receipts currently still use HTTP port 80 through the SSH tunnel. The HTTPS migration must add CA and hostname verification for those calls. Setup journals operations and requires inspection before recovering interrupted work.

**Remaining PR #51 gates:** review the reconciled branch, verify regression tests for post-install health, first-admin bootstrap, existing-deployment inspection, handoff redemption and PKI audit receipt, complete final-head CI, then qualify on Debian 13.

## 6. Agent enrollment and device identity lifecycle

**Deployment boundary:** Euryphos does not install the Agent, obtain root/Administrator access to an endpoint, or remotely create its local service. The Agent is deployed independently by the organization's endpoint-management process. Its installer/service runs locally with the privileges assigned on that endpoint.

### Enrollment request and identity receipt

**OWNER-APPROVED TARGET (DEC-053/071/072):** an already-installed Agent initiates enrollment over its outbound NATS WSS/TLS connection. The same installer/package works for Configuration Manager distribution, manual installation and non-domain-joined endpoints; no CM-to-Euryphos API integration or per-machine token delivery is required. The Agent presents the reusable shared bootstrap credential only on the restricted enrollment path. Treat it as extractable: package holders may simulate enrollment and create bogus new device records or consume enrollment resources. This does not grant access to existing devices, fleet data, other Server APIs, command authority, Agent-to-Agent traffic or network relay/proxy capability. The exact credential scope and lifecycle remain open under DEC-071; existing-device recovery is separate under DEC-015/044.

After a valid bootstrap request, the Server—not the Agent—allocates a new permanent Euryphos device UUID. The Agent generates its private key locally and submits a CSR bound to that UUID. The Server validates and signs the CSR and issues a unique device certificate. The UUID is the certificate's cryptographic identity; a hardware serial or best available platform/VM identifier is a signed attribute, and the CA-assigned certificate serial is a separate identifier. No hardware identifier or client-supplied UUID may be used to claim an existing device identity. The Agent switches to normal NATS WSS/TLS using its individual certificate. The bootstrap exchange must return only a response bound to that enrollment request; shared bootstrap clients must not be able to subscribe to or decrypt another Agent's enrollment response.

After successful authorized enrollment, the Agent authenticates with its unique, revocable device identity. The broker maps that identity to the device's permitted subjects. The Master creates/updates durable device state in the database and records an audit event. There is no second human approval gate after valid authorized enrollment.

**CURRENT IMPLEMENTATION — TRANSITIONAL MISMATCH:** enrollment still uses the HTTPS machine API, per-device bearer credentials and pending records that require Console approval. Replace this with the approved NATS bootstrap exchange, Server-assigned UUID, local key/CSR generation and immediate individual certificate issuance. Remove the manual gate. Do not expand the legacy HTTP enrollment flow.

### Device revocation and duplicate identity handling

- **Revocation (current implementation):** an administrator can revoke a registered device. The Server clears the bearer-token hash, records revocation state and audits the action; associated certificate revocation state is applied where present.
- **Duplicate candidates (current implementation):** the Server identifies possible duplicate device records for operator review. It does not merge devices automatically.
- **Canonical merge (current implementation):** an administrator selects the canonical device. The merge preserves supported history and relationships and retains alias identity handling. Review candidates before merging; a merge is not a simple delete.

### Linux device certificate issuance

1. The Linux Agent generates its private key locally. The private key does not leave the endpoint.
2. The Agent creates a PKCS#10 CSR with the endpoint device identity and exact URI SAN `urn:euryphos:device:<device-id>`.
3. It submits the CSR to `POST /api/v1/devices/{id}/identity/certificate` using its existing device credential over HTTPS.
4. The Server validates the device association, CSR signature, key type, URI identity and permitted certificate purpose.
5. The Server returns the public leaf-plus-intermediate chain.
6. The Agent checks identity, EKU, validity, issuer chain and public-key/private-key match, then stores the certificate chain separately from the private key and JSON configuration.

**Current implementation gate — transitional:** certificate issuance currently depends on a legacy approved-device state and HTTPS bearer credential. The NATS target issues after valid restricted bootstrap without a second approval. Preserve CSR/key/certificate validation and audit, but remove the legacy approval dependency when migrating.

Windows DPAPI-backed and macOS Keychain-backed private-key lifecycles are not complete. Do not assume the Linux file-based identity workflow is implemented on those platforms.

## 7. Agent authentication and NATS authorization

**OWNER-APPROVED TARGET:** device traffic is authenticated at the NATS broker using a unique per-device identity. Broker authentication must map the presented device identity to the canonical Euryphos device record and check active/revoked status. Subject permissions are restricted to that device's command/policy subscriptions and its heartbeat, inventory, telemetry, acknowledgement and result publish paths. A device cannot subscribe to another device's subjects or impersonate another Agent.

The broker authenticates the Agent using the unique per-device certificate and device-scoped authorization; the Agent separately verifies the broker certificate using the dedicated NATS CA root with standard PKIX chain, validity, ServerAuth and DNS/IP SAN verification, followed by the exact provisioned SPIFFE URI check. Keep `InsecureSkipVerify=false`. These are separate trust directions and must use purpose-specific material. A valid broker certificate does not authenticate the Agent, and a valid Agent certificate does not replace server-certificate verification.

Initial enrollment uses the reusable shared package bootstrap credential on the restricted NATS enrollment path (DEC-071). It is extractable and bootstrap-only. After identity issuance, the Agent uses its unique revocable Server-issued X.509 certificate. The exact shared credential scope/rotation and abuse thresholds remain open; recovery of an existing identity is handled separately. Successful authorized enrollment must not lead to a pending/Approve workflow.

**CURRENT IMPLEMENTATION (2026-12-07):** the normal Agent service maintains an opt-in persistent certificate-authenticated NATS WSS session. It subscribes only to its own work-available subject, validates versioned notifications, atomically writes them to the encrypted SQLite inbox with message-ID deduplication, sends an application receipt and wakes the existing HTTPS claim loop. Broker-restart duplicate replay and re-acknowledgement pass against pinned NATS Server 2.15.3. Job claim/start/heartbeat/final results still use HTTPS; NATS progress/final-result transport and logical check-in/policy/event delivery remain future work. The optional dedicated Agent mTLS API listener is transitional and is not the normal Agent transport. The NATS WSS listener remains loopback-only pending deployment ingress qualification.

## 8. Heartbeat, inventory and data persistence lifecycle

**Implemented:** heartbeat, five initial inventory categories, current category payloads, change-history snapshots and several normalized child tables.  
**Not implemented:** high-frequency performance telemetry/time-series collection.

### Heartbeat

**Cadence remains OPEN:** the owner has not selected the normal lightweight heartbeat/check-in interval or the full inventory refresh interval. The existing Agent's 30-second heartbeat/job-poll and 15-minute full-inventory settings are legacy implementation values, not approved defaults. Keep liveness/heartbeat traffic lightweight and separate from scheduled full inventory. New work is pushed immediately over NATS; scheduled check-in is reconciliation, not job polling.

~~~mermaid
flowchart TD
    Agent["Agent liveness timer / NATS WebSocket PING-PONG"] --> Broker["Maintain outbound NATS WSS/TLS session"]
    Broker --> Publish["Publish heartbeat / presence event"]
    Publish --> Auth["Authenticate device identity and resolve canonical identity"]
    Auth --> Valid{"Request valid? (legacy approved gate still exists in code)"}
    Valid -->|"No"| Deny["Reject heartbeat"]
    Valid -->|"Yes"| Update["Update last-seen and connection state"]
    Update --> Commit["Commit device state"]
    Commit --> Ack["Publish heartbeat acknowledgement over NATS"]
~~~

### Inventory

~~~mermaid
flowchart TD
    Timer["Agent inventory schedule"] --> Collect["Collect system, network, storage, services and software"]
    Collect --> Category["Publish one category payload over NATS"]
    Category --> Auth["Authenticate device and validate category envelope"]
    Auth --> Payload{"Payload valid and collection successful?"}
    Payload -->|"No"| Keep["Retain last-known-good category and return error/status"]
    Payload -->|"Yes"| Store["Store latest category payload"]
    Store --> Compare["Compare with previous accepted payload"]
    Compare --> Changed{"Meaningful change?"}
    Changed -->|"Yes"| History["Append change-history snapshot"]
    Changed -->|"No"| Child["Continue without new history row"]
    History --> Child
    Child --> Replace["Replace normalized child rows for successful category only"]
    Replace --> Ack["Publish category acknowledgement over NATS"]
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

## 9. Groups, targeting and device presence

**Implemented:** static and dynamic groups, bounded rule fields/operators, parameterized query compilation, device presence grace period and job staleness thresholds. Groups are optional target collections; every accepted device identity is a fleet device independently of group membership.

~~~mermaid
flowchart TD
    Device["Connected device record"]
    Direct["Select device directly"]
    Static["Optional static group"]
    Dynamic["Optional dynamic group"]
    Resolve["Resolve unique target device IDs"]
    Preview["Review selected targets"]
    Policy["Assign policy"]
    Question["Send information query/question"]
    Task["Create task/action"]
    Presence["Heartbeat updates last-seen"]
    Grace{"Within online grace?"}
    Online["Device is online"]
    Offline["Device is offline"]
    Stale{"Target stops progressing?"}
    Alert["Create claim-specific alert"]
    ResolveAlert["Review and resolve alert"]
    Device --> Direct
    Device --> Static
    Device --> Dynamic
    Direct --> Resolve
    Static --> Resolve
    Dynamic --> Resolve
    Resolve --> Preview
    Preview --> Policy
    Preview --> Question
    Preview --> Task
    Presence --> Grace
    Grace -->|yes| Online
    Grace -->|no| Offline
    Task --> Stale
    Stale -->|yes| Alert --> ResolveAlert
    Stale -->|no| Task
~~~

Device records and groups serve different purposes. A connected device appears in the fleet and can be selected directly. Groups are optional collections that simplify targeting for policies, information queries/questions and tasks/actions. Group membership does not determine connection state and does not grant permissions; RBAC and per-device authorization are evaluated separately.

Device presence and job staleness are separate concepts:
- Device presence asks whether a device checked in recently enough to be considered online.
- Job staleness asks whether a particular job target has stopped progressing.
- Current settings include online grace and job stale-after thresholds. Environment-variable overrides can supersede stored values.
- The current defaults and allowed ranges are documented in Project Handoff and runtime settings. They are not an Agent performance-monitoring interval.

Static groups contain explicitly selected devices. Dynamic groups calculate membership from device attributes and configured rules. Target resolution returns a distinct device set for the selected operation; job history retains the resolved target snapshot so later group changes do not rewrite an earlier job.

Duplicate matching uses normalized SMBIOS UUID as a strong signal and serial + manufacturer + model as a fallback. Placeholder identifiers must not be treated as reliable matches. An administrator reviews candidates and selects a canonical device.

## 10. Job lifecycle: durable state and push delivery over NATS

**OWNER-APPROVED TARGET:** the Master stores the job and per-device target state first, then publishes a command to the target Agent's subject over NATS. The Agent receives it on its existing outbound connection; there is no polling and no inbound connection from Master. The Agent validates and journals the command, acknowledges receipt, reports start/progress, executes the typed action and publishes the result. The Master validates correlation/attempt identity, commits the result and sends the final acknowledgement.

Reliability rules:
- The database is authoritative for jobs, policy versions, attempts and outcomes.
- NATS Core provides live routing, not offline retention. Master outbox state and Agent durable journals retain work across disconnects.
- Stable message, job, target and attempt identifiers support deduplication and stale-message rejection.
- Master republishes outstanding work after an Agent reconnect/resume event. Agent resends journaled acknowledgements/results after reconnect.
- A received acknowledgement is not an execution result. Start, progress, completion and verification remain distinct states.
- Unknown outcomes for non-idempotent actions are reconciled; they are never blindly replayed.
- JetStream may be adopted for specific retained/replicated workloads after capacity and topology are tested. Do not create one durable consumer per Agent by default.

### Intended command/result sequence

1. Administrator submits an authorized operation; Master validates it and writes the immutable target set and job rows to the database.
2. Master dispatcher reads eligible durable targets and publishes a device-scoped command over NATS.
3. Agent receives, authenticates and validates the command, persists its local journal and publishes `received`.
4. Master commits the receipt and publishes the `start` authorization/acknowledgement.
5. Agent executes a supported typed action and publishes progress and a terminal result with stable IDs.
6. Master verifies the current attempt and device identity, commits the result and audit event, then acknowledges it.
7. Agent clears only the locally journaled entry that the Master has acknowledged.
8. If disconnected, the Agent reconnects to NATS, publishes a resume event, and the Master replays eligible outstanding work from durable state. Duplicate messages are safe because IDs and action-specific idempotency rules are enforced.

**CURRENT IMPLEMENTATION:** the Master writes a versioned `work_available` wake-up for each approved job target into the SQL outbox with the job transaction. Core NATS publishes these events, and the Agent persists each event in its encrypted SQLite inbox before acknowledging it; repeated delivery after broker reconnect is deduplicated by stable message ID. The Agent's wake signal interrupts its normal poll delay and it immediately claims work via the HTTPS job API. SQL `jobs`/`job_targets`, claim leases and encrypted `pending_job` execution state remain authoritative. Start acknowledgements, execution heartbeats and final results still use HTTPS. The next step is durable NATS progress/final-result delivery and acknowledgement/reconciliation, not moving job instructions or state authority into the broker.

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
- The current HTTP implementation has no immediate push channel. DEC-053's target NATS connection is persistent and delivers server-originated messages while connected.
- General automatic retry/backoff/jitter, job expiry, cancellation/pause, per-action idempotency and full network partition recovery are incomplete.

## 11. Certificate Authority and certificate lifecycle

**Implemented foundations:** purpose-bound X.509 validation, two-tier CA generation/storage, Setup CSR/import/issuance workflows, browser HTTPS runtime, certificate/CA metadata inventory, CRL foundations and operator-reviewed revocation.  
**Partial:** renewal staging and runtime integration/qualification.  
**Not complete:** Agent rotation, proof-of-possession cutover, full old-certificate revocation workflow and recovery qualification.

### CA bootstrap and leaf issuance

~~~mermaid
flowchart TD
    Setup["Trusted Setup workstation generates offline root CA"] --> Backup["Create encrypted offline-root backup"]
    Setup --> CSR["Master generates online intermediate key and CSR"]
    CSR --> Sign["Offline root signs intermediate CSR"]
    Sign --> Install["Install public root/intermediate trust on Master"]
    Install --> Leaf["Service or Agent generates its key and CSR locally"]
    Leaf --> Validate["Validate CSR signature, SAN, EKU, purpose, key and device/service identity"]
    Validate --> Valid{"All checks pass?"}
    Valid -->|"No"| Reject["Reject CSR; no certificate issued"]
    Valid -->|"Yes"| Issue["Issuing intermediate signs leaf"]
    Issue --> Store["Store private key in role-protected location and public chain"]
    Store --> Inspect["Maintenance inspects certificate metadata and trust"]
    Inspect --> Activate["Runtime presents certificate for its approved purpose"]
~~~

A certificate must be used only for its issued role: browser HTTPS, internal-service client/server or endpoint-device identity. The CA signing key and leaf private keys are not exposed through Maintenance.

Certificate renewal is a separate lifecycle; staging, proof-of-possession activation, overlap, old-certificate revocation and recovery are documented in [CERTIFICATE_RENEWAL_FLOW.md](CERTIFICATE_RENEWAL_FLOW.md).

### Certificate purpose separation

| Identity | Use |
|---|---|
| Master browser HTTPS | Browser console and same-origin browser API TLS. |
| Master internal-service client | Master to local NATS mTLS client identity. |
| NATS internal-service server | NATS TLS server identity. |
| NATS internal-service client | Prepared internal service / cluster-client role; not general Agent identity. |
| Endpoint device | Unique per-device X.509 client-auth identity for normal Agent NATS WSS/TLS authentication, with UUID-bound device subjects. The existing dedicated Agent HTTP mTLS API is transitional implementation groundwork only. |

X.509 validation checks the certificate chain, validity period, key pair, SAN identity, role-specific EKU/key usage and strength. A valid certificate for one purpose must not be accepted as a different purpose. CA signing keys and leaf private keys are not exposed to the Maintenance UI.

### Owner-approved certificate policy and current implementation mismatch

**OWNER-APPROVED policy:** a 365-day endpoint leaf lifetime default and a 90-day-before-expiry renewal window default, both customer-configurable through server-side settings. **CURRENT IMPLEMENTATION — NOT APPROVED POLICY:** code currently uses a hard-coded 90-day leaf lifetime and a 30-day renewal-staging window. This mismatch must be corrected before the certificate lifecycle is considered complete.

The owner's intended policy is:
- 365-day leaf lifetime as a default;
- renewal starts 90 days before expiry as a default;
- both values are customer-configurable from server-side settings;
- if a certificate is already inside the renewal window, renewal should be eligible as soon as possible.

This policy is not yet implemented as a complete configurable lifecycle. Do not silently treat the present 90-day/30-day code values as the approved final customer policy.

### Owner-approved renewal/rotation sequence — implementation required

1. Agent detects that its current certificate is inside the Server-configured renewal window.
2. Agent generates and stages a replacement private key and CSR locally; the active identity remains untouched.
3. Agent proves possession of the staged private key.
4. Server validates the request and issues/stages the replacement certificate; Agent validates it against the staged key, permanent device UUID and certificate profile.
5. Agent establishes a new NATS WSS/TLS connection using the replacement certificate. The broker and Server must verify the certificate and the same device-scoped permissions while the previous certificate remains temporarily valid.
6. Only after the replacement connection is confirmed usable does the Server/Agent complete cutover, retire/revoke the old certificate and publish updated revocation state/CRL. An interrupted or failed attempt retains a recoverable working identity.

Routine renewal is owner-approved automatic; it does not require per-device administrator approval. The old certificate must not be retired until a new NATS WSS/TLS connection with the replacement certificate is verified. Agent-side proof-of-possession, overlap/cutover, revocation/CRL publication and complete recovery remain incomplete. CA root/intermediate backup interoperability and disaster recovery require real qualification.

## 12. NATS message switching and horizontal scale

NATS is the Agent connection and message-routing tier. It should not be treated as a small optional utility hidden inside the Master process.

### Deployment shapes

- **Small:** one host runs Master, local SQLite and one NATS server. This keeps installation simple while retaining separate processes and identities.
- **Growing fleet:** Master, database and NATS are placed on separate hosts or service pools. NATS capacity is expanded independently by adding broker nodes/clusters; Master application workers do not terminate all Agent sockets.
- **Large / multi-region:** each region or workload partition has one or more NATS clusters. NATS gateways connect independent clusters into a supercluster. Do not stretch one full-mesh cluster across every site or region.
- **Restricted edge networks:** an optional NATS leaf node at a site can create one outbound broker link to a regional cluster. This is a site-level network adapter, not one leaf server per endpoint.

Agents connect to configured or broker-advertised WSS URLs for their assigned cluster. Agent-side reconnection with backoff/jitter selects another reachable endpoint after failure; a load balancer cannot migrate an established WebSocket/TCP session to another process. An optional external L4 load balancer may inspect SNI and route the console/API TLS connection to the Master and Agent WSS connections to a NATS pool. For NATS, it must pass the TLS session through unchanged and distribute new connections across healthy nodes; it must not terminate/re-originate Agent TLS. Existing persistent connections stay on their selected NATS node. NATS clustering and JetStream replication provide inter-node messaging and durability; the load balancer is not a substitute for clustering or a message-level router. Each Agent trusts an explicit set of exact broker SPIFFE identities for its deployment.

### Capacity and network limits

The NATS server default `max_connections` is 65,536 per server process; it can be raised. This is a configurable safety limit, not a universal physical maximum. NATS documentation describes multi-cluster/supercluster topologies capable of supporting many millions of connections, but Euryphos has no measured capacity yet.

One NIC and one TCP listening port can carry many thousands of persistent connections. A TCP port is not a one-connection slot: the operating system distinguishes sessions by their connection tuples. NIC count is driven by network throughput, packet rate, redundancy and hardware capacity, not a fixed endpoint count. On endpoint egress networks, NAT/firewall connection tracking and source-port allocation can become separate limits when many Agents share a small number of public egress addresses.

For Agent-facing sessions, include WebSocket framing and HTTP Upgrade costs in addition to TLS/TCP costs. Private Server-to-broker and broker-cluster links remain native NATS/TLS. Capacity per broker node is determined by:
- open file-descriptor limits and kernel socket limits;
- per-connection process and kernel memory, TCP buffers and subscription state;
- TLS/WSS handshake CPU and reconnect storms after outages;
- packet rate, heartbeat/keepalive frequency, payload size and total messages/second;
- slow subscribers, pending bytes, backpressure and queue growth;
- network bandwidth and NIC/CPU/NUMA performance;
- broker cluster routing, gateway traffic and failure/rebalance behavior.

Do not size from connection count alone. Benchmark idle connected Agents, normal NATS keepalive and business heartbeat loads, inventory bursts, command fan-out, result bursts, chunked JetStream Object Store transfer, reconnect storms, regional failover and broker-node loss. Report the tested number of persistent Agents per node/cluster and the resulting topology; do not claim "millions" until that workload is measured.

### Durable delivery boundary

Core NATS is an at-most-once live switch; it does not retain messages for disconnected subscribers. Euryphos therefore keeps durable job/claim state and a dispatch outbox in Server SQLite, plus accepted notifications and pending execution state in the Agent encrypted SQLite journal. The first live-qualified slice implements stable message IDs, per-device work-available notifications, application receipts, bounded retry, reconnect replay and duplicate suppression. The current receipt confirms that a wake notification is durably journaled; it does not mean the job has been claimed or completed. Next, add progress/final-result messages and acknowledgements backed by the existing claim IDs and pending-job journal. Evaluate JetStream only for explicitly retained/replicated workloads after capacity and topology tests; do not create one durable consumer per Agent by default. Broker/database state must reconcile after restart, and SQL plus the local Agent journal remain the sources of truth.

### Current implementation status

The repository now has certificate-authenticated Agent WSS sessions, device-scoped work subjects, a Master SQL outbox publisher, Agent encrypted inbox deduplication and application receipt handling. The live-broker test verifies work notification receipt, broker restart, duplicate replay and re-acknowledgement. Job claim/start/heartbeat/final-result still use the HTTP API; NATS progress/result transport and policy/check-in/event delivery remain incomplete. The WSS listener is loopback-only, and external broker deployment, NATS clustering/gateways and measured scale qualification remain open. Do not treat the current single-node proof as production or fleet-scale qualification.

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

Gap assessment based on the 2026-12-02 source and qualification checkpoints. Conditional architecture changes require owner approval.

### Priority 1 — Implement authenticated NATS Agent connection and enrollment

**Tracked first slice:** [Euryphos issue #53 — P3.1.1a restricted shared-credential NATS enrollment](https://github.com/gitarman94/Euryphos/issues/53).

- Implement the owner-approved restricted NATS enrollment using the reusable shared package bootstrap credential. Treat the credential as extractable and bootstrap-only; no CM API or per-machine token delivery. Define scope, rotation, revocation, quotas, rate limits, abuse monitoring and request/reply isolation. Existing-device identity recovery remains separate. No anonymous enrollment or second manual device-approval step.
- Bind each Agent's unique Server-assigned UUID and individually issued X.509 certificate to one device record. Enforce per-device NATS subjects and Server-side authorization: own-device inventory/results and explicitly assigned work only; no fleet queries, cross-device access/commands, Agent-to-Agent communication or relay/proxy.
- Provision a dedicated NATS broker trust root on the Agent; validate chain, validity and server-authentication purpose using standard DNS/IP SAN verification plus an exact provisioned SPIFFE URI check.
- Verify that a device cannot publish as or subscribe to another device, and that revoked/expired identities lose broker access.
- Preserve the existing endpoint key/CSR/certificate work as identity groundwork, but do not treat the direct HTTP mTLS listener as the final Agent transport.

### Priority 2 — Enforce and prove production-safe administrator HTTPS ingress

- Merge and qualify mandatory HTTPS for the browser console, same-origin administrator APIs, Maintenance and Setup. Remove plaintext port-80 listeners and all browser/admin HTTP fallbacks.
- Do not use Master HTTPS ingress as the intended Agent message channel. The legacy Agent HTTP API is transitional and is retired as NATS messaging is implemented.
- Verify first-run certificate provisioning, customer-certificate preservation, partial-PKI fail-closed behavior, hostname validation for HTTPS browser/Setup clients and CA-verified Setup health checks.
- Verify the workstation Setup UI is loopback-only and HTTPS; do not reuse its ephemeral local certificate for the remote Master.
- Run the clean-install and upgrade flows on disposable Debian 13 targets and verify actual listener exposure, firewall behavior, trust and restart recovery.
- Keep dedicated device mTLS separately gated until its end-to-end endpoint qualification passes; HTTPS transport does not itself make mTLS mandatory.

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

### Priority 10 — Implement and scale the approved NATS message plane

DEC-053 approves NATS as the persistent Agent transport and independently scalable message switch. The packaged broker and Master health probe are only foundations; Agent connections and business messaging do not yet exist. Implement the connection, identity, subject authorization and delivery/recovery contract before horizontal broker deployment.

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

**Not approved:** a specific external database vendor/backend, shared or distributed database technology, a particular sharding/partitioning scheme, detailed multi-region deployment, or a fixed endpoint capacity. The Agent-facing protocol has been selected as NATS over WSS/TLS under DEC-085; exact broker clustering/failover topology remains subject to implementation and measurement. The owner-directed placement requirement is that the database and NATS roles may be co-located with the Master or deployed on dedicated nodes according to load. The actual remote backend, trust model, orchestration and capacity remain to be designed and qualified.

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


## Scaling design questions

The owner-approved objective is to design for horizontal growth beyond one million endpoints. The owner has also confirmed that database and NATS roles must be placeable either with the Master or on dedicated nodes as load requires. This is a topology direction, not a claim that remote SQL, remote NATS, clustering or multi-node operations are already implemented.

Open design work: remote database backend and partition keys; NATS broker node/cluster sizing; gateway and optional leaf-node placement; dedicated NATS CA distribution; durable Agent progress/final-result events and Server acknowledgements/reconciliation; queueing/backpressure; failover; policy/check-in/event delivery; public WSS ingress; and measured per-node/per-cluster capacity. Agent WSS sessions and the first Core NATS work-notification outbox/inbox slice are implemented and live-qualified. Routine job claims and final results still use HTTPS; this remains transitional until the next transport slices pass paired recovery tests.


## Inventory and dynamic-group reconciliation correction — 2026-12-03

Inventory persistence/history and dynamic/static machine-group handlers are separated into focused Server source files. For dynamic membership, reconciliation inserts a membership when the correlated device matches and removes that exact membership when the device no longer matches. Rule fields are qualified to the `devices` table; empty or SQL NULL values do not match. The regression test covers clearing `os_family`. This refactor merged in PR #58 as `b60ed421b4f88140fa69d4a410d476b0bda4f91f`; automated checks passed, while live deployment qualification remains distinct.


## Dynamic-group empty-value semantics — 2026-12-03

Every dynamic-group rule predicate now requires a non-empty, non-NULL inventory attribute before evaluating its operator. This prevents a blank field from being treated as a match by `ne`. Reconciliation inserts membership only for a matching device and removes the exact device/group membership when that same device no longer matches. Regression coverage includes clearing `os_family` and checking the cleared field against a not-equal rule. The first PR #58 CI run exposed malformed Go string concatenation in the cleanup SQL. The correction passed full validation and supply-chain checks in [run 47226328604](https://github.com/gitarman94/Euryphos/actions/runs/47226328604); PR #58 merged as `b60ed421b4f88140fa69d4a410d476b0bda4f91f`.


## Verified changes merged — 2026-12-03

PR #57 (`7d3836453ccd863d2ab890db4e0cb585b6369a12`) adds topology-aware Master-to-NATS native TLS client configuration with SNI and exact broker SPIFFE identity checks while preserving standard Go certificate verification. PR #58 (`b60ed421b4f88140fa69d4a410d476b0bda4f91f`) extracts inventory and group handlers and corrects dynamic membership reconciliation: only the correlated device is evaluated, and blank/whitespace/NULL attributes do not match any operator. Both merged heads passed their required Go, deployment, integration and FOSS supply-chain checks. Agent WSS TLS policy remains unresolved; no insecure custom-verifier workaround is approved.
