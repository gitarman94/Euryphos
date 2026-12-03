# Euryphos Owner Working Agreement

**Status:** Active project-governance instruction  
**Applies to:** Euryphos Server and Euryphos-Agent repositories  
**Purpose:** Keep implementation aligned with owner-approved requirements and make progress reviewable without overwhelming the owner.

## 1. Approval is explicit

Every material requirement, architecture choice, security control, default, timeout, retention period, scale target, network topology and operator workflow must be labelled:

- **OWNER-APPROVED** — explicitly confirmed by the owner.
- **CURRENT IMPLEMENTATION** — exists in code; this does not imply approval.
- **PROPOSED — NOT APPROVED** — assistant recommendation or design proposal; do not implement as a requirement.
- **OPEN OWNER DECISION** — implementation is blocked pending owner direction.
- **SUPERSEDED** — replaced by a later owner-approved decision.

A merged PR, passing test, existing code path or prior assistant statement is not evidence of owner approval.

Do not silently convert proposals into requirements. Do not implement an OPEN OWNER DECISION. Ask the owner before making a material choice. If a safe implementation requires a temporary assumption, state it, isolate it, and obtain approval before it becomes a production behavior.

**Proactive owner questions are required.** Do not wait for the owner to notice missing product decisions. As each major capability or lifecycle becomes actionable, identify the unanswered choices, explain why they matter in plain language, and ask focused questions before committing to an implementation. Keep a living open-question register in the handoff. Ask questions in small, coherent groups; never silently decide a behavior because the owner has not yet specified it. Record every answer in the authoritative decision register and update affected Server, Agent and backlog documents.

## 2. Scale objective

**OWNER-APPROVED OBJECTIVE:** Euryphos must be designed for effectively unbounded horizontal growth, with a theoretical target that may exceed one million managed endpoints. The owner does not accept 300,000 as a ceiling or fixed target.

This is an architectural objective, not a claim that any current build can support infinite or million-device scale. No finite system can promise literal infinite capacity. The engineering obligation is to avoid arbitrary architectural ceilings, support horizontal partitioning/sharding and independently scalable services where needed, and validate capacity through progressively larger benchmarks. Any proposed scale architecture, partitioning model, broker, database, consistency model, deployment topology or capacity commitment requires owner review before it is treated as approved.

Current implementation remains a single-node Debian 13 + SQLite reference deployment. It is not qualified for million-device scale. Do not silently replace SQLite or introduce a distributed database, cluster, broker, or multi-tenant topology; present the trade-offs and obtain approval.

## 3. Communications boundary

**OWNER-APPROVED — DEC-053:** Agents are headless services. Each Agent initiates and maintains an outbound TLS connection to its assigned NATS broker cluster. Normal Agent management traffic—enrollment after bootstrap, heartbeat/presence, inventory, telemetry, jobs, commands, policy delivery, acknowledgements and results—uses NATS. The Agent does not poll the Master machine API and accepts no inbound connection from the Server. The Master publishes to and consumes from NATS; NATS routes messages and does not own the authoritative device/job state.

The Administrator Console and Setup remain separate web/administrative surfaces and use HTTPS. Agent-to-NATS uses the NATS protocol over TLS, not HTTPS. Agent verification is against a dedicated NATS server trust root; chain, validity and server-authentication purpose are checked, but DNS hostname matching is not performed. Do not disable chain validation or use Go's `InsecureSkipVerify`; implement explicit chain/EKU verification without a DNS-name check. The trust root must be restricted to NATS broker server certificates and must not be reused as a general-purpose web/server CA.

Each Agent has a unique, revocable identity and narrowly scoped subject permissions for normal operation. First enrollment uses the owner-approved reusable shared bootstrap credential shipped with the installer/package or XML configuration. That credential is deliberately extractable and is restricted to creating a new Server-assigned device identity and receiving only its own correlated enrollment response; it is never a normal Agent identity. Exact credential scope, rotation, quotas and abuse controls remain open. A valid authorized enrollment proceeds without a second manual device-approval step.

The NATS tier is independently horizontally scalable. Small deployments may co-locate Master, database and NATS on one host. Larger deployments separate these logical roles; NATS uses multiple broker nodes/clusters and inter-cluster gateways or edge leaf nodes as justified by measured load and network topology. Core NATS is the live routing layer. The database remains authoritative for durable application state; reconnect/replay, acknowledgement, deduplication and Agent-side durable journaling provide job reliability. JetStream is an optional persistence mechanism to introduce only where its topology and measured resource cost justify it.

**CURRENT IMPLEMENTATION — NOT THE APPROVED TARGET:** Agents currently use HTTP(S) request/response polling. The NATS package is currently loopback-only and the Master has only an internal mTLS health probe. Agent-to-NATS transport, external broker access, clustered brokers and the NATS message contracts are not implemented. Preserve this distinction in every status report and do not claim DEC-053 is implemented.

## Device records and optional groups

A successfully enrolled device is a connected fleet device in its own right. Group membership is optional and does not determine whether a device is connected, visible or eligible for authorized management.

Groups are named collections of devices used to make targeting easier. Administrators may use a group to select targets for policies, information queries/questions, and tasks or actions. Group membership organizes target selection; it does not itself grant permissions. RBAC, device identity, and action authorization remain separate controls.

## Operator simplicity

The product and its documentation must present a small number of clear workflows: install, secure, connect, manage and maintain. Do not expose internal architecture choices to administrators unless they must make a real customer decision. Do not present proposed or unimplemented features as available configuration choices. Keep the normal path guided, explain failures in actionable language, and retain detailed engineering diagrams as a secondary reference rather than the first thing an operator must understand.

## Documentation style

**Default to scan-first, detail-second.** Every primary document should make its purpose and important status understandable within a few seconds.

- Start with a one-paragraph purpose and a compact **At a glance / Quick read** section.
- Use descriptive, bold section headings that communicate the point without requiring every paragraph to be read.
- Prefer short bullets, small tables and simple diagrams over long blocks of prose.
- Put the most important decision, warning or current state near the top; keep technical explanation and edge cases below.
- Use diagrams when relationships or sequences are clearer visually. Keep each distinct lifecycle separate; do not combine unrelated flows into one mega-diagram.
- Link to deeper references instead of repeating the same explanation across documents.
- Keep status visible: **implemented**, **partial**, **planned**, **not implemented**, **CI passed** and **qualified** must not be conflated.
- Public-facing documentation should explain customer value and approved product behavior first. Keep capability boundaries and development maturity accurate without turning the manual into a catalogue of absent features. Do not use sales language to imply unfinished features are available.
- Describe devices as connected fleet records and groups as optional targeting collections for policies, information queries/questions and tasks/actions.

## 4. Milestone and change discipline

- Work in small, independently verifiable milestones.
- Keep each milestone narrow; run relevant tests and update documentation with the implementation.
- Maintain lifecycle and flow diagrams for server, ingress, Agent, identity, certificates, API, jobs, policy, storage, audit and deployment.
- Keep the implementation backlog synchronized with actual code and test status.
- Separate implemented, tested, production-qualified, proposed and owner-approved states.
- Do not expand scope or begin a major architecture branch without approval.
- Preserve the server and Agent repository boundary.

## 5. Required response format after each work request

Keep routine progress reports short. Do not produce thousands of words unless the owner asks for a detailed review.

Use this compact structure:

### Completed
- What changed, including repository/file/PR/commit links where available.

### Not completed
- What could not be completed and why.

### Approval needed
- Only the specific decisions blocking the next step. Ask direct, numbered questions; do not bundle unrelated decisions.

### Validation
- Tests/checks run and their result; clearly identify anything not tested.

### Documentation updated
- Exact files and links. State whether diagrams/backlog/handoff changed.

For a full audit or decision review, provide a separate detailed register. Do not repeat the full register in every milestone response.

## 6. Cross-chat continuity

Treat this document as the standing working instruction for future Euryphos chats. At the beginning of a continuation, retrieve the latest server and Agent handoffs, implementation backlog, lifecycle diagrams and owner decision register. Resume from repository state, not from an assumed prior assistant summary. Carry forward all OWNER-APPROVED decisions and unresolved questions. If repository state cannot be verified, say so rather than claiming work was done.

## 7. Current explicit owner directions

- Go server and Go Agent; no Rust/Python project dependencies.
- SQLite is the current database direction.
- Debian 13 Proxmox container is the reference server deployment.
- No Docker Compose requirement.
- Separate server and Agent repositories.
- Browser and Setup web surfaces are for administrator operations and use HTTPS.
- Agents connect outbound to NATS over TLS; they do not use the Master HTTPS listener for normal management traffic.
- **All HTTP-based Euryphos application ingress is HTTPS-only from first launch.** Port 80 and plaintext HTTP listeners/fallbacks are prohibited. Agent NATS transport is TLS, not HTTPS.
- **DEC-053:** persistent Agent-to-NATS messaging is the approved target; current HTTP polling is transitional implementation only.
- **Device grouping:** devices connect as fleet records; optional static or rule-based groups are collections for targeting policies, information queries/questions and tasks/actions. Group membership is not an enrollment state or a permission grant.
- NATS server trust on the Agent is rooted in a dedicated broker CA. Validate certificate chain, validity and server-authentication purpose without hostname matching. Do not use `InsecureSkipVerify` or disable chain validation.
- The three logical roles are Master, database and NATS. They may be co-located for small deployments and separated as scale requires. NATS must scale independently of Master.
- Design beyond one million Agents using multiple NATS clusters connected by gateways; avoid a single giant flat cluster and validate all capacity claims by load testing.
- Initial Setup uses a customer-provided trusted server certificate when available; otherwise Setup generates and installs a self-signed server certificate so HTTPS is available immediately.
- Setup must support routine certificate replacement/updates on every server. Invalid/missing certificate material must never trigger an HTTP fallback.
- The scale objective is effectively unbounded horizontal scalability and may exceed one million endpoints; 300,000 is not a ceiling. NATS' documented default connection cap is 65,536 per server process and is configurable; it is not a product capacity target or universal hard limit.
- Endpoint certificate lifetime default: 365 days.
- Endpoint renewal eligibility default: 90 days before expiry.
- Both certificate timing values must be customer-configurable server settings.
- Agent must provide a client-level GPS opt-out.
- Personal use free; corporate use licensed (licensing details still require final review).

This list does not imply approval of implementation details not explicitly stated here.


## 8. Policy authoring and deployment decision record

The numbered owner answers and remaining policy/instruction architecture questions are maintained in [OWNER_DECISIONS_AND_OPEN_QUESTIONS.md](OWNER_DECISIONS_AND_OPEN_QUESTIONS.md). That document is the detailed decision record for policy authoring, packaging, binary transfer, versioning, TTL, group targeting, reporting, signing, RBAC, audit and deployment controls.

Treat its OWNER-APPROVED items as requirements, FUTURE items as deferred, and OPEN items as design gates. Do not begin policy package/editor/delivery implementation until the immediate implementation gate in that document is reviewed. The owner-approved Agent-to-NATS/TLS communications architecture remains in force; a proposed HTTPS package download must not be interpreted as approval to create a direct inbound Agent connection or bypass that architecture.


## 9. Supplemental owner-approved execution and distribution requirements (2026-12-03)

The authoritative detail is in [OWNER_DECISIONS_AND_OPEN_QUESTIONS.md](OWNER_DECISIONS_AND_OPEN_QUESTIONS.md), section F. Important additions:

- Object model: Question collects/evaluates; Action performs an operation; Task combines Questions and Actions; Policy persists and defines validation/remediation.
- Individual Action/script definitions indicate whether approval is required. Some actions require no approval. Approval mechanism and override permissions remain open.
- Policy code determines validate-only versus validate-and-fix and may define preconditions; do not impose a universal policy mode selector.
- Agent service runs as root (Linux/macOS) or SYSTEM (Windows) by default. User-context execution must be explicitly declared.
- Tasks/instructions support continue-on-failure or stop-on-error. Default choice and exact scope remain open.
- Default Agent logs capture lifecycle/metadata/errors, not all command output. Verbose output capture is an optional Agent configuration.
- Policy withdrawal removes policy-owned local artifacts/state and logs the removal. Whether it also reverses machine configuration changes remains open.
- Group synchronization is scheduled and supports manual Sync now. One hour is a suggested, not approved, default.
- A persistent Policy assigned to a group remains associated with that group. Reconciliation automatically delivers it to newly matching devices without an administrator redeploying it.
- Owner requires all communications to be HTTPS and expects package/policy content to flow through NATS. Native NATS/TLS is not HTTPS; NATS over WSS is a possible technical path but must be explicitly reviewed against the literal HTTPS requirement before implementation.
- Signing certificates are managed in Server Settings > Certificates. Agents retain trusted public verification material locally so cached policies can be verified offline.

Do not silently select the open approval, transport, group-departure, key-custody or rollback semantics.


## 11. Messaging platform selection is not final

See [OWNER_DECISIONS_AND_OPEN_QUESTIONS.md](OWNER_DECISIONS_AND_OPEN_QUESTIONS.md), section H. NATS remains the leading candidate for Agent command-and-control; EMQX is the primary alternative to benchmark for MQTT device messaging. Pulsar/Kafka are better treated as event-streaming/analytics candidates, while gRPC over HTTP/2 is worth evaluating only if literal HTTPS application transport is mandatory.

No new broker or transport is approved by the evaluation. The WSS-versus-HTTPS interpretation remains an explicit owner decision. Do not implement a replacement or hybrid messaging architecture without approval.
