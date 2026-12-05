# Euryphos Owner Decisions: Policies, Instructions, Authoring and Deployment

**Status:** Owner answers recorded; architecture details remain open where explicitly marked  
**Last updated:** 2026-12-05  
**Authority:** Owner statements in the Euryphos Server planning conversation  
**Scope:** Server and Agent contract. This document records decisions, not claims that the features are already implemented.

## How to read this document

- **OWNER-APPROVED** means the owner explicitly confirmed the behavior or product direction.
- **PROPOSED** means a technical recommendation that has not yet been approved.
- **OPEN** means more owner input or engineering design is required.
- **FUTURE** means intentionally deferred; do not treat it as an initial implementation requirement.

A confirmed product requirement does not mean the feature exists in the current code.

## A. Confirmed policy and instruction workflow

**OWNER-APPROVED:** The initial seven-step workflow is accepted.

1. An administrator authors a policy.
2. The administrator saves/uploads the completed policy to Euryphos Server.
3. The administrator selects a deployment group for targeting.
4. The administrator initiates deployment when ready.
5. Euryphos Server distributes the policy to targeted Agents.
6. Agents apply the policy and report results.
7. The Server tracks deployment state and results.

**Authoring location update:** The owner has changed the intended direction. Policy authoring should ultimately take place in an integrated development environment inside the Euryphos administrative UI, rather than requiring a separate local IDE. A future VS Code extension is desirable for testing/development but is later work, not a prerequisite for the integrated authoring workflow.

## B. Numbered owner questions and answers

### 1. Policy format, transfer, validation and languages

**Owner's answer / confirmed direction**

- Policy and instruction content must support native platform execution, including PowerShell, Windows CMD, Linux commands/scripts and macOS commands/scripts.
- It remains undecided whether Euryphos will define a higher-level orchestration language or package native-language components inside a common Euryphos package.
- The Server must distribute package contents to Agents.
- The Server should eventually validate uploaded content, but the extent of static validation is not yet settled.
- A VS Code extension for code testing is a later enhancement.
- The web UI must have distinct sections for the different Euryphos object types.
- The longer-term authoring environment is an integrated editor in the admin UI, supporting authoring, saving and deployment without leaving the product.

**Earlier proposal — SUPERSEDED by the owner-approved JetStream Object Store direction**

The earlier suggestion to stream package bytes over a separate HTTPS request/response path is not the selected architecture. The approved direction is to transfer chunked policy/instruction package content through JetStream Object Store over the Agent's outbound NATS-over-WSS/TLS connection. JSON metadata/manifests and immutable object identifiers identify the exact package revision. The package manifest schema, archive/container format, compression, size limits, resumability, retention and validation rules remain engineering details. Do not create a direct inbound Server-to-Agent HTTPS connection.

### 2. Versioning and rollback

**OWNER-APPROVED**

- Questions, tasks, actions and policies must all be versioned.
- Every uploaded/maintained object must have a maintained version number.
- Revisions must be retained and inspectable.
- Administrators must be able to roll back to an earlier revision.
- A deployment must identify the exact immutable revision it used.
- Restoring a previous revision must not erase the intervening revision history.

**Design distinction:** Restoring the current editable revision and rolling back a revision already deployed to endpoints are separate operations; both are required capabilities.

### 3. Scheduling and staged rollout

**FUTURE — accepted as a placeholder, not an initial requirement**

Potential future capabilities include scheduled deployment, staged rollout and test-group-first deployment. Do not let these expand the initial implementation scope. Immediate administrator-initiated deployment is the initial workflow.

### 4. Offline devices

**OWNER-APPROVED**

Pending work is retained for an offline device and delivered when the Agent reconnects, subject to the applicable TTL. Persistent policies are not subject to the temporary instruction delivery TTL once installed.

### 5. TTL and persistent policy behavior

**OWNER-APPROVED**

Questions, actions and tasks have a configurable delivery TTL while waiting for a target device to reconnect:

- Minimum: 5 minutes.
- Maximum: 10 days.
- Configurable units: minutes, hours or days.
- If the target does not reconnect within the delivery window, that work expires and is no longer delivered.

Results for these objects have a separate configurable retention TTL with the same minimum and maximum limits (5 minutes through 10 days; minutes, hours or days).

Policies are different: a successfully installed policy remains on the endpoint and continues its configured enforcement, evaluation or reporting behavior until the Server instructs the Agent to remove it. A policy is long-lived and is not removed merely because the original delivery window elapsed.

**OWNER-APPROVED — delivery TTL and post-receipt execution**

- The delivery TTL controls whether an instruction that has not yet reached its target Agent may still be delivered. Once the Agent has received/accepted the instruction, expiration of its delivery TTL no longer invalidates it. This applies even if the Agent has not started execution yet and the instruction is still in its local pending queue.
- If delivery TTL expires before Agent receipt, the Server marks that target delivery expired and ensures the pending JetStream delivery cannot execute later. The Agent independently checks the signed instruction's absolute expiry/deadline before accepting it, so stale delivery cannot execute even if a broker message survives cleanup or is replayed.
- If the Agent received/accepted the instruction before the delivery deadline, it remains eligible to execute and finish even if it has not started by the time the TTL expires. It must return its final output/result to the Server; result retention follows the separate result TTL.
- Delivery expiry is not force cancellation. The UI and state model must distinguish expired-before-delivery from received-before-expiry-but-not-yet-started, running-after-delivery-TTL and completed-after-delivery-TTL.

**OWNER-APPROVED — force cancellation**

- An authorized administrator can force-cancel an active instruction from its active instruction detail in the Console.
- Force cancellation applies to the instruction ID across all target devices, including every device currently running that instruction. The Server records the cancellation request durably and publishes cancellation control through NATS.
- A connected Agent receives the cancellation request and attempts to terminate the instruction process and its managed child-process tree. It records and reports the actual outcome. The Server/UI must not claim a process stopped until the Agent confirms it.
- An Agent that is offline or disconnected cannot receive a remote cancellation and may continue running the instruction. This limitation is unavoidable; the Server retains the cancellation request.
- **Reconnect priority:** on reconnect, before accepting or starting ordinary queued work, the Agent checks for outstanding force-cancellation requests and reconciles them against its locally journaled instruction executions. It stops any still-running matching instruction, reports the outcome, and does not start a canceled instruction that was pending locally.
- If an instruction completed while the Agent was disconnected, the Agent must preserve and report its original completion/output rather than rerunning it. If the process cannot be stopped or has already completed, the Agent reports that precise outcome.
- Force cancellation is best-effort across a distributed fleet, not an instantaneous guarantee for unreachable endpoints. The UI reports per-device states such as cancellation requested, stopped, already completed, offline/pending reconnect, and cancellation failed.

**JetStream design requirement:** the Server's authoritative SQLite instruction/target state owns expiry and cancellation decisions. The Server is responsible for expiring/canceling pending delivery records and cleaning or invalidating corresponding JetStream messages. JetStream is not expected to infer Euryphos instruction TTL or force-cancel semantics automatically. A durable cancellation control record/event must remain available until affected Agents have reconciled it; do not delete cancellation evidence merely because the original delivery message was removed. Deleting a message from a stream is not a substitute for revoking an instruction already delivered to an Agent.

**OPEN implementation details:** Define the exact Server issuance/commit timestamp used to calculate the delivery deadline, the precise Agent receipt/acceptance acknowledgment boundary, cancellation process-tree semantics per OS, cancellation acknowledgment/retry policy, and how long cancellation tombstones are retained after all target devices reconcile. The deadline must not be silently extended by broker redelivery or reconnect retry.

### 6. Policy conflicts

**OWNER-APPROVED direction**

The product should detect and warn about possible conflicts between policies, such as two policies configuring the same setting differently.

**OPEN implementation detail**

The conflict engine's capabilities and enforcement level are not decided. Static detection will not identify every runtime or platform-specific conflict. Decide which known conflicts are warnings and whether any class should block deployment.

### 7. Management groups and external sources

**OWNER-APPROVED**

Support both manually managed groups and automatically populated groups. Group creation and membership may use external directory/management sources, including LDAP, Active Directory and SCCM collections.

### 8. Multiple group membership

**OWNER-APPROVED**

A device may belong to multiple groups at the same time. Group membership is an organizational and targeting mechanism; it is not an enrollment state or permission grant.

### 9. Commands versus policies

**OWNER-APPROVED**

One-time commands/instructions and persistent policies are separate concepts. A command performs an operation; a policy describes a long-lived configuration, check or enforcement requirement. Do not collapse both into one generic product object merely because they share transport infrastructure.

### 10. Device, policy and instruction reporting

**OWNER-APPROVED**

- Each device detail page must show its deployed policies and each policy's current state (examples include OK/compliant, failed and remediating).
- Each device detail page must show instructions targeting that device, including relevant execution state and history.
- A dedicated Policies area must aggregate policies and fleet-wide outcome counts/states.
- Checks and fixes/remediations need clear pass/fail outcomes.
- A separate Instructions area must aggregate queued, running and completed instruction executions.
- Selecting an instruction must show the details of that execution across all targeted devices, including per-device results and aggregate information.
- The final status vocabulary and state-transition rules remain OPEN; examples above are not a finalized enum.

### 11. Software distribution scope

**OWNER-APPROVED SCOPE EXCLUSION**

Euryphos is not intended to be a software distribution platform. Do not build general application/package distribution as a core feature. Existing tools such as SCCM are more appropriate for that work. Euryphos remains focused on system information and system management.

### 12. Agent download verification and recovery

**OWNER-APPROVED**

- The Agent must download the complete policy package before implementation.
- The Agent must validate the package hash before execution.
- Failed or incomplete downloads/validation trigger automatic Agent-managed retry/re-download.
- The Agent owns this recovery behavior; it should not require an administrator to manually restart ordinary failed downloads.
- The package must not be executed before complete verification.

### 13. Signing and trust

**OWNER-APPROVED**

- Instructions must be signed.
- Server and Agent trust must reject unsigned instructions.
- Signing certificates and certificate-based trust infrastructure are required.
- Agents verify authenticity before execution.

**OPEN implementation detail:** Certificate authority hierarchy, key custody, signing service, key rotation, revocation distribution, offline verification behavior and separation of server TLS identity from code-signing identity require explicit design. A content hash alone proves integrity relative to a known digest; it does not establish who authorized the content.

### 14. RBAC

**OWNER-APPROVED**

RBAC applies to most administrative operations. Administrators have full access. Other users receive granular permissions. The permission model must break sensitive operations into separate controls rather than one broad permission wherever practical.

### 15. Logging and audit

**OWNER-APPROVED**

- Policy results and policy state changes are uploaded to the Server.
- Server-side administrative/configuration changes are recorded in the central audit log.
- The Agent maintains a rolling local log recording essentially all relevant service activity, including communications, downloads, verification, execution, enforcement, errors and recovery attempts.

**OPEN implementation detail:** Local log rotation limits, sensitive-data redaction, remote diagnostic-log upload controls and retention/TTL behavior need definition.

### 16. Deployment controls

**OWNER-APPROVED**

Server/product administrators have full deployment control. Deployment operations include deploy, pause, resume, cancel, rollback and policy removal. Other users' access is controlled by granular RBAC permissions, with separate permission items for distinct operations.

### 17. Separate product sections

**OWNER-APPROVED**

The UI must keep these concepts distinct:

- **Policies:** authoring, revisions, persistent policy definitions and policy inventory.
- **Deployments:** distribution operations, targets and deployment state.
- **Results:** execution, check, remediation and compliance results.
- **Instructions:** questions, actions and tasks, including execution history, delivery expiry and fleet-wide force cancellation.

The integrated editor belongs in the authoring experience. It is not a separate product.

## C. Owner-approved deployment topology

**DEC-087 — OWNER-APPROVED:** Euryphos has three independently deployable server-side components: **Master**, **SQL database** and **NATS**. All three may run on one server, each may run on a separate server, or any supported combination may co-locate two components and separate the third. Physical placement is determined by the deployment environment. These are not separate small-department and enterprise architectures; the same product and Agent protocol apply to every topology.

- Master connects to configured SQL and NATS endpoints; it must not assume that either service is local.
- SQL is the authoritative application data store. Current implementation uses embedded SQLite on local persistent storage. SQLite files must not be shared over a network. A separate SQL server requires a supported client/server SQL engine; no replacement engine has been selected or implemented. Do not silently substitute PostgreSQL.
- NATS may be one local node or a separately deployed multi-node cluster. NATS remains the messaging layer, not the system of record.
- An external SNI-aware L4 load balancer is optional. It can provide one stable public NATS URL and distribute new Agent connections across healthy NATS nodes. For NATS, it must use TLS passthrough so Agent-to-broker TLS, standard DNS SAN verification and exact SPIFFE identity verification remain end-to-end. SNI selects the route; the same configured DNS name is also verified against the broker certificate.
- The Agent must be provisioned with the permitted exact broker SPIFFE identities for the selected NATS deployment. No wildcard identity matching.

**Current implementation boundary:** Setup currently installs Master + local SQLite and optionally one local NATS node. Arbitrary role placement, remote SQL, remote NATS, clustered NATS and external load-balancer provisioning are not yet implemented or production-qualified.

## D. Cross-cutting architecture constraints

- The Server and Agent remain separate Go projects/repositories.
- SQLite remains the Server's local database direction.
- The reference Server deployment remains Debian 13 on a Proxmox container or host; Docker Compose is not required.
- Agents initiate outbound connections to the approved messaging tier; normal management traffic must follow the currently owner-approved Server/Agent transport architecture. Do not silently replace the approved transport with a different protocol.
- Browser/API/Setup HTTP ingress uses HTTPS under DEC-052. Agent management traffic uses NATS over WSS/TLS on outbound TCP 443 under DEC-085; private Server-to-broker and broker-cluster links continue to use native NATS/TLS. JetStream Object Store is the selected direction for chunked policy/instruction package bytes; package manifest, immutable object-key convention, size limits, resumability and signature contract remain engineering details.
- Euryphos is not a general software distribution platform.
- A policy package must be completely downloaded and verified before execution.
- The integrated authoring/editor experience is a product direction; a VS Code extension is later work.
- No claim in this document implies that the corresponding feature is already implemented or production-qualified.

## E. Remaining decisions before implementation

The following are the next owner questions/design gates. These are not answered by the confirmations above.

1. **Object model:** What exactly distinguishes a Question, Action and Task? Which are reusable definitions, and which represent an execution instance? Can a Task contain ordered Questions and Actions?
2. **Policy execution model:** Is a policy composed of checks and remediation actions, and can it have multiple platform-specific implementations? What does "report only" versus "enforce" mean?
3. **Policy removal:** Does removing a policy simply stop future evaluation, or can it run an explicit uninstall/cleanup action? Should cleanup be optional per policy?
4. **Execution identity and privilege:** Under which OS account/context do PowerShell, CMD, Linux and macOS components run? Are elevated/system/root operations allowed by default, configurable, or explicitly declared?
5. **Failure and continuation:** If one component fails, do later independent components continue? Which failures fail the whole task/policy run? How are retries and idempotency declared?
6. **Result contract:** What structured output must every check/action return (status, exit code, stdout/stderr, structured data, timestamps, duration, error category)? Which output is retained and displayed?
7. **Target resolution:** Are group targets snapshotted at deployment creation, evaluated at dispatch time, or continuously updated while a deployment is pending? How are overlapping groups deduplicated?
8. **External group synchronization:** Which direction is authoritative for LDAP/AD/SCCM-sourced membership? How often does synchronization run, and what happens when the source becomes unavailable or a group is deleted externally?
9. **Trust/key management:** Who can create/approve signing keys, where are private keys held, how are signatures verified offline, and how are revocation and key rotation handled?
10. **Package contract:** Choose the package container/archive, manifest schema, content-addressing, compression, maximum package size, resumable-download behavior and platform applicability metadata.
11. **Delivery implementation:** Implement the approved JetStream Object Store path for chunked policy/instruction package bytes over the Agent's outbound NATS-over-WSS/TLS connection. Define package manifest, immutable object keys, size limits, resumability, authorization, digest/signature verification and retention. Do not add a direct inbound Server-to-Agent HTTPS connection.
12. **Editor safety:** Define how untrusted/incomplete code is edited, tested and signed; separate draft/test credentials from production signing authority. Decide whether testing uses an isolated Agent/VM or a safe validation mode.
13. **Conflict policy:** Define conflict severity, detection limits, warning/blocking behavior and how administrators resolve a conflict.
14. **Status model:** Define exact state names and allowed transitions for delivery, execution, policy health, remediation and removal.
15. **Retention and privacy:** Define TTL start points, cleanup behavior, cancellation-tombstone retention, aggregate retention, log redaction, and whether endpoint output can contain secrets or personal data.
16. **Approval workflow:** Is author permission enough to deploy, or can organizations require a separate approver for production targets? This must integrate with RBAC.
17. **Policy timing:** How are policy checks scheduled or triggered (interval, event-driven, on Agent start, manual request), and how are jitter, backoff and fleet load controlled?

## E. Immediate implementation gate

Before implementation of policy authoring or delivery, define and review the common object model, package/manifest contract, signing/trust model and Agent delivery path. The UI editor should follow those contracts, not invent them independently. Features marked FUTURE above remain deferred.


---

# F. Supplemental owner answers — execution controls, trust, transport and live group targeting (2026-12-03)

This section records the owner's next answers. It supersedes any earlier OPEN entry below that asked for the same decision. It does not imply implementation is complete.

## 1. Object model and approval gates

**OWNER-APPROVED:** The proposed object model is accepted:

- **Question:** collects information or evaluates a condition.
- **Action:** performs an operation.
- **Task:** combines one or more Questions and Actions into an executable workflow.
- **Policy:** a persistent definition containing validation and, where configured in its code, remediation behavior.

**OWNER-APPROVED approval requirement:** Actions and Tasks need configurable approval gates to prevent accidental high-impact operations (for example, rebooting every endpoint). The individual script/action definition must indicate whether approval is required. Some harmless actions do not require approval; sensitive/destructive actions can require it.

**OPEN:** The approval mechanism is not selected. Options include an authenticated second approver notified by email and step-up MFA. MFA proves the approving user's identity; it does not by itself provide separation of duties. A separate approver is the appropriate control when a second-person approval is required. Email may notify the approver, but the approval decision must be authenticated and recorded in Euryphos. Define who may set or waive an approval requirement and whether an Action's requirement automatically gates a containing Task.

## 2. Policy checks, remediation and preconditions

**OWNER-APPROVED:** Do not impose a universal product-level Report/Enforce/Manual mode selector. The policy's own code determines whether it:
- Validates only; or
- Validates and fixes/remediates.

Policies may also define precondition checks that must pass before remediation/application is allowed, preventing changes in inappropriate circumstances.

**OPEN:** Define how preconditions are represented, evaluated, reported and enforced consistently across native execution environments. The policy must fail safely when required preconditions cannot be evaluated.

## 3. NATS, package transfer and the HTTPS requirement

**OWNER-DELEGATED ENGINEERING SELECTION — DEC-085 refines the Agent transport under DEC-053:**

- Browser Console, administrator API and Setup HTTP surfaces use ordinary HTTPS. Plaintext HTTP fallback is prohibited.
- Agents initiate and maintain persistent outbound **NATS over WSS/TLS** connections to the NATS messaging tier on TCP 443. WSS begins with an HTTPS-style HTTP Upgrade handshake and then carries the NATS protocol over a persistent, encrypted, full-duplex WebSocket. It is not ordinary HTTPS request/response traffic.
- This keeps NATS as the fleet connection switch. It does not replace NATS with gRPC or move persistent Agent sockets into the Master HTTP process. Agents do not use the Master API for normal management traffic and accept no inbound Server connection.
- Every normal Agent connection uses its individual device certificate for mutual TLS and broker authorization. The Agent validates the broker certificate chain, validity, server-authentication purpose and DNS SAN against the configured broker endpoint, and independently requires the exact provisioned SPIFFE URI SAN. Keep `InsecureSkipVerify=false`; do not replace standard PKIX/hostname verification with a custom verifier.
- NATS remains the message-routing tier. Core NATS carries transient presence and real-time events; JetStream carries durable Questions, Actions, Tasks, policy delivery notices, acknowledgements and results; JetStream Object Store carries chunked policy/instruction package content.
- Private Server-to-NATS service connections and NATS cluster, gateway and leaf-node links use native NATS/TLS on private network paths, with independent credentials and authorization.
- SQLite remains authoritative for Euryphos application state. JetStream is transport/durable messaging storage, not the device/policy/instruction system of record.

**Implementation status:** this transport selection is a design decision, not a claim that Agent WSS connectivity or JetStream business messaging already exists. Use immutable object identifiers for policy revisions and retain authoritative revision history in Euryphos. Agent-side package digest and digital-signature verification remain mandatory before execution. Large packages must use chunked Object Store transfer rather than one oversized Core NATS message.

**Ingress and load-balancing constraints:** do not expose the native NATS client listener to endpoint networks. The external Agent entry is WSS on TCP 443. An external L4 load balancer is optional; when used, it can inspect TLS SNI and route new connections to healthy NATS nodes behind one stable public NATS URL. The NATS path must use TLS passthrough, not TLS termination, so the Agent verifies the actual NATS server certificate and presents its individual device certificate directly to the broker. The load balancer distributes TCP/TLS connections, not messages, and cannot move an established persistent connection between NATS nodes. NATS clustering and JetStream replication remain responsible for inter-node routing and durability. The configured DNS hostname is sent as SNI and must also match the broker certificate DNS SAN under standard hostname verification. The Agent additionally validates the provisioned CA chain, validity, ServerAuth EKU and exact SPIFFE URI. Each Agent must receive an explicit allowlist of the NATS node identities it may connect to. No wildcard SPIFFE matching. WebSocket Upgrade, ping/idle behavior, explicit HTTP CONNECT proxy support without TLS interception, reconnect storms, node health and failure recovery require integration testing.

**Capacity qualification:** the above supports the stated persistent-connection design but does not establish million-Agent capacity. Measure connection memory/file descriptors, TLS handshakes, WebSocket overhead, message rates, JetStream consumers/storage, Server worker throughput, SQLite write load, rollout bursts, and regional reconnect storms before making capacity claims.

Relevant protocol references:
- [NATS WebSocket transport](https://docs.nats.io/learn/websocket/)
- [NATS WebSocket TLS and proxy requirements](https://docs.nats.io/learn/websocket/tls-and-proxies)
- [NATS TLS and client-certificate authentication](https://docs.nats.io/learn/security/encryption)
- [NATS Object Store and chunked files](https://docs.nats.io/learn/object-store/)
- [NATS super-clusters](https://docs.nats.io/learn/topologies/super-clusters)

## 4. Signing certificates and offline trust

**OWNER-APPROVED:**
- Administrators add/manage policy-signing certificate material through the Server UI's Certificates area in Settings.
- Agents persist the trusted public verification certificate/key in an Agent-local database/trust store.
- A device must be able to verify and run an already-installed/cached signed policy while disconnected from the Server, subject to its local policy state and validity rules.

**OPEN:** Define private-key custody on the Server, whether signing material is imported or generated, key rotation and revocation, trust-store update/recovery, and how offline Agents learn that a key has been revoked or superseded. Keep signing trust distinct from transport/server identity unless a reviewed PKI design explicitly establishes a safe relationship.

## 5. Execution identity

**OWNER-APPROVED:**
- The Agent service runs with elevated service privileges by default: root on Linux/macOS and Local System (SYSTEM) on Windows.
- An instruction that needs to execute in a user context must explicitly specify that separately.

**OPEN:** Define how a user context is selected when multiple users are logged on, what happens when no user is logged on, and how user credentials/tokens are handled without storing reusable passwords.

## 6. Failure handling and logging

**OWNER-APPROVED:**
- Instruction/task execution must support a continue-on-failure behavior and an exit/stop-on-error behavior.
- In stop mode, the instruction exits on error and reports the failure.
- In continue mode, later eligible steps continue and the instruction returns its final output/result, while failures remain recorded.
- The Agent's normal rolling log records execution lifecycle and relevant errors/metadata, but does not automatically dump every command's full output.
- A verbose mode may capture substantially more detail, including instruction outputs. Verbose logging is a client/Agent setting that can be changed through configuration.

**OPEN:** Define whether continue/stop behavior is set per Task, per Action, or both; the default mode; dependency handling; output redaction; verbose log retention; and whether verbose output is uploaded to the Server. Default logging must avoid unnecessary secret exposure and unbounded log growth.

## 7. Policy withdrawal

**OWNER-APPROVED:** When a Policy is removed from a device, the Policy and its policy-owned local artifacts/state are removed from that device. The removal action is logged. Removal is an explicit Server-directed operation.

**OPEN:** Clarify whether withdrawal must also reverse system configuration changes previously made by the policy (for example, restore a registry value or service configuration), or whether it removes only the policy definition, cached package and Euryphos-owned policy state. Reversing arbitrary remediation safely may require policy-authored undo logic.

## 8. Group synchronization and persistent policy reconciliation

**OWNER-APPROVED:**
- Groups synchronize on a configurable Server schedule.
- A manual **Sync now** operation must also be available.
- A one-hour default sync interval is a suggestion, not yet a finalized default.
- Group membership at the time of deployment determines the initial target set.
- Persistent Policies assigned to a group remain associated with that group. When membership later changes, a background reconciliation process must detect newly matching devices and automatically deliver the already-assigned Policy to them. Administrators must not need to redeploy the Policy just because new devices joined the group.

**Design implications:** Group membership is a continuing input to persistent-policy assignment, not a one-time deployment snapshot. The Server must retain the group-to-policy assignment and reconcile membership deltas idempotently. A new device receives the exact active policy revision associated with that assignment, with normal Agent-side signature and integrity verification.

**OPEN:** Decide what happens when a device leaves a group that has an assigned Policy: automatically withdraw that Policy, retain it until explicit removal, or support a per-assignment setting. Also define whether one-time Questions/Actions/Tasks always use a fixed target snapshot and how external-source synchronization conflicts/errors are handled.

## Updated design gates

The next decisions to resolve before policy/Agent implementation are:
1. Define JetStream stream/consumer topology, retention, per-device delivery subjects, message schemas and durable cancellation/expiry reconciliation.
2. Approval workflow: second-person approval, step-up MFA, or both; who may configure/waive a gate.
3. Policy withdrawal semantics: remove policy artifacts only, or also reverse policy-made system changes.
4. Group departure semantics: what happens to a persistent Policy when a device leaves its target group.
5. User-context execution selection and no-logged-on-user behavior.
6. Continue-on-error scope/default and verbose output retention/upload.
7. Signing-key custody, rotation and offline revocation behavior.

The initial object model, policy code-controlled validation/remediation, elevated Agent default, conditional approval gates, continue/stop execution behavior, minimal-by-default logging and automated policy reconciliation for new group members are now owner-approved directions.


---

# H. Messaging platform evaluation — NATS, EMQX, Pulsar, Kafka and gRPC (2026-12-03)

**Status:** NATS remains the approved messaging platform. DEC-085 selects NATS over WSS/TLS for Agent-facing persistent connections while retaining native NATS/TLS for private Server-to-broker and broker-cluster links. Core NATS and JetStream responsibilities remain approved; implementation topology and measured capacity remain engineering work.  
**Question:** Is NATS the correct platform now that Euryphos requirements are clearer, or is another tool better for very high traffic and content routing?

## H1. Euryphos workload

The messaging layer must support:
- A very large number of persistent outbound Agent connections, with an architectural objective beyond one million endpoints.
- Per-device routing and targeted group distribution.
- Server-to-Agent commands, Questions, Actions, Tasks and persistent Policies.
- Agent acknowledgements, execution results, inventory/system information and status events.
- Durable delivery for work that must survive temporary disconnection, subject to its TTL.
- High-volume fan-out, reconnection recovery, backpressure and bounded queues.
- Policy and instruction package content flowing through the messaging tier, as requested by the owner.
- Encrypted transport. Browser, administrator API and Setup HTTP surfaces use HTTPS under DEC-052. Agent-to-NATS uses NATS over WSS/TLS on outbound TCP 443 under DEC-085. Private service and cluster links use native NATS/TLS.

The benchmark workload must include both concurrent connections and message/data rates. A high connection count alone does not establish capacity.

## H2. Candidate assessment

### NATS

NATS is the current leading candidate for Euryphos command-and-control messaging because it provides subject-based routing, pub/sub, request/reply, Core messaging, JetStream persistence and replay, clustering, gateways and leaf nodes. It has official Go clients and its server is written in Go.

NATS documentation describes a default maximum of 65,536 client connections per server process, configurable through server settings. It also describes building multi-node topologies capable of many millions of connections. These are architecture/vendor documentation claims, not measured capacity for Euryphos. TLS handshake cost during mass reconnects, OS resource limits, reconnect jitter and realistic message rates must be tested.

Official references:
- https://nats.io/about/
- https://docs.nats.io/concepts/what-is-nats
- https://docs.nats.io/concepts/jetstream
- https://docs.nats.io/learn/websocket/
- https://docs.nats.io/learn/object-store/
- https://github.com/nats-io/nats.docs/blob/master/reference/faq.md

### EMQX

EMQX is the strongest alternative to benchmark if Euryphos prioritizes MQTT as its Agent-facing device protocol. Its documentation describes clustered sharing of client sessions, subscriptions and routing state, and it supports MQTT over secure WebSocket (WSS), persistent sessions and QoS. EMQX Enterprise advertises up to 100 million concurrent MQTT connections per cluster; that is a vendor claim, not a capacity guarantee for Euryphos. Enterprise clustering and licensing terms must be assessed before selecting it.

MQTT over WSS is still MQTT carried in WebSocket frames after an HTTP(S) WebSocket handshake. It does not turn each MQTT message into an ordinary HTTPS request/response exchange.

Official references:
- https://docs.emqx.com/en/emqx/latest/develop/cluster/introduction.html
- https://docs.emqx.com/en/emqx/latest/develop/connect-emqx/mqtt-over-websocket.html
- https://docs.emqx.com/en/emqx/latest/

### Apache Pulsar

Pulsar is a capable distributed messaging and event-streaming platform with durable subscriptions, storage separation, multi-tenancy and geo-replication. Its architecture introduces additional broker, storage and metadata components. It is a candidate for large event-streaming backends, but is not currently the preferred primary persistent Agent connection layer for Euryphos.

Official reference:
- https://pulsar.apache.org/docs/

### Apache Kafka

Kafka is particularly strong for durable, partitioned event streams, high-throughput data pipelines, replay and downstream analytics. Its producer/consumer and partition model is well suited to processing large telemetry and audit streams. It is less direct as the primary interactive per-Agent command-and-control connection and would require application-level routing and command-delivery machinery.

Official references:
- https://kafka.apache.org/documentation/
- https://kafka.apache.org/design/

### gRPC over HTTP/2 with TLS

gRPC supports bidirectional streaming over HTTP/2, compact Protocol Buffer messages, flow control and TLS. It is the candidate to evaluate if the owner requires literal HTTP-based application transport rather than NATS or MQTT over WebSocket.

gRPC is not itself a message broker. A gRPC-only design would require Euryphos to implement and operate connection/session registries, per-device routing, durable offline queues, acknowledgements, retry/deduplication, group fan-out and delivery recovery. A hybrid gRPC Agent gateway with an internal broker is possible, but adds another major subsystem.

Official references:
- https://grpc.io/about/
- https://grpc.io/docs/what-is-grpc/core-concepts/

## H3. Engineering selection: retain NATS and use WSS at the Agent edge

**Security-baseline supersession (DEC-088, 2026-12-05):** broker authentication now requires standard PKIX chain, validity, EKU and DNS hostname/SAN verification against the configured broker endpoint, plus an independent exact SPIFFE URI SAN match. Both checks are mandatory. `InsecureSkipVerify=false` remains mandatory. This supersedes the earlier no-DNS-match exception; the standard Go TLS verifier can now be used without a custom verification bypass. Normal HTTPS hostname verification remains mandatory as well.

**OWNER-DELEGATED ENGINEERING SELECTION — DEC-085:** retain NATS as Euryphos' messaging platform and use NATS over WSS/TLS for persistent outbound Agent connections. This selection implements the stated intent: keep NATS as the fleet connection switch, preserve persistent full-duplex delivery, and provide an encrypted Agent entry that can traverse HTTP/WebSocket-oriented outbound network paths on TCP 443.

Native NATS/TLS remains appropriate for private Server-to-NATS service connections and broker-to-broker cluster, gateway and leaf-node links. It remains the lower-overhead transport on trusted private paths; WSS is selected specifically for the endpoint-facing network boundary.

**OWNER-APPROVED messaging responsibilities remain unchanged:**
- Core NATS carries transient real-time traffic such as live presence, heartbeat/status notifications and dashboard events.
- JetStream carries durable work and records that must survive temporary disconnection: Questions, Actions, Tasks, policy delivery notices, acknowledgements and results. Server/SQLite remains authoritative.
- JetStream Object Store carries chunked policy/instruction package content rather than large packages as single Core NATS messages.
- Agents verify package integrity and the required digital signature before execution. SHA-256 integrity checking does not establish signer identity.
- Use immutable object identifiers/keys for each policy revision; Euryphos retains authoritative version/revision history independently of Object Store metadata.

**Why not gRPC as the Agent connection:** gRPC bidirectional streaming can use HTTP/2, but it would terminate the persistent endpoint connections in the Master/API tier rather than NATS. A gRPC-only approach would require Euryphos to implement a second connection registry, device routing, durable offline queues, acknowledgements, group fan-out and delivery recovery. It would therefore duplicate or replace the very connection-switch role NATS was selected to provide. It is not the selected architecture.

**Engineering details still open:** stream and consumer topology, per-device subjects/ACLs, durable consumer behavior, message schemas, retention and storage limits, cancellation tombstones, TTL cleanup/reconciliation, replication, reconnect/replay, flow control, WSS ingress and production capacity. JetStream redelivery is at-least-once; Agent execution IDs, durable local execution state, deduplication and idempotency safeguards are required. Do not promise exactly-once execution.

NATS capacity must be measured with representative Go Agent workloads and failure/reconnect tests. Reconsider an alternative broker only if measured requirements or operational evidence show NATS is unsuitable, and obtain owner approval before changing the messaging platform.

**Transport proof-of-concept — blocking gate:** use the normal Go TLS verifier with the configured broker DNS name as ServerName, `InsecureSkipVerify=false`, the dedicated NATS root CA and the Agent client certificate. Add a separate `VerifyConnection` check for the exact provisioned SPIFFE URI without replacing standard verification. Real NATS WSS integration tests must prove correct DNS SAN + SPIFFE acceptance, and reject DNS SAN mismatch, wrong SPIFFE URI, untrusted issuer, expiry, wrong EKU and missing/invalid Agent client certificate. Also test handshake timeouts, WebSocket Upgrade, server PING/PONG, disconnect/reconnect, SNI passthrough and proxy behavior.

**WSS deployment/security rules:** the Agent-facing broker endpoint is a configured DNS name whose SNI and DNS SAN are verified by standard TLS validation. A dedicated public IP remains preferred to avoid listener contention, but SNI-aware routing is permitted only with end-to-end TLS passthrough. Require per-device mTLS and device-scoped NATS permissions. Do not expose the native NATS client listener publicly. Do not use a generic TLS-terminating reverse proxy in front of the NATS Agent listener without a separately reviewed device-identity preservation design. Configure proxy idle timeouts above NATS WebSocket ping intervals. Test explicit HTTP CONNECT proxy support and reject TLS interception for the broker identity path.

## H4. Required capacity validation

No published connection-count claim is a capacity guarantee for Euryphos. Benchmark NATS over WSS/TLS using the same Go Agent simulator and representative workloads. Compare an alternate broker only if NATS fails an acceptance target. Include:

1. Progressive concurrent-connection targets, including 100,000, 500,000 and 1,000,000 simulated Agents where test infrastructure permits.
2. Normal heartbeats, status updates and representative inventory/result payloads.
3. Group policy fan-out to increasing proportions of the fleet.
4. Simultaneous reconnects after broker/network outage, with jitter and backoff.
5. Durable delivery, offline retention, acknowledgement, duplicate handling and TTL expiration.
6. Large chunked policy transfers while ordinary control messages remain responsive.
7. Broker node loss, cluster recovery, rolling upgrades and storage failure.
8. Authentication/authorization overhead and TLS/WSS handshake cost.

Measure sustained messages/second and bytes/second, per-connection memory, CPU, network utilization, p50/p95/p99 delivery latency, queue growth, redelivery/duplicate rate, recovery time and cost per connected Agent. Publish measured topology and results; do not infer production scale from a vendor benchmark.

## H5. Implementation and capacity decisions remain open

**RESOLVED under DEC-052/DEC-053/DEC-085:** browser, administrator API and Setup HTTP surfaces use HTTPS; Agents use persistent outbound NATS over WSS/TLS; private Server-to-broker and broker-cluster links use native NATS/TLS. NATS remains the connection switch. These are selected architecture responsibilities, not claims that Agent transport or JetStream business messaging is implemented.

The remaining implementation work is WSS ingress and port-443 cohabitation, mTLS identity mapping, device-scoped authorization, explicit proxy support, NATS/JetStream topology, durable delivery and cancellation/expiry semantics, package storage, reconnect recovery, flow control and measured capacity.

## H6. Related owner decisions still open

- **NATS/JetStream implementation:** Define stream/consumer topology, per-device subjects and ACLs, durable cancellation/expiry records, retention, replication, flow control and measured capacity.
- Approval mechanism for sensitive Actions/Tasks: second approver, MFA step-up, or both.
- Whether policy withdrawal also reverses operating-system changes made by the policy.
- Whether leaving a target group withdraws a persistent Policy from the device.
- Whether group assignments pin a policy revision or follow a newly published revision.
- Whether one-time Questions/Actions/Tasks use a fixed target snapshot.
- User-context selection when multiple or no users are logged in.
- Default stop/continue behavior and exact override scope.
- Signing-key custody, rotation, revocation and offline trust updates.
- Normal Agent heartbeat/check-in interval and full inventory refresh interval. Existing code values are implementation facts only; no cadence is owner-approved. Keep lightweight liveness separate from scheduled full inventory.
- Group synchronization interval; one hour remains a suggestion, not an approved default.
- Preconditions' structured result and fail-safe behavior.


# I. FOSS SBOM and software supply-chain tooling (2026-12-03)

**OWNER-APPROVED REQUIREMENT — DEC-086:** Any externally developed SBOM, vulnerability-analysis or software-license-analysis tool adopted by Euryphos must be fully Free and Open Source Software. Do not make Euryphos depend on a proprietary scanner, a closed-source Agent, or a mandatory vendor-hosted analysis service. Prefer permissive FOSS licenses suitable for independent commercial use, and verify each exact release and its complete dependency/license inventory before adoption.

**Baseline FOSS toolchain for Server and Agent build/release pipelines:**
- **Syft — Apache-2.0:** generate SBOMs from source trees, filesystems, archives and built release artifacts.
- **Grant — Apache-2.0:** inspect SBOM component licenses and enforce a documented allow/deny policy.
- **govulncheck — BSD-3-Clause:** scan Go modules/source for known Go vulnerabilities and prioritize findings based on whether vulnerable functions are reachable.

Generate both SPDX JSON and CycloneDX JSON SBOM artifacts for the Server and Agent release outputs. Pin tool versions, verify downloaded tool binaries against upstream checksums/signatures/attestations, retain scan results, and make missing or ambiguous license data a review/fail-closed condition rather than silently allowing it. Keep tools as separate build/CI utilities; do not add them as Euryphos runtime dependencies or install them on every endpoint by default.

**Conditional additional vulnerability scanner:**
- **Grype — Apache-2.0:** its scanner code is FOSS and can consume Syft, SPDX and CycloneDX SBOMs. Do not treat its aggregated vulnerability database as having the same license as the scanner. Its upstream feeds have separate terms; the currently documented provider list includes Chainguard data with CC-BY-NC-ND 4.0 / commercial-scanner licensing conditions. Do not use the unrestricted default aggregate database for commercial Euryphos use unless every included feed's terms are audited. Enable Grype only with a documented, commercially compatible feed set; exclude any feed with non-commercial, no-derivatives or vendor commercial-scanner restrictions unless separately licensed. The upstream grype-db tooling supports explicit provider selection, so do not build a replacement database engine.

The initial toolchain does not require a new database or a continuously running service. Do not add Dependency-Track to the core deployment: although it is Apache-2.0, its current v5 release requires PostgreSQL and an OCI container runtime, conflicting with the initial SQLite/Debian 13/lean deployment constraints. It may be considered later as an optional external customer integration, not a core dependency.

Vulnerability-data licensing is separate from scanner-code licensing. Grype's database aggregates multiple upstream feeds, and the feed list includes sources with distinct terms. Before production use, inventory every enabled feed, record its data license and attribution requirements, and exclude any feed with non-commercial, no-derivatives or vendor-commercial-scanner restrictions unless an appropriate license has been obtained. The govulncheck tool source is BSD-style, while Go vulnerability database records are CC-BY 4.0; preserve required attribution for database content. Do not describe the feed/database as Apache-2.0 merely because Grype or its database-generation code is Apache-2.0. For any Grype deployment, explicitly select only approved feed providers; the open-source grype-db project supports provider selection, but each source still requires its own license review.

Endpoint-side SBOM collection is a separate design gate. Before shipping a scanner in the Agent or invoking it fleet-wide, verify Windows installed-program coverage, Linux package coverage, macOS (deferred) behavior, scan CPU/memory/I/O, payload size, update strategy and offline operation. Syft's build-artifact/file-system SBOM capability must not be assumed to equal complete Windows Add/Remove Programs inventory. Do not build a replacement SBOM engine when a suitable FOSS tool exists; use native OS inventory providers only where needed to supply data missing from an established tool.

Relevant upstream references:
- [Anchore Syft, Grype and Grant projects and licenses](https://oss.anchore.com/docs/projects/)
- [Syft](https://github.com/anchore/syft)
- [Grype](https://github.com/anchore/grype)
- [Grant](https://github.com/anchore/grant)
- [govulncheck / Go vulnerability tooling](https://go.dev/doc/security/)
- [Dependency-Track deployment requirements](https://www.dependencytrack.org/download/)

# J. Agent heartbeat, check-in cadence and fleet staggering (2026-12-03)

**OWNER-APPROVED REQUIREMENTS**

1. Heartbeat and check-in intervals are specified in seconds in the Agent configuration file so each customer can choose the cadence appropriate to its environment.
2. The Agent configuration includes a randomized stagger window, defaulting to **600 seconds (10 minutes)**.
3. For larger deployments, recommend **900 seconds (15 minutes) or more**. This is deployment guidance, not a mandatory fixed value.
4. Agents independently randomize initial connection/startup, periodic check-in scheduling and reconnection attempts. The objective is to distribute connection and message load rather than have a fleet reconnect at the same fixed delay after a shared outage.
5. Reconnection retry behavior uses bounded randomized backoff/jitter. Do not synchronize retries across Agents.
6. Apply fleet-load spreading to heartbeat/check-in, inventory and policy synchronization, startup/enrollment and recovery events. Keep lightweight liveness, full inventory refresh and policy synchronization as distinct configurable schedules.
7. Urgent server-originated instructions/notifications use the persistent NATS/WSS/TLS channel and do not wait for periodic check-in.

**Implementation details to validate:** exact Agent configuration key names, interval defaults other than the approved 600-second stagger default, randomization algorithm/distribution, retry bounds, and whether a customer chooses one shared stagger window or per-activity overrides. Do not invent additional defaults; document and test the final schema before release.

This decision supersedes the earlier open item in section H6 stating that normal heartbeat/check-in cadence had not been approved. The precise heartbeat and full-inventory interval values remain customer-configurable; no universal cadence is mandated.


**Historical DEC-085 TLS proof — superseded by DEC-088 (2026-12-05):** the former no-DNS-match policy required a blank Go TLS `ServerName`, which Go rejects when `InsecureSkipVerify=false`. The earlier prototype was removed and must not be restored. DEC-088 resolves this by requiring normal DNS hostname verification in addition to exact SPIFFE URI verification. No owner choice is outstanding; do not use `InsecureSkipVerify=true`.


## K. DEC-088 — Enterprise PQC and defense-contractor security baseline (2026-12-05)

**OWNER-APPROVED PRODUCT REQUIREMENT; implementation profile delegated to engineering.** Euryphos must be designed for high-assurance enterprise use with post-quantum cryptography as a required product capability, not a future optional feature. The product security target is CMMC 2.0 Level 2 control coverage, Level 3-relevant safeguards where practical, and a CNSA 2.0-aligned cryptographic profile where the customer's contract/system categorization requires it. This is a design target, not a certification or authorization claim.

**Required security direction:**
- TLS 1.3 is the default and target for all Euryphos-controlled network paths. TLS 1.0/1.1 are prohibited; TLS 1.2 is disabled by default and may exist only as an explicit, expiring compatibility exception.
- Require hybrid P-384 + ML-KEM-1024 key establishment for the PQC-required TLS profile; no silent downgrade to classical-only or ML-KEM-768.
- Require AES-256-GCM and SHA-384/512 profile support, with actual negotiated cipher/group verified in integration tests. If the selected TLS stack cannot enforce the profile, it is not qualified for the CNSA-aligned profile.
- Require ML-DSA-87 signatures for release artifacts, policy/instruction packages and privileged update metadata. Migrate TLS/PKI certificate signatures to ML-DSA-87 as the X.509/TLS/customer PKI ecosystem supports interoperable deployment; any transitional classical certificate signature must be explicitly documented and must not be called post-quantum authentication.
- Broker server identity requires standard DNS hostname/SAN verification and exact provisioned SPIFFE URI SAN verification. Keep `InsecureSkipVerify=false`. This dual check supersedes the earlier DEC-085 no-DNS-match exception and resolves the Go TLS API conflict without bypassing standard verification.
- CMMC/FIPS deployments require a CMVP-validated cryptographic module in the exact validated version and operating environment. A standardized PQC algorithm is not automatically a validated module implementation. Verify the module certificate covers each PQC operation before claiming FIPS-validated PQC.
- Implement cryptographic agility, certificate/key lifecycle, customer-managed HSM/KMS options, protected data-at-rest, signed updates, tamper-evident audit, MFA/RBAC and a control/evidence mapping.

The detailed algorithm profile, CMMC scope caveats, references, qualification gates and release-claim restrictions are in [SECURITY_BASELINE.md](SECURITY_BASELINE.md). This decision does not mean the current Go 1.23 binaries or current NATS/Agent transport are PQC-ready or production-qualified.
