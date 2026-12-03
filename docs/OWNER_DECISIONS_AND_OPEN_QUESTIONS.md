# Euryphos Owner Decisions: Policies, Instructions, Authoring and Deployment

**Status:** Owner answers recorded; architecture details remain open where explicitly marked  
**Last updated:** 2026-12-03  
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

**Technical recommendation — PROPOSED, not a separate owner decision**

Use JSON for API metadata and manifests, and stream package contents as binary HTTP request/response bodies over HTTPS. HTTP(S) bodies are not restricted to JSON. Do not Base64-encode ordinary package files: Base64 adds roughly one-third transfer overhead and is unnecessary for binary HTTP bodies. Agents should stream downloads to temporary storage rather than requiring the whole package in memory. Use a cryptographic digest for integrity and a digital signature for authenticity. The exact manifest schema, archive/container format, compression, resumable transfer protocol and validation rules remain OPEN.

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

**OPEN implementation detail:** Define whether TTL clocks begin at creation, publication or dispatch; define behavior for already-running work at expiry; and define cleanup/archival semantics for expired result records.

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
- **Instructions:** questions, actions and tasks, including execution history.

The integrated editor belongs in the authoring experience. It is not a separate product.

## C. Cross-cutting architecture constraints

- The Server and Agent remain separate Go projects/repositories.
- SQLite remains the Server's local database direction.
- The reference Server deployment remains Debian 13 on a Proxmox container or host; Docker Compose is not required.
- Agents initiate outbound connections to the approved messaging tier; normal management traffic must follow the currently owner-approved Server/Agent transport architecture. Do not silently replace the approved transport with a different protocol.
- HTTPS is required for browser/API ingress. Package binary streaming over HTTPS is a transfer-format choice, not permission to bypass the approved Agent messaging architecture. The actual package-delivery path must be reconciled with the approved NATS/TLS design before implementation.
- Euryphos is not a general software distribution platform.
- A policy package must be completely downloaded and verified before execution.
- The integrated authoring/editor experience is a product direction; a VS Code extension is later work.
- No claim in this document implies that the corresponding feature is already implemented or production-qualified.

## D. Remaining decisions before implementation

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
11. **Delivery transport:** Reconcile package transfer with the approved outbound Agent-to-NATS/TLS architecture. Determine whether NATS carries package bytes, carries authorization/metadata while the Agent downloads package bytes over HTTPS, or uses another explicitly approved design. Do not assume a direct Server-to-Agent HTTPS connection.
12. **Editor safety:** Define how untrusted/incomplete code is edited, tested and signed; separate draft/test credentials from production signing authority. Decide whether testing uses an isolated Agent/VM or a safe validation mode.
13. **Conflict policy:** Define conflict severity, detection limits, warning/blocking behavior and how administrators resolve a conflict.
14. **Status model:** Define exact state names and allowed transitions for delivery, execution, policy health, remediation and removal.
15. **Retention and privacy:** Define TTL start points, cleanup behavior, aggregate retention, log redaction, and whether endpoint output can contain secrets or personal data.
16. **Approval workflow:** Is author permission enough to deploy, or can organizations require a separate approver for production targets? This must integrate with RBAC.
17. **Policy timing:** How are policy checks scheduled or triggered (interval, event-driven, on Agent start, manual request), and how are jitter, backoff and fleet load controlled?

## E. Immediate implementation gate

Before implementation of policy authoring or delivery, define and review the common object model, package/manifest contract, signing/trust model and Agent delivery path. The UI editor should follow those contracts, not invent them independently. Features marked FUTURE above remain deferred.
