# Euryphos — Project Context and Continuation Handoff

**Canonical continuation document. Read this before changing code whenever chat history is missing.**
**Snapshot date:** 2026-12-02 (server P1.7.2.1–2.3, PR #42 provenance, PR #43 milestone model, PR #44 enterprise audit and PR #45 agent trust roadmap merged. Agent P5.1.1–P5.1.3c3 merged in PRs #1–#10; Agent PR #11 P5.1.3d1a is open with current-head CI passing. Agent post-merge P5.1.3b run #46885041518 passed. Server P5.1.3b PR #46 merged at `12c3cbb9920abe5e03c92166652e0c416560c65a`; final push/PR workflows #46885323497/#46885337755 passed; post-merge run #46885718604 passed. Server P5.1.3c1 merged in PR #49 at `f37a7fb06c1db2c87e4ada01b589ca8d4b870565`; implementation branch push CI #46890065233 passed 31/31. Agent P5.1.3c2 merged in Euryphos-Agent PR #9 at `eef93ede1b3841c04cf8e1486b0012b161ecab8d`; Agent CI #46899659093 and Go validation #46899659223 passed. The mTLS implementation is merged on both sides and CI-validated. Disposable Debian 13 endpoint qualification remains outstanding. Server-side P5.1.3d1 staged renewal is merged in PR #50; Agent-side renewal staging, activation, CRL publication/revocation and persistent agent transport remain outstanding.)
**Repository:** `gitarman94/Euryphos` — central server only
**Companion repository:** [Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent) — separately installed endpoint client
**Project status:** Early development. Not production-ready.

This document deliberately consolidates the product definition, architecture decisions, implementation status, requirements, roadmap, test state, and AI continuation instructions. Keep the documentation set small: this file is the detailed handoff; the repository README is the short public-facing overview. Do not recreate separate roadmap, status, architecture, support, or installer Markdown documents.

## Owner approval and decision-status rules

This document set distinguishes project-owner decisions from observed code and assistant proposals. Use these labels consistently:

- **OWNER-APPROVED** — explicitly directed or confirmed by the project owner. Preserve the wording and scope; do not silently widen it.
- **CURRENT IMPLEMENTATION — NOT PRODUCT APPROVAL** — factual description of code/configuration that exists today. Its existence does not mean the owner approved it as the final design or policy.
- **PROPOSED — NOT APPROVED** — an assistant recommendation or design option. It must not be implemented as a product decision until the owner approves it.
- **OPEN OWNER DECISION** — a material choice that requires an answer from the owner before implementation or rollout.
- **SUPERSEDED** — a previous assumption or implementation choice that no longer represents the agreed direction.

No assistant-created default, security policy, architecture choice, protocol, port, retention period, platform support claim, licensing interpretation, or customer-visible behavior becomes approved merely because it was coded, merged, documented, or passed CI. Existing implementation is evidence of current behavior, not evidence of owner approval. Ask before crossing a material decision boundary. Do not infer approval from silence or from a request to continue with unrelated work.

For every material decision, record: a short ID; status; the owner's answer (or the proposal and why it is proposed); affected server/Agent components; resulting defaults and permitted overrides; security/operational consequences; and the milestone that implements and qualifies it. If the decision is open, keep the implementation or production rollout blocked at that boundary while continuing unrelated dependency-ready work.

## Owner decision register — 2026-12-02

The following records separate confirmed direction from current implementation and unresolved choices. This register is authoritative for scope control; detailed flows remain in the handoff and lifecycle documents.

### Confirmed by the project owner

| ID | Status | Direction |
|---|---|---|
| DEC-001 | **OWNER-APPROVED** | The Agent is a headless machine client. It communicates directly with the Euryphos machine API; it does not use a browser, browser UI, browser session, browser cookies, or administrator sign-in flow. Browser features belong to the administrator console only. |
| DEC-002 | **OWNER-APPROVED** | Agent-to-server communication uses HTTPS. This applies to enrollment/bootstrap and normal device API traffic. Plaintext HTTP is not an approved production transport. |
| DEC-003 | **OWNER-APPROVED** | Endpoint leaf certificates use a 365-day default lifetime, and renewal eligibility begins 90 days before expiry by default. Both values must be customer-configurable through server-side settings. A device already inside the configured renewal window should become eligible promptly. |
| DEC-004 | **OWNER-APPROVED** | "Government/defense-contractor-level security" is a high-assurance product objective. It is not a claim that Euryphos currently satisfies a named certification or compliance framework. The precise required baseline remains an owner decision. |
| DEC-052 | **OWNER-APPROVED** | HTTPS is mandatory for every Euryphos application endpoint from first launch. Port 80 and plaintext HTTP listeners/fallbacks are prohibited. Initial Setup uses a customer-provided trusted certificate when available; otherwise Setup generates and installs a self-signed server certificate. Setup must also support routine certificate replacement/updates on each server. Missing or invalid certificate material must block service startup rather than trigger HTTP fallback. |

### Current implementation facts — not approval

- The Agent supports HTTPS by default, but a persisted explicit HTTP test exception still exists.
- **CURRENT IMPLEMENTATION — SECURITY GAP:** browser HTTPS remains opt-in and a plaintext compatibility listener remains in the codebase. Both conflict with DEC-052; production operation must be blocked until HTTPS-only ingress is implemented and qualified.
- Device mTLS support exists in both repositories, but the dedicated server listener is disabled by default and the Agent uses it only when explicitly configured. The current default path still permits bearer-authenticated device requests.
- The current PKI code has a hard-coded 90-day endpoint leaf lifetime; the server renewal-staging endpoint has a hard-coded 30-day eligibility window. These are implementation values, not the approved customer policy in DEC-003.
- NATS broker/Master health-probe foundations exist. Persistent NATS Agent transport is not implemented.

### Proposed, not approved

- Make per-device mTLS mandatory for every normal Agent API request after a narrowly scoped HTTPS enrollment/bootstrap and certificate-issuance phase.
- Remove bearer fallback from normal device operations once mTLS identity is established; define an explicitly controlled, audited recovery/bootstrap process for lost or expired identities.
- Keep endpoint messaging on direct HTTPS API requests unless the owner explicitly approves another transport. NATS/WSS Agent transport must not be treated as selected or required.
- Separate Agent API ingress from the administrator browser listener at the listener/hostname level. The requirement for API-only traffic is approved; whether it requires a separate port, hostname, or certificate role is not yet decided.

### Open owner decisions — block dependent implementation

| ID | Decision required | Why it matters | Status |
|---|---|---|---|
| DEC-005 | Is mTLS mandatory for all normal Agent traffic after enrollment, with bearer authentication limited to a tightly scoped bootstrap/recovery path? | Determines authentication, ingress, credential lifecycle, enrollment and recovery. | **OPEN OWNER DECISION** |
| DEC-006 | Should Agent API traffic have its own hostname/listener/certificate, separate from the admin-console HTTPS listener, or may the API share a TLS listener while remaining a separate headless API surface? | Determines ingress topology, TLS identity and firewall configuration. | **OPEN OWNER DECISION** |
| DEC-007 | **SUPERSEDED by DEC-052** | Agent HTTP mode/test exception is not an approved product mode. Agent-to-server traffic must use HTTPS; remove the persisted HTTP exception from production builds and use HTTPS test fixtures. |
| DEC-008 | What formal assurance baseline applies: for example, CMMC 2.0 / NIST SP 800-171, NIST SP 800-53 controls, FIPS 140-3 validated cryptography, a customer-specific overlay, or a hardening target without a certification claim? | Drives crypto modules, evidence, access control, logging, development and release qualification. | **OPEN OWNER DECISION** |
| DEC-009 | What administrator authentication is required at first release: local accounts with MFA, enterprise SSO/SAML/OIDC, smart-card/PIV/CAC integration, or staged support? | Changes the identity provider, session model and operator workflow. | **OPEN OWNER DECISION** |
| DEC-010 | What privilege model should the Agent use for system-wide inventory and administrative actions: one elevated service, least-privilege service plus narrowly scoped privileged helper, or a platform-specific hybrid? | Affects service design, installers, threat surface and supported actions. | **OPEN OWNER DECISION** |
| DEC-011 | Should certificate renewal staging/activation be automatic under server policy, or should an administrator approve each device rotation (or only exceptions)? | The current server stages automatically when eligible, while parts of the roadmap describe operator approval. | **OPEN OWNER DECISION** |
| DEC-012 | Is NATS intended only for optional server-internal messaging/health checks, or should it remain at all? Agent transport over NATS is not approved. | Determines whether to continue investing in the broker or keep the product's Agent channel as direct HTTPS. | **OPEN OWNER DECISION** |
| DEC-013 | What customer control is required for inventory/telemetry retention, audit retention, data deletion/export and backup cadence? | Determines database growth, legal hold, reporting and restore behavior. | **OPEN OWNER DECISION** |
| DEC-014 | What initial fleet size and availability target must be supported (single-host SQLite with tested limits, or a defined HA/remote-database requirement)? | SQLite remains the approved current database direction; scale/HA constraints must be measured before promising capacity. | **OPEN OWNER DECISION** |



### Additional major decisions requiring owner review

The entries below are **OPEN OWNER DECISION** unless explicitly labelled otherwise. The "current" column describes implementation or documentation only; it is not approval.

| ID | Area | Current implementation / prior assistant proposal | Owner decision required |
|---|---|---|---|
| DEC-015 | Enrollment bootstrap | One-shot Agent enrollment sends an active server account's username/password to `POST /api/v1/enrollment` over the configured origin. The server creates a pending device and returns a unique device UUID plus bearer credential. After administrator approval, the Agent submits its Linux CSR using that bearer credential. | Should bootstrap use an admin/enroller account, a short-lived one-time enrollment token/code, pre-provisioned device identity, administrator-issued invitation, or a combination? What is the credential lifetime and who may issue/revoke it? |
| DEC-016 | Device approval | New enrollments become pending and require an administrator to approve before normal device operations. | Should every device require manual approval, or can selected enrollment sources/groups auto-approve? What checks should be mandatory before approval (serial, TPM, AD domain, certificate, ownership)? |
| DEC-017 | Device identity and duplicate handling | Server issues its own device UUID. Duplicate candidates are based on normalized SMBIOS UUID, with serial + manufacturer + model fallback. Admin chooses canonical record; merges/aliases preserve continuity. | Are these identity signals sufficient? Should TPM identity, motherboard replacement, VM cloning, reimaging, domain identity, or administrator-assigned identity participate? What should happen when signals conflict? |
| DEC-018 | API ingress and TLS topology | Current code has an opt-in browser HTTPS listener, a plaintext compatibility API listener and an optional dedicated Agent mTLS listener. These are implementation facts and include a security gap against DEC-052. | Which HTTPS hostname/listener arrangement should be used, and is TLS terminated directly by Euryphos or by a customer reverse proxy/load balancer? No option may expose plaintext HTTP. | **OPEN OWNER DECISION** |
| DEC-019 | Device authentication after bootstrap | Bearer-authenticated device API remains the default when `agent_api_url` is not configured. When configured, the dedicated mTLS listener requires the client certificate and does not fall back to bearer. | Resolve DEC-005: mandatory per-device mTLS for all normal traffic, bearer-only device auth, or a hybrid? Define exact bootstrap and lost/expired-credential recovery boundaries. |
| DEC-020 | HTTPS-only enforcement | **SUPERSEDED by owner-approved DEC-052.** Current server and Agent code still contain plaintext paths that must be removed. | Implement HTTPS-only ingress, remove TCP 80 and persisted Agent HTTP exceptions, and use HTTPS for local health checks and Setup handoffs. | **RESOLVED — IMPLEMENTATION REQUIRED** |
| DEC-021 | Agent dispatch transport | Current Agent polls the HTTPS/HTTP JSON API roughly every 30 seconds for one job at a time, then posts progress/results. No Agent push channel exists. | Is periodic HTTPS polling acceptable, or is lower-latency long-polling, Server-Sent Events, WebSocket, or another HTTPS-based mechanism required? Define expected dispatch latency and behavior behind proxies/firewalls. |
| DEC-022 | NATS role | Current NATS package is pinned to v2.15.3 and configured as a loopback-only broker with mTLS/ACL protections. The optional Master client performs an authorized health probe; business subjects and Agent subscriptions are not enabled. | Should NATS remain for internal Master/service messaging, be removed, or be used for Agent commands? Agent NATS/WSS transport is **PROPOSED — NOT APPROVED** and is not implemented. |
| DEC-023 | NATS endpoint architecture (proposal only) | Prior assistant documentation proposed one unique revocable identity per Agent, per-device NATS subjects/ACLs, a persistent outbound TLS or WSS connection, server-side durable job truth in SQLite, and reconnect synchronization. A 300,000-endpoint load-test example also appeared in the proposal. | Do not implement this proposal unless approved. If considered, decide whether Agent traffic is direct HTTPS or NATS-over-TLS/WSS, Core NATS vs JetStream, subject naming/permissions, durable delivery/replay, broker placement/cluster/failover, proxy support, and an actual capacity target. The 300,000 number is not an approved or tested capacity claim. |
| DEC-024 | Policy delivery | No general desired-state policy download/apply loop is currently implemented. The Agent currently downloads job/action payloads through the job-claim route. | What policy types should exist (software, patching, configuration, security baseline, schedules, inventory, maintenance windows)? Are policies pulled by polling, pushed over a live channel, or both? Define policy assignment, versioning, signatures, precedence, expiry and conflict resolution. |
| DEC-025 | Offline policy and command behavior | A proposal in the Agent handoff describes versioned, signed policies, encrypted local storage, and only explicitly designated offline-safe actions. This is not implemented. | Which actions may run offline? Which require fresh server authorization? How long may cached policies remain valid? What happens on revocation, clock drift, or policy conflict? |
| DEC-026 | Agent timing defaults | Current documented defaults are approximately 30 seconds for heartbeat/job polling and 15 minutes for full inventory. These were implementation defaults, not recorded owner-approved product settings. | Confirm desired defaults and allowed ranges for heartbeat, job check-in/dispatch, inventory refresh, metrics sampling, retry/backoff and maintenance windows. |
| DEC-027 | Job timeouts and recovery | Current Agent job deadline defaults to four hours (configurable 60 seconds–24 hours in the handoff); a server receive lease is ten minutes. Agent journals in-flight jobs and does not blindly replay uncertain work. | Are these values acceptable? Define per-action timeout policy, job expiry, cancellation, retry limits, pause/resume, offline duration, and how an operator resolves an indeterminate outcome. |
| DEC-028 | Agent configuration authority | Current Agent config is a local JSON file with server URL, device identity/credential, intervals, job timeout, CA trust file, optional mTLS API URL, HTTP test exception, GPS privacy setting and pending-job state. There is no general remote configuration-policy engine. | Which settings must be local-only, server-managed, or locally overridable? Define precedence, audit, config versioning, secret rotation and behavior if the server sends a value that conflicts with local security/privacy restrictions. |
| DEC-029 | Local configuration storage | Linux config is documented at `/etc/euryphos/agent.json`; Windows uses ProgramData. Linux credentials/key files use restrictive permissions. Windows DPAPI/ACL-protected key storage and macOS Keychain are incomplete. | Confirm config paths, encryption-at-rest requirements, key protection per OS, tamper detection, backup/restore and whether local administrators can inspect or change configuration. |
| DEC-030 | Agent privilege model | The Linux Agent service currently runs as root. The Agent handoff recommends a least-privilege service plus narrowly scoped privileged helper, but that design is not approved or implemented. Windows service identity/lifecycle is also incomplete. | Choose root/LocalSystem service, least-privilege service plus helper, or a platform-specific hybrid. Define exact privileged operations, service account rights, filesystem/network restrictions and whether a helper is acceptable. |
| DEC-031 | Job execution surface | Current real executors are `inventory.refresh` and constrained `service.control` (start/stop/restart/enable/disable). The design documents prohibit unrestricted arbitrary shell by default. | Should Euryphos support signed scripts or only typed actions? Define who authors/signs actions, code approval, arguments, sandboxing, output collection, timeout, audit, and whether remote shell is permanently excluded. |
| DEC-032 | Patch lifecycle | Patch scan/install is not implemented. Roadmap text proposes OS/package-manager-aware discovery, approval, staged deployment, verification and rollback. | Define patch sources and behavior for Windows Update, apt, dnf, pacman and atomic systems; patch rings, approval levels, deadlines, reboot rules, maintenance windows, rollback and emergency security updates. |
| DEC-033 | Software deployment | Install/uninstall executors and software catalog are not implemented. Prior design text proposes signed artifacts and hash/provenance validation. | Define catalog ownership, supported package types, approved repositories, internal artifact hosting, signature/hash requirements, install context, uninstall rules, detection and rollback. |
| DEC-034 | Configuration management | Desired-state configuration, drift detection and remediation are not implemented. Prior proposal describes versioned signed policies and conflict/precedence handling. | Define what configuration domains are controlled, how profiles/policies are assigned, precedence, exceptions, compliance reporting, remediation cadence and whether users can override settings locally. |
| DEC-035 | Inventory scope | Current Agent uploads five categories: system, network, storage, services and installed software. The owner requested broad endpoint visibility and a comprehensive device detail view. | Review the exact required fields, collection sources, freshness, unsupported-state reporting, sensitive-data exclusions, and whether inventory is full, incremental or both. |
| DEC-036 | Performance telemetry | High-frequency CPU, memory, disk I/O and network time-series sampling/graphs are not implemented. The Agent handoff contains a proposal for multiple rollup tiers (seconds/minutes/hours/days/months). | Is continuous performance telemetry required? Define counters, sampling intervals, retention/rollups, overhead budget, graphs/alerts and whether process/user activity is collected. |
| DEC-037 | GPS and privacy boundaries | GPS is not currently collected. Agent configuration defaults it off and the docs say a remote policy cannot override local disablement. Your requirement confirms a client-level ability to disable GPS; the default and remote-override rule were assistant-selected. | Confirm default state, whether the local Agent setting is an absolute opt-out, whether an administrator can request/enable collection, accuracy limits, retention, audit, and which platforms can provide coordinates. |
| DEC-038 | Data retention and deletion | SQLite stores current inventory, historical changes, jobs and audit records. A complete customer-configurable retention/deletion/export policy is not established. | Define retention separately for inventory history, telemetry, jobs/results, audit, enrollment events and backups; legal hold, export, deletion, archive/offload and per-customer limits. |
| DEC-039 | Audit assurance | Audit entries exist for user, job and Setup/PKI operations. A tamper-evident/immutable audit architecture, external SIEM export and retention/alerting requirements are not fully defined. | Define mandatory event fields, actor/target/authorization/target snapshot/correlation IDs, tamper evidence, write access, retention, export/SIEM, alerting and audit access controls. |
| DEC-040 | Administrator authentication | Current console uses local accounts with `admin` and `enroller` roles. The handoff records Argon2id password verifiers and a 15-character minimum. MFA, SSO/OIDC/SAML, LDAP/AD and PIV/CAC integration are not implemented. | Choose the first-release authentication methods, MFA requirement, AD/LDAP/Entra integration, smart-card/PIV/CAC requirements, session timeout and recovery/break-glass behavior. The current roles/password parameters are implementation choices, not confirmed final policy. |
| DEC-041 | Authorization / RBAC | Current roles are coarse (`admin` and `enroller`). Fine-grained roles, delegated administration, approval separation and tenant boundaries are incomplete. | Define roles/permissions, device/group scope, least privilege, separation of duties, high-impact approvals, two-person control and whether multiple organizations/tenants share a server. |
| DEC-042 | PKI hierarchy and crypto profile | Current implementation includes an Euryphos two-tier CA (offline root/online issuing intermediate), role-specific certificates, P-256 Agent keys/CSRs, certificate-purpose/EKU/SAN checks, CRL validation and protected key slots. Some details were selected during implementation. | Approve or replace the CA model, algorithms/key sizes, certificate profiles, key custody/HSM expectations, CA lifetime/rotation, customer-CA integration, CRL/OCSP strategy, backup/recovery and FIPS requirements. |
| DEC-043 | Certificate renewal workflow | Server renewal staging currently accepts an eligible request using the current mTLS identity; it stages a replacement and leaves the active certificate unchanged. Agent-side staging is in open PR #11 and is not merged. Activation, overlap, proof-of-possession, old-certificate revocation, fleet visibility and lost/expired-device recovery are incomplete. | In addition to approved DEC-003 timing, decide automatic renewal vs per-device/exception approval, renewal checks/retry cadence, staged certificate lifetime, overlap period, activation ordering, recovery process and audit/alerting. |
| DEC-044 | Certificate recovery and revocation | Current device revocation blocks identity through server-side device/certificate state; endpoint rotation does not yet publish a complete new device CRL lifecycle. Expired/lost Agent identity recovery is not complete. | Define lost key, expired cert, cloned device, compromised endpoint and CA compromise procedures; who may re-enroll, whether a one-time recovery credential exists, required approval, CRL publication and recovery audit. |
| DEC-045 | Server and database topology | Current supported deployment is single-node Debian 13 + local SQLite. Setup has a multi-node readiness foundation, not a working distributed deployment. Remote SQL Server is only a future candidate in documentation. | Confirm whether the product remains single-node SQLite for initial release, or needs separated Master/database/broker roles, remote DB, multiple Masters, clustering or HA. No remote database/HA work is approved by implication. |
| DEC-046 | Scale and availability targets | No measured production capacity or HA/failover qualification exists. A 300,000 endpoint example appeared only in the unapproved NATS proposal. | State expected endpoint counts per server, job throughput, dispatch latency, inventory volume, uptime/RTO/RPO and growth assumptions. Benchmark before publishing capacity. |
| DEC-047 | Deployment and network boundaries | Server reference target is Debian 13 in a Proxmox CT, with systemd and SQLite. Agent makes outbound connections. Current docs contain several ports/listeners and future proxy/cluster candidates. | Confirm required ports, bind addresses, DNS names, reverse proxy/load balancer support, outbound-only rule, proxy authentication, certificate termination and whether any inbound Agent connection is prohibited. |
| DEC-048 | Server/Agent update model | Server has tagged-release/provenance verification foundations; Agent has no complete signed self-update/rollback lifecycle. The Agent Linux bootstrap currently downloads source from GitHub and builds locally. | Decide release cadence, update rings, automatic vs operator-approved upgrades, signed artifacts/provenance, offline repos, rollback, compatibility matrix, pinning and emergency patch process. |
| DEC-049 | Setup, Maintenance and Console boundaries | Current architecture separates workstation-run Setup (verified SSH lifecycle operations), persistent server Maintenance (accounts/DB/PKI), and Main Console (fleet management). | Confirm these are the intended permanent operator experiences, who may use Setup/Maintenance, whether Setup must remain a separate local app, and which operations require explicit typed approval or two-person approval. |
| DEC-050 | Server-side configuration defaults | Defaults for online/offline grace, stale-job alerts, certificate expiry bands, Setup handoff and other time windows exist in implementation. They are not all recorded as owner-approved product defaults. | Review each customer-visible timeout/threshold and decide defaults, allowed ranges, configurability, per-customer overrides and audit behavior. |
| DEC-051 | Product assurance and compliance claims | "Government/defense-contractor-level" is a target objective, not achieved certification. The implementation is not currently FIPS-validated or formally certified. | Specify applicable contract/customer baseline (for example, CMMC/NIST controls or customer-specific requirements), assessment level, evidence, independent testing and what Euryphos may claim in product documentation. |

Decision order: DEC-005 through DEC-008 first, then administrator identity and Agent privilege, followed by renewal approval, NATS, data governance and scale. Ask and record answers one at a time; do not bundle unanswered choices into an implementation assumption.



---

## Current cross-repository readiness checkpoint — 2026-12-02

**Assessment:** Euryphos has a substantial central server foundation and a clearer secure-agent transport baseline, but it is not production-ready or enterprise-certified. The limiting work remains the end-to-end endpoint identity, reliable operation and real platform qualification.

- Server main has devices, normalized inventory, dynamic groups, jobs/claims/alerts, user/session management, audit, Setup, SQLite maintenance, PKI/CRL, browser HTTPS and optional NATS mTLS health-probe infrastructure.
- Agent main supports initial Linux/Windows inventory, bearer-token enrollment, 30-second heartbeat/job polling and initial service control. Real executors remain limited to inventory refresh and service control; patch/software/configuration/reboot/shutdown/self-update are not implemented.
- Euryphos-Agent PR #1 P5.1.1 merged: HTTPS-by-default, persisted HTTP test exception and redirect refusal. PR-head runs #46876173692/#46876127709 and post-merge main #46876430949 passed.
- Euryphos-Agent PR #2 P5.1.2 merged: bounded customer CA trust bundle, appended to system roots with normal chain/hostname verification. PR validation and post-merge main #46877805329 passed.
- Euryphos-Agent PR #3 P5.1.2a merged: Linux installer seeds `server_ca_file` before first enrollment via `--server-ca-file` / `EURYPHOS_SERVER_CA_FILE`. PR push/PR runs #46878627957/#46878639629 and post-merge main #46878835211 passed.
- Euryphos-Agent PR #4 P5.1.3a merged at `7f9888e962fa2525ef210cf5fb685056e2ec2fbd`: Linux generates a protected P-256 device key and exact device-URI CSR. Final push/PR #46880842609/#46880847732 and post-merge main #46881117069 passed.
- P5.1.3b merged in Server PR #46 (`12c3cbb9920abe5e03c92166652e0c416560c65a`) and Agent PR #5 (`5f66946de4eedbe9a1ee8bee42a5f8208946795d`). Server authenticates the matching approved device, validates and issues a client-auth certificate, stores public metadata and returns exact retries idempotently; Agent validates/stores the chain without exporting its private key. Server final push/PR #46885323497/#46885337755 passed; Agent push/PR #46884539366/#46884798020 and post-merge main #46885041518 passed.
- **Server P5.1.3c1 merged:** PR #49 at `f37a7fb06c1db2c87e4ada01b589ca8d4b870565`. The separate Agent API mTLS listener is opt-in on `:8443`, uses a dedicated protected `agent` service certificate, requires verified client certificates, exposes only five endpoint routes, binds URI SAN to the approved device/certificate DB record and checks the current CRL. Original implementation branch CI #46890065233 passed all 31 steps. The listener remains disabled by default.
- **Agent P5.1.3c2 merged:** Euryphos-Agent PR #9 at `eef93ede1b3841c04cf8e1486b0012b161ecab8d`. When `agent_api_url` is configured, heartbeat, inventory and job requests use the dedicated mTLS listener with no bearer Authorization header and no bearer fallback. Certificate enrollment remains on the existing HTTPS origin; mTLS mode requires HTTPS for both origins. Agent CI #46899659093 and Go validation #46899659223 passed tests, vet, Linux build, Windows amd64 and macOS arm64 cross-builds.
- **P5.1.3c3 server integration test passed:** `TestDeviceMTLSListenerPerformsRealTLSClientAuthentication` is included in `go test ./...`; server CI run #46901226560 passed. It exercises a real TLS client-auth handshake, bearer-only rejection, wrong-device binding, pending/merged state, expired certificate metadata, DB revocation and CRL revocation. The Agent live qualification harness merged in Euryphos-Agent PR #10 at `eccb391b522f113f23d393b476156eea73bb6c0f`; Agent CI #46900877581 and Go validation #46900879304 passed. Actual disposable Debian 13 CT execution remains outstanding.
- **P5.1.3d1 server-side renewal staging merged:** PR #50 at `122f19d3e1a8adc99c41c81f04d727eaa5f1192d`. Adds schema version 16 rotation records and a dedicated mTLS renewal route. A currently authenticated approved device may stage one replacement certificate within 30 days of expiry. Exact CSR retries are idempotent; a different staged CSR conflicts. New certificates must outlive the active certificate's recorded expiry. The active certificate is not replaced or revoked in this increment. Server push/PR validation runs #46951053165 and #46951070650 passed on PR head `f077df5f725418267abc5edbf965362cba0d72d5`.
- **Agent P5.1.3d1a staging:** implemented in open Euryphos-Agent PR #11. Current head `d6c72695d9b7b030e5dff4365db6002b441ccbc3`; push run #46953380527 and PR runs #46953396745/#46953396824 passed tests, vet, Linux build, Windows amd64 and macOS arm64 cross-builds. Not merged yet. The staged key, CSR and certificate remain separate from the active identity.
- **Next renewal slices:** finish review/merge of Agent PR #11; then proof-of-possession activation with overlapping old/new certificate acceptance and recoverable cutover; then old-certificate revocation and CRL publication. Device expiry warnings, administrator recovery, fleet status visibility and actual Debian 13 end-to-end qualification remain required. Do not enable the listener for a live fleet until Debian 13 qualification passes.
- Server HTTPS is enabled with `EURYPHOS_HTTPS_ENABLED=true`; the browser TLS listener serves both console and `/api/` routes using the Master browser HTTPS identity. The separate compatibility API listener defaults to `:80` and remains plaintext for legacy agent/Setup traffic. Keep it restricted to trusted networks until migration. Agent device certificates are now supported for API authentication when `agent_api_url` is configured; those requests omit bearer credentials and fail closed. The default remains on the legacy bearer path until the dedicated listener is explicitly configured after end-to-end qualification.
- The Linux agent service currently runs as root. Windows service installation/lifecycle is missing; macOS is future work. Encrypted agent segment storage, telemetry, NATS persistent agent transport, patch/software/configuration executors and signed self-update remain outstanding.
- Server platform work remains CI-validated but not target-certified. No published product release, real Linux/Windows server-agent vertical-slice qualification, RHEL-family runtime qualification, representative scale/HA test or disaster-recovery drill has passed.

Next: complete P5.1.3c3 disposable Debian 13 server-agent qualification. Verify valid mTLS succeeds; bearer-only, missing, wrong-device, pending, merged, expired and CRL-revoked identities fail; browser HTTPS and Setup remain unaffected. Do not enable the listener for a live fleet until this gate passes. Agent P5.1.3d1a is in open PR #11 with CI passed. Then implement P5.1.3d2 proof-of-possession activation and overlapping old/new certificate acceptance, followed by P5.1.3d3 old-certificate revocation/CRL publication and recovery. Also add fleet certificate-expiry visibility, automated CRL renewal/publication and an audited expired-device recovery path. Agent NATS/WSS transport is not an approved follow-on milestone. Do not begin it after these gates unless the owner separately approves it; direct HTTPS machine API communication is the confirmed direction.


## Operator experience — the simple path

The product should feel like five normal tasks, not a collection of internal services:

1. **Install:** launch Setup, review the host checks and install the server.
2. **Secure:** provide a trusted HTTPS certificate or have Setup generate a self-signed certificate. Establish trust before clients connect. HTTPS is mandatory; no port 80 or HTTP fallback.
3. **Connect:** install the Agent with the server's HTTPS address, then approve its pending device registration in the console.
4. **Manage:** use the Main Console for device inventory, groups and supported endpoint actions.
5. **Maintain:** use Server Maintenance for accounts, settings, certificate status/replacement, health and backups. Launch Setup only for installation, repair or deployment-level upgrades.

**Product boundary:**
- **Setup** is an on-demand deployment tool, not a permanent service or a daily management console.
- **Server Maintenance** is the persistent server-administration area.
- **Main Console** is for managing endpoints.
- **Agent** is a headless background service. It talks directly to the server over HTTPS and never needs a browser session.

Do not make the operator choose internal implementation details such as broker subjects, queue mechanics, database tables or certificate-signing internals. Do not present unimplemented topologies, NATS Agent transport, remote database options or clustering as working Setup choices. Show advanced deployment choices only when implemented, qualified and explicitly supported.

The detailed implementation notes below include historical snapshots. Any older instruction that describes HTTP, port 80, or opt-in HTTPS is historical evidence of the code at that time and is superseded by owner-approved DEC-052. It is not a deployment instruction.

## 1. Mission and product direction

Euryphos is an enterprise systems-management platform. It is intended to give authorized operators a detailed, searchable, current view of an organization's managed computers and servers, and to let them perform controlled changes across one device, selected devices, groups, or the wider fleet.

It is not just a patch dashboard or a remote shell. Its long-term responsibilities are:

- Inventory and visibility: hardware, operating system, software, services, network, configuration, security posture, certificates, sessions, and operational health.
- Fleet search: find devices using normalized hardware, OS, software/version, service, directory, configuration, patch, and security facts.
- Fleet operations: create authorized jobs against one endpoint, a static group, a dynamic group, or all eligible endpoints.
- Patch and software lifecycle: discover, approve, stage, deploy, verify, report, and where supported roll back updates and approved software.
- Configuration management: assign versioned desired-state policies, detect drift, remediate, and verify.
- Operational evidence: record who requested an action, which targets were resolved, when each endpoint received and executed it, the outcome, and verification evidence.

The governing product loop is:

**Discover → Normalize → Search → Target → Approve → Dispatch → Execute → Verify → Audit → Report**

A command being accepted, queued, dispatched, received, started, completed, and verified are different states. The UI must not claim success merely because a request was queued or a process returned exit code zero. Remote execution cannot be guaranteed to finish in milliseconds; the goal is immediate server acknowledgement, low-latency dispatch to connected clients, durable delivery to offline clients, and truthful per-device results.

### Product principles

1. Fleet-first: capabilities must work on one endpoint and scale to groups and the estate.
2. Inventory before automation: management decisions use timestamped and queryable facts.
3. Secure by default: administrator, device, command, package, and update identities are authenticated and authorized.
4. Safe operations: large changes require target previews, approval/maintenance controls, concurrency limits, and recovery policies.
5. Honest status: never invent, fabricate, or silently treat missing/stale/unsupported data as current.
6. Resilience: endpoints disconnect, machines sleep, server processes restart, and partial failures are expected.
7. Cross-platform consistency: expose common management concepts while using native platform mechanisms.
8. No unrestricted shell executor by default. Use typed actions with validation, authorization, audit, timeouts, and bounded output.

## 2. Non-negotiable project decisions

These decisions come from the project owner and must not be silently changed:

- **Implementation language:** Go. Do not introduce Python or Rust dependencies, helper services, installer runtimes, or build requirements.
- **Database:** Embedded SQLite is the default all-in-one option, using the pure-Go `modernc.org/sqlite` driver. Large deployments must be able to use a customer-provided network database engine on a separate host. Microsoft SQL Server is the leading external-backend candidate, subject to an explicit implementation decision and customer-provided installation/licensing. Do not treat SQLite as a network database or place its WAL file on a shared network filesystem. Do not reintroduce PostgreSQL or MariaDB without explicit approval.
- **Repository split:** server and endpoint agent remain separate repositories. The server repository must not contain the agent source or binary; the agent repository must not contain the server, admin UI, migrations, or a SQLite runtime.
- **Server deployment targets:** Debian 13 Proxmox LXC is the first implemented deployment target. The intended Linux server support matrix also includes RHEL 9/10 and compatible Rocky Linux/AlmaLinux systems through separate native deployment adapters. The current installer and Setup preflight are Debian-specific; do not claim Red Hat compatibility until its DNF/RPM/SELinux path is implemented and qualified.
- **Endpoint targets:** Linux distributions in the Arch, Debian, and Fedora families, Windows client/server, and a native macOS client in a later phase.
- **Keep the project compact:** avoid unnecessary files, duplicate documentation, speculative abstractions, and unrelated refactors. Add a new source file only when it creates a useful platform or responsibility boundary.
- **Performance matters:** bound request sizes, work concurrency, memory, database connections, inventory collection, and UI result sets. Do not load the whole fleet or repository into memory/context.
- **Preserve data and identity:** database-generated internal device IDs and the agent-facing UUID must remain distinct. Duplicate merges must preserve history and old agent-token continuity.
- **GPS:** must stay disabled by default and be locally controlled. A server policy must never override a local disabled state. Timezone collection is separate from GPS.
- **Product cost:** Euryphos is intended to be 100% free. Do not introduce per-device, per-server, per-connection, feature, broker, or database licensing fees for Euryphos itself. Customer-provided infrastructure and optional third-party products may have their own costs and licenses. Preserve all third-party and existing source-license obligations; do not misrepresent the license of code whose provenance has not been audited.

## 3. Repository ownership and source map

### Server repository: this project

- `cmd/euryphos-server/main.go` — current Go HTTP API, SQLite migration/queries, device, group, job, audit, and authentication logic. It is currently a large consolidated entry point; do not split it into many packages without a clear testability or ownership benefit.
- `cmd/euryphos-server/certificate_identity.go` — platform-independent, purpose-bound X.509 chain, SAN, EKU, validity and private-key-strength validation used by the HTTPS runtime.
- `cmd/euryphos-server/tls_runtime.go`, `tls_runtime_linux.go`, and `tls_runtime_other.go` — opt-in browser HTTPS configuration, protected Master identity loading on Linux, TLS listener routing and explicit unsupported-platform behavior.
- `cmd/euryphos-server/tls_runtime_test.go` and `tls_runtime_linux_test.go` — certificate, trust, protected-store, routing, HSTS and custom-port regression tests.
- `cmd/euryphos-server/maintenance_certificates_linux.go` and `maintenance_certificates_other.go` — read-only protected-slot leaf and CA hierarchy inventory for Linux, plus an explicit unsupported-platform response.
- `cmd/euryphos-server/maintenance_certificates_linux_test.go` — protected-store fixtures, four typed leaf slots, trusted-root/online-intermediate chain validation, metadata non-disclosure, expiry and configured-name mismatch tests.
- `cmd/euryphos-server/ui.go` — Go-served browser console and UI assets; browser API calls retain the configured same-origin HTTPS port, and Maintenance includes a Certificates view.
- `cmd/euryphos-server/main_test.go` — SQLite-backed server integration and regression tests.
- SQLite schema creation and compatibility upgrades are defined in `migrate()` and its helpers in `cmd/euryphos-server/main.go`. This is the single canonical schema source; there is no separate SQL migration file.
- `scripts/install.sh` — root-run Linux server installer/updater. It now has APT dependency handling for Debian 13 and a DNF/baseline SELinux file-context path for RHEL/Rocky/AlmaLinux 9/10 (P1.7.2.1, merged PR #39). Red Hat-family runtime qualification and first tagged RPM release publication remain open. Dedicated SELinux process confinement is merged in PR #41; it has not yet been exercised on a live target. The shared installer preserves configuration, backs up SQLite, verifies listeners, and rolls back failed activation.
- `deploy/euryphos.service` — native systemd unit for the unprivileged `euryphos` account, with only `CAP_NET_BIND_SERVICE` granted so the API can bind TCP 80 and the optional browser HTTPS listener can bind TCP 443.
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

Duplicate detection creates candidates; it never merges automatically. Strong match: normalized SMBIOS UUID. Fallback: serial number + manufacturer + model. Reject placeholder values such as unknown/OEM defaults. An administrator reviews candidates and explicitly chooses the canonical record.

A merge transfers relevant history, normalized child rows, memberships, and job associations; fills missing canonical scalar facts where appropriate; leaves a merged alias; and preserves old agent-token continuity by routing authenticated alias requests to the approved canonical device. Any change to merge semantics requires regression tests.

### Groups

Static groups have explicit membership. Dynamic groups use a bounded allowlist of typed fields and operators such as `eq`, `ne`, `contains`, `starts_with`, and `ends_with`, with `all` or `any` match semantics. Compile rules to parameterized SQL, never concatenate user-supplied SQL. Directory facts are normalized across Windows AD and Linux SSSD/realmd where available.

### Communication topology

The current agent checks in over authenticated HTTP requests and polls jobs; it does not yet use a persistent bidirectional message channel or broker. The protocol is an early contract, not a stable public API. The browser console and its same-origin browser API can use the opt-in HTTPS listener backed by the protected Master browser identity. HTTPS remains disabled by default. The separate HTTP API on TCP 80 remains for current agents and workstation Setup compatibility; it is not secured by browser HTTPS and must be restricted to trusted networks. P1.6.1 supplies purpose-bound X.509 validation primitives, and P1.6.4a wires the browser-server purpose into the listener. Endpoint mTLS policy, secure enrollment/bootstrap, enterprise CA/proxy lifecycle, retry/backoff, version negotiation, token rotation and replay protection remain open. Agent NATS transport is a proposal only, not an approved requirement.

## P1.6.4.4f — explicit NATS service activation and recovery (merged PR #20)

Merged into `main` at `efadde74c93d07b6b1de233088b8066d96656155` ([PR #20](https://github.com/gitarman94/Euryphos/pull/20)). Setup exposes distinct protected configuration, fingerprint-confirmed activation and recovery actions. Activation revalidates the Master client and NATS server identities, trust roots, exact rendered configuration, pinned NATS binary and systemd unit. It accepts only the expected disabled/inactive origin state, writes a root:nats 0640 durable journal with fsync/no-replace publication, starts NATS, proves the Master mTLS authorized publish/subscribe health probe, enables only after success, verifies enabled/active state and then removes the journal. Failure stops/disables NATS; an incomplete rollback retains the journal and the systemd pre-start guard blocks unattended startup. Recovery validates the journal and restores disabled/stopped state before removing it.

GitHub Actions validation passed on [run #46762469194](https://github.com/gitarman94/Euryphos/actions/runs/46762469194), including Go tests/vet, pinned NATS integration, release packaging, server/PKI builds and Setup cross-compilation. This is CI evidence only; isolated Debian 13/systemd ownership, activation and interruption qualification remains outstanding.

**Boundary:** PR #20 does not change `/etc/euryphos/euryphos.env`, set `EURYPHOS_NATS_ENABLED`, or restart the Master. The long-running Master NATS client remains separately opt-in and disabled by default. No business messaging, cluster routes, endpoint mTLS or secure enrollment are implemented.

## P1.6.4.4g — Setup-controlled Master NATS client activation and recovery (merged PR #23)

Implement a separate, operator-approved transaction for enabling the already-built Master NATS client after the local NATS broker has been configured and activated. Do not couple this to broker activation or installer execution.

Required behavior:
- Require explicit confirmation bound to the exact Master client certificate fingerprint, NATS server fingerprint, deployment/node identity and verified SSH target.
- Revalidate both role-specific certificate/key pairs, EKUs, SANs, trust roots, protected config and broker enabled/active state immediately before mutation.
- Capture the exact prior `EURYPHOS_NATS_ENABLED` setting and Euryphos service active/enabled state. Persist a root-only, fsynced pending journal before changing the environment file or restarting the service.
- Change only the Euryphos product environment setting; do not run OS package upgrades, change Debian/RHEL configuration, or restart unrelated services.
- Restart `euryphos.service` only within the explicit transaction. Verify the service is active, its API health reports `messaging=nats-mtls`, and a fresh authorized probe succeeds against the confirmed broker identity.
- On failure, restore the exact prior environment and service state, then verify the prior health state. Retain the journal and block unattended startup if rollback is incomplete.
- Provide read-only inspect and explicit recovery through Setup over the existing verified SSH channel. Recovery must never replay an uncertain activation automatically.
- Test successful enablement, invalid/mismatched fingerprints, unavailable broker, failed mTLS/ACL probe, service restart failure, SSH interruption, process termination and reboot recovery. Preserve the disabled-by-default behavior.

Merged into `main` in [PR #23](https://github.com/gitarman94/Euryphos/pull/23) at `47b3be9d7ae5a7a5af47f094fc768830b97fcc3a`, implementing [issue #22](https://github.com/gitarman94/Euryphos/issues/22). GitHub Actions run [#46765330861](https://github.com/gitarman94/Euryphos/actions/runs/46765330861) passed the full Go validation workflow. The merged source adds:
- `cmd/euryphos-pki/master_nats_activation.go`: root-only helper commands `activate-master-nats`, `inspect-master-nats` and `recover-master-nats`. Activation validates the exact NATS server and Master client certificate/key/trust identities, compares both operator-confirmed SHA-256 fingerprints, revalidates the rendered broker configuration and active broker, journals the prior environment and systemd state, changes only `EURYPHOS_NATS_ENABLED`, restarts only `euryphos.service`, checks API health for `messaging=nats-mtls`, and runs a fresh authorized NATS probe. Failure restores the exact prior environment and verifies disabled health; an incomplete rollback retains the journal.
- `cmd/euryphos-setup/pki_workflow.go` and `main.go`: local-token-protected activation, read-only inspection and explicit recovery routes, using the existing verified SSH channel and strict helper-operation allowlist.
- `cmd/euryphos-setup/ui.html`: separate Master-client controls and exact server/client fingerprint confirmations. Certificate issue/import flows prefill the Master client fingerprint when the Master client leaf is handled.
- `deploy/euryphos.service`: root-only `ExecStartPre` recovery guard for a pending Master-client activation journal.

**Current limitations / review gates:** CI passed, but it does not prove systemd transaction behavior on a real host. The unit tests cover environment parsing/preservation, strict journal validation (including malformed prior state), dual-fingerprint request validation, oversized request rejection, health URL validation and Setup helper allowlisting; the complete transaction failure-injection matrix remains to be added. In particular, verify journal recovery across a real reboot and confirm the pre-start guard restores the environment before the server process receives its EnvironmentFile. A disposable Debian 13/systemd qualification target is mandatory. The helper requires the Euryphos service to be active before activation; it preserves whether the unit is enabled or disabled. No live target has been changed.

**Disposable systemd qualification harness:** `scripts/qualify-master-nats-systemd.sh` exercises the actual `recover-master-nats --pre-start` helper through a temporary systemd unit. It creates a controlled pending journal, starts an isolated oneshot unit with the same `EnvironmentFile`/pre-start ordering, asserts that the launched process receives the restored `EURYPHOS_NATS_ENABLED=false` value, compares the complete restored environment bytes, and verifies journal cleanup. It does not stop or restart `euryphos.service`. Run only on a disposable Debian 13/systemd CT with the Euryphos helper installed:

```sh
sudo bash scripts/qualify-master-nats-systemd.sh
```

The harness temporarily replaces `/etc/euryphos/euryphos.env` and creates the production pending-journal path; its exit trap restores the original environment file and removes its fixture/unit. Do not run it on a production server. CI checks its Bash syntax and safety assertions, but the actual systemd execution result must be recorded from the disposable target. This harness covers the pre-start/environment-load ordering only; it does not replace full broker activation, failure injection, or reboot qualification.

Out of scope: broadening the current health-probe-only NATS ACL, business producers/consumers, agent persistent connections, cluster routing, certificate rotation, host OS updates, or enabling NATS from the installer. Debian 13/systemd qualification is a separate required gate.

## P1.6.4.4e — Master NATS mTLS client and authorized probe (merged PR #19)

Merged in [PR #19](https://github.com/gitarman94/Euryphos/pull/19), commit `d2ef0f2ca298fd97477e713804056ccfe0e30b0a`. The Master uses pinned `nats.go v1.48.0`, TLS-only loopback endpoint, explicit trust and exact server-name validation, and a bounded random-nonce authorized publish/subscribe probe on `euryphos.v1.health.probe`. Server connection is disabled by default and only enabled with `EURYPHOS_NATS_ENABLED=true`. The pinned NATS Server 2.15.3 integration test validates positive mTLS/ACL behavior, denied unauthorized subjects and rejection without a client certificate. CI passed in [run #46760736986](https://github.com/gitarman94/Euryphos/actions/runs/46760736986).

## P1.6.4.4d — protected NATS configuration provisioning (merged PR #18)

Merged in [PR #18](https://github.com/gitarman94/Euryphos/pull/18), commit `1e580ba4f440cdca8abc7eefb6e947271c45152e`. The root-only `euryphos-pki configure-nats` helper validates both role-specific chains, key pairs, exact EKUs/SANs and trust roots; requires the NATS server leaf to contain exactly the loopback IP SAN `127.0.0.1`; and validates the rendered config with pinned NATS Server v2.15.3 `-t -c` mode. It installs `/etc/euryphos/nats/nats.conf` as root:nats 0640 via same-directory temporary file, fsync and no-replace atomic rename. Setup exposes local-token-protected `POST /api/pki/configure-nats`. This writes configuration only, never enables or starts the broker. CI passed in [run #46759151538](https://github.com/gitarman94/Euryphos/actions/runs/46759151538). Debian 13 target qualification remains outstanding.

## P1.6.4.4c — NATS client identity and authorization contract (branch implementation)

Branch: `feature/p1.6.4.4c-nats-auth-contract`.

The `internal/natsconfig` package renders a single-node NATS configuration bound to `127.0.0.1:4222`. It configures the dedicated NATS server leaf and trusted-root bundle, requires client certificates, and maps the Master client certificate's SPIFFE URI SAN to the configured NATS user. The only current permission is separate publish and subscribe access to `euryphos.v1.health.probe`; no wildcard ACL, password/token, plaintext listener or cluster route is emitted.

This is currently a tested renderer contract only. It is not wired to Setup, the installer or the Master process, does not write `nats.conf`, and does not start NATS. Before operational use, Setup must validate both role-specific leaf identities and the loopback SAN, atomically write the protected config, and validate it with the pinned server binary. The Master must then use an explicit TLS client configuration and prove an authorized health-probe exchange. Do not add broad subject permissions until concrete producers/consumers are implemented.

## P1.6.4.4b — pinned NATS runtime and systemd packaging (branch implementation)

Branch: `feature/p1.6.4.4b-nats-runtime`.

- The Debian installer provisions the dedicated non-login `nats:nats` account, verifies it is not in the `euryphos` group, and verifies the Master account is not in the `nats` group.
- NATS Server v2.15.3 is pinned to official upstream Linux amd64/arm64 tarballs. The installer checks the upstream SHA-256 digest before extraction, rejects unsafe archive paths, verifies the single expected server binary and Apache-2.0 LICENSE, checks the binary version, and records upstream version/digest/URL.
- The packaged `euryphos-nats.service` runs as `nats:nats`, is systemd-sandboxed, requires the NATS server key/certificate and trusted-root bundle before startup, and is restricted to `/var/lib/nats` for writes.
- Both release and source-build package paths include the unit. CI checks archive contents, pinned digests and the fail-closed systemd unit contract.
- Installer deliberately does not enable or start NATS and does not generate a plaintext or placeholder config. No NATS TLS listener or active service is created by this increment.

Still required: protected configuration generation, server/client TLS and explicit mTLS, NATS authentication and subject-level authorization, Master-to-NATS client integration, real authorized request/response health probes, and independent activation/rollback/recovery. Isolated Debian 13 systemd qualification remains outstanding. See the P1.6.4.4b section in `docs/IMPLEMENTATION_BACKLOG.md` for the next implementation sequence.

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
- Internal service keys are currently root-owned mode `0640` and readable by the common `euryphos` group. This is per-purpose file separation, not dedicated NATS OS-user/group isolation. Dedicated NATS account/group permissions must be implemented with the NATS runtime and installer.
- Certificate/key replacement, rotation, revocation and rollback are not implemented.

**P1.6.3 qualification remaining**
- A reviewed replacement/rotation transaction with staging, overlap, connection checks and rollback.
- Revocation/disablement semantics and leaf reissuance workflow.
- Encrypted backup and tested offline-root/intermediate recovery.
- Injected low-disk, fsync, rename and partial-write failures.
- Actual target owner/mode/SELinux qualification.
- Dedicated NATS OS account/group integration with the future NATS runtime.

**Validation**
- P1.6.2 branch/docs full CI passed ([run 46644496328](https://github.com/gitarman94/Euryphos/actions/runs/46644496328), [run 46646821058](https://github.com/gitarman94/Euryphos/actions/runs/46646821058)).
- P1.6.3 multi-role code full CI passed ([run 46658245541](https://github.com/gitarman94/Euryphos/actions/runs/46658245541), [run 46658235197](https://github.com/gitarman94/Euryphos/actions/runs/46658235197)).
- P1.6.3 documentation follow-up full CI passed ([run 46658593237](https://github.com/gitarman94/Euryphos/actions/runs/46658593237), [run 46658575847](https://github.com/gitarman94/Euryphos/actions/runs/46658575847)).
- Post-merge `main` CI for merge commit `1d841a0` passed ([run 46662634102](https://github.com/gitarman94/Euryphos/actions/runs/46662634102)). The documentation/status synchronization commit also passed full CI ([run 46663102427](https://github.com/gitarman94/Euryphos/actions/runs/46663102427)).

**Strict runtime boundary**
P1.6.4a wires only the Master browser identity into an opt-in HTTPS listener for the console and same-origin browser API. HTTPS is disabled by default; invalid or missing enabled-mode certificate material stops startup. P1.6.4b adds read-only inventory of the Master browser leaf and three typed internal-service leaf slots; private key bytes are never returned to the API/UI. Internal-service certificates remain inactive because their runtimes are not integrated. Neither increment configures NATS, enforces agent/service mTLS, modifies SQLite schema, nor automatically enables/reconfigures a live deployment. No live deployment or customer certificate was modified.
 
## P1.6.4b Maintenance leaf-certificate inventory — merged PR #9

PR #9 is merged into `main` at merge commit `3760a3581850b547c23745d8e8ef72bffdedaf82`. Final branch push and pull-request validation both passed ([run 46675403075](https://github.com/gitarman94/Euryphos/actions/runs/46675403075), [run 46675419510](https://github.com/gitarman94/Euryphos/actions/runs/46675419510)); post-merge `main` validation is tracked separately.

**API and UI**
- Authenticated administrator endpoint: `GET /api/v1/maintenance/certificates`.
- Main Server → Maintenance → Certificates lists four protected leaf slots: Master browser HTTPS, Master-to-NATS client, NATS server, and NATS cluster client.
- The response includes subject, issuer, DNS/IP/URI SANs, serial number, SHA-256 fingerprint, chain length, not-before/not-after, days remaining, validation status, activation state, configured browser server name and generation time.
- The Linux handler reads certificates and corresponding private keys only from the protected PKI store. Private keys are used transiently to verify key correspondence and certificate trust, wiped from the temporary byte buffer, and never serialized or returned.
- Identity is reconstructed from the typed URI/DNS/IP SANs. Internal service role and deployment/node identifiers must match the typed slot; the service EKU, key match, expiry and trust chain are validated.
- The browser leaf is called active only when the HTTPS runtime flag is enabled. The three internal-service slots are reported inactive because NATS runtime/mTLS is not implemented. This view does not activate any certificate.
- Missing, malformed, expired, not-yet-valid, trust-unavailable, key-unavailable, invalid-role, wrong configured browser name and expiry-band states are explicit. This inventory covers leaf identities only, not CA root/intermediate lifecycle.

**Not included**
Certificate upload/issuance, renewal/replacement/rotation, revocation, CA root/intermediate inventory/recovery, agent mTLS, NATS runtime/mTLS, secure enrollment and privileged systemd controls remain unimplemented. The inventory does not modify SQLite schema or certificate files and does not change runtime configuration.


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
CA rotation/renewal, offline-root recovery, intermediate key replacement, backup/restore drills, failure injection, agent mTLS, NATS runtime/mTLS and secure enrollment remain outstanding. The additional CA metadata does not change SQLite schema, trust configuration or runtime listeners.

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
- HTTPS is opt-in. Set `EURYPHOS_HTTPS_ENABLED=true`, `EURYPHOS_HTTPS_SERVER_NAME=master.example.com`, and optionally `EURYPHOS_HTTPS_LISTEN=0.0.0.0:443` in the root-owned `/etc/euryphos/euryphos.env` file. The server name must match the installed certificate's DNS/IP SAN. HTTPS remains disabled by default to preserve existing deployments.
- The Linux server reads the Master key, leaf+issuer chain and explicit trust roots from the fixed protected PKI store. It verifies key correspondence, role EKU, certificate validity, chain trust and configured identity at startup. Missing or invalid material stops startup rather than falling back to HTTP.
- The browser console and browser API share one TLS listener. The old browser UI listener on TCP 8080 is not opened in HTTPS mode. TLS 1.2 is the minimum; HSTS is sent on TLS responses and browser session cookies are forced secure.
- The existing HTTP API on TCP 80 remains for current agents and workstation Setup compatibility. It is not protected by this browser HTTPS change. Keep it on a trusted endpoint/management network and restrict it with firewall policy. Agent mTLS and secure enrollment are separate future work.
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
- Initial lifetime defaults: offline root 10 years, issuing intermediate 3 years, service leaf 90 days. Begin a leaf renewal review 30 days before expiry. Rotation is explicit and approved; no silent replacement or unreviewed restart.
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

The initial CA/key primitives and Setup CSR/import/issuance workflows are merged. Remaining work is recovery/rotation/failure-injection and actual target qualification as listed above. Browser HTTPS runtime was integrated by P1.6.4a; endpoint/service mTLS, runtime trust enforcement for other services, and Maintenance certificate inventory/renewal remain in P1.6.4. The merged certificate workflows do not change current HTTP agent/Setup listener behavior or automatically enable HTTPS.

### Required tests before enabling CA issuance

Test CA hierarchy and issuer constraints, SAN/EKU boundaries, signature/key strength, certificate expiry, serial uniqueness, customer-CA import, offline-root never sent to the Master, intermediate key inaccessible to the Euryphos service account, leaf key unreadable by unrelated service accounts, and no key bytes in database/journal/logs. Failure-inject symlink/path traversal, wrong owner/mode, oversized PEM, low disk, interrupted writes, fsync/rename failure and rollback. Validate the same file ownership contract on Debian and the later RHEL/SELinux target matrix.

## Server distribution portability

The Go server binary and SQLite runtime are Linux-portable, but host integration remains distribution-specific. P1.7.2.1 is merged in PR #39 at `09aaa9fb42c2d3abf104f1490a3ca69491f1c7f7`: APT/DNF dependency adapters, GitHub CLI RPM signing-key verification, Setup DNF repository preflight, early SELinux state checks, persistent file-context mappings and deployment-manifest distribution metadata. CI passed on PR head in run #46784143875. No actual RHEL-family target drill has been completed. A first tagged RPM release/installer drill and real SELinux AVC review remain open; the dedicated service domains are implemented in merged PR #41. Do not disable SELinux or run broad OS updates; the product updater remains limited to Euryphos files.

## 5. Implemented server capabilities (source baseline)

Treat this section as a snapshot, not a substitute for checking current source and tests.

### Enrollment, identity, and API security

- Local accounts are stored in SQLite. Each account has a unique case-insensitive username, display name, salted Argon2id password verifier, role (`admin` or `enroller`), enabled/disabled state, and last-login timestamp. New verifiers use a 16-byte random salt, 32-byte derived value, and OWASP baseline parameters (19 MiB memory, 2 passes, 1 lane), encoded in a PHC string with algorithm/version/parameters. Existing PBKDF2-HMAC-SHA256 verifiers (600,000 iterations) are still accepted and upgraded to Argon2id after successful sign-in or enrollment authentication. Passwords are never stored in plaintext or reversibly encrypted. New/reset passwords require at least 15 characters, following the NIST SP 800-63B-4 single-factor minimum; no composition rules are imposed. This is not a FIPS 140 validated implementation and is not a compliance certification.
- First-primary-administrator bootstrap now runs from the workstation-driven Setup application. The Main Server no longer serves a /setup page or setup JavaScript; the bootstrap API accepts only loopback-originated calls from the target host.
- Ongoing server-account provisioning is now in the persistent Main Server → Maintenance area, not Setup and not fleet navigation. The Maintenance → Accounts view supports listing/creating administrator and enrollment-only accounts, changing roles, enabling/disabling accounts and resetting another user's password. The primary administrator cannot be disabled or demoted; active administrator-count checks remain in force. Role changes, password resets and disablement revoke target browser sessions, and create/role/enable/disable/reset changes are audited. Bootstrap still requires an empty users table and closes permanently after success; a unique SQLite index still permits only one primary administrator.
- The installer `reset-password` action prompts for a new primary administrator password twice with terminal echo disabled, changes the password hash in SQLite without restarting the service, revokes the primary administrator's sessions, and adds an `auth.admin.password_reset` audit event. It requires an existing active primary administrator and a server binary that supports the reset CLI; the installer checks for that capability and refuses to proceed with older binaries. Upgrade the server once before using `reset-password` if the currently installed binary predates this feature. There is no web-based password recovery flow; use the installer `reset-password` action when primary administrator access must be restored. `reinstall --preserve-data` only reinstalls software and preserves the database; it does not reset account passwords.
- Administrators manage accounts in **Main Server → Maintenance → Accounts**. The page supports account creation, role changes between administrator/enroller, enable/disable and administrator-driven password reset. An `enroller` can enroll endpoints but cannot sign in to the management console. Password resets, role changes and disablement revoke the target user's sessions. The primary administrator cannot be disabled or demoted; active-admin safeguards remain in the API.
- Enrollment uses the enrolling account's username/password once. Both `admin` and `enroller` roles can enroll endpoints. The agent installer does not persist that account password; the server returns a unique per-device bearer credential and stores only its hash.
- New endpoints remain pending until administrator approval. Approved-device authentication is checked on heartbeat, inventory, job polling, and result routes. Revocation clears the stored token hash.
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

The server can create/edit/delete static or dynamic groups, manage static membership, reevaluate dynamic rules, and target approved devices and/or groups with jobs. Group membership is expanded transactionally at job creation; overlapping targets are deduplicated; selected group ID/name snapshots remain in job history even if the live group changes or is deleted.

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

The server atomically marks a queued device target as `received` when the agent polls. The response includes a random per-delivery `claim_id` and a per-target `attempt` counter. A new claim ID is generated every time a queued target is claimed; the attempt counter increments. A **10-minute receive lease** returns an unacknowledged `received` target to `queued`, clears its previous claim ID, records `job.target.requeued`, and permits a new claim. Recovery is indexed by device/status/time. A job already in `running` may still dispatch its other queued device targets.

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

- `POST /api/v1/enrollment` — JSON username/password plus endpoint hostname/OS identity; accepts an active `admin` or `enroller` account and returns a new device UUID, per-device bearer credential, and pending-approval state.
- `POST /api/v1/devices/{id}/heartbeat` — approved device bearer.
- `POST /api/v1/devices/{id}/inventory` — approved device bearer.
- `GET /api/v1/devices/{id}/jobs/next` — atomically claim one queued device target; a returned job includes `claim_id` and incrementing `attempt`.
- `POST /api/v1/devices/{id}/jobs/{job}/result` — report started/succeeded/failed/cancelled outcome and the required `claim_id`; stale claims are rejected and duplicate matching terminal results are idempotently acknowledged.

Administrator-authenticated routes use an individual administrator's server-side session cookie and CSRF protection for state-changing requests:

- `POST /api/v1/auth/setup` — loopback-only bootstrap endpoint called over SSH by workstation Setup after the clean installation health check. It creates the first administrator only while the users table is empty; it is not available to remote browser clients.
- `POST /api/v1/auth/session`, `POST /api/v1/auth/logout` — authenticate with username/password and end an individual user session.
- `GET /api/v1/users`, `POST /api/v1/users`, `PUT /api/v1/users/{id}`, `POST /api/v1/users/{id}/password`, `POST /api/v1/users/{id}/disable`, `POST /api/v1/users/{id}/enable` — list/create accounts, change administrator/enroller role, reset another user's password, or disable/enable an account. Role and account-state mutations are audited; role/password/disable operations revoke target sessions where applicable.
- `POST /api/v1/devices/{id}/approve`, `POST /api/v1/devices/{id}/revoke`.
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

For the LAN-only browser test, the operator previously changed `EURYPHOS_COOKIE_SECURE=false` because a Secure cookie is not sent by browsers over plain HTTP. Treat this as a temporary insecure exception, not a production configuration. Restore `EURYPHOS_COOKIE_SECURE=true` after configuring and testing an appropriate HTTPS deployment; do not expose the raw HTTP listeners outside a trusted isolated network. No end-to-end server/agent enrollment has yet been reported.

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
2. The agent's initial Linux service runs as root. A least-privilege capability split and hardening are still required.
3. The agent currently permits HTTP only through explicit opt-in; HTTP exposes enrollment credentials and device bearer tokens to network interception. Normal deployments require HTTPS and the planned transport trust/mTLS migration.
4. The agent's one-shot source bootstrap downloads the current public branch without signed release provenance. The product release/update/rollback path for the agent is not complete.
5. Windows has a cross-build but no installer/service lifecycle. macOS is planned, not implemented.
6. P1.7.2.1 adds source-level DNF dependency handling, Setup DNF preflight and baseline SELinux file contexts for RHEL/Rocky/AlmaLinux 9/10. P1.7.2.2 RPM publication/staging and P1.7.2.3 process confinement are now merged. Runtime certification remains open until tagged-release consumption and real-target install/upgrade/recovery/AVC drills pass.
7. Populated-data upgrade, restore, failed-upgrade rollback, reboot recovery, and uninstall/purge behavior require repeatable disposable-target drills. Earlier operator-reported CT health checks do not validate the latest authentication and PKI revisions.
8. Fleet-scale load, failover, independent penetration/security review, and production support certification remain outstanding.

**Audit conclusion:** source validation is progressing and one CI defect was corrected, but the product is not production-ready. Keep the above blockers in the active backlog and do not label a platform or workflow production-supported until the corresponding real-target acceptance evidence exists.

## 8. Target product requirements to preserve

### Fleet/device record

One computer per device row. The Devices view must be server-paginated and searchable. Required default columns: hostname, local IP, server-observed connecting IP, OS/version, agent version, connectivity, last connected, and last boot. Administrative state (pending/approved/revoked) is separate from connection state (online/offline/never connected).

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

Fleet overview should include total/approved/pending/revoked, online/offline, OS/version, hardware/software summaries, patch/compliance, vulnerable/unsupported devices, agent version drift, job activity/failures, configuration drift, and inventory freshness. Every count drills down to real matching devices.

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

- Enrollment, approval, device heartbeat, and all five current inventory categories.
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

1. Enroll and receive its device token.
2. Wait for administrator approval.
3. Heartbeat and upload all five inventory categories.
4. Show normalized device fields, disks, volumes, services, and installed software in SQLite and the console.
5. Receive a typed job, execute a safe test action, and report success/failure.
6. Lose connectivity/restart and recover without losing or silently duplicating state.
7. Be revoked; old credentials must fail.
8. Preserve duplicate merge continuity where applicable.

Add protocol schema/version negotiation and compatibility tests. Then address RBAC/multi-admin, MFA/SSO, device certificate issuance/rotation/revocation, signed commands/artifacts, action approvals, privilege separation, least-privilege identities, proxy/custom-CA configuration, request replay resistance, secret rotation, sensitive inventory permissions, and tamper-evident audit/retention. The current local `admin`/`enroller` role split and per-user browser sessions are not a complete enterprise RBAC model.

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

### Debian 13 Proxmox CT layout

- Binary releases: `/opt/euryphos/releases/<version>-<checksum>/euryphos-server`.
- Active binary: `/opt/euryphos/current/euryphos-server` (atomic symlink).
- systemd unit: `/etc/systemd/system/euryphos.service`; use systemd drop-ins for local overrides rather than editing the release-managed unit.
- Root-only configuration: `/etc/euryphos/euryphos.env` (mode 0600). Upgrades must never regenerate or overwrite this file.
- Persistent state: `/var/lib/euryphos/euryphos.db`; SQLite WAL sidecars live beside it.
- Pre-upgrade backups: `/var/lib/euryphos/backups/`, root-only and integrity-checked.
- Service identity: unprivileged `euryphos:euryphos`.
- Logs: systemd journal; inspect with `journalctl -u euryphos`.
- No Docker, Compose, PostgreSQL, or separate database host.

### Install, upgrade, uninstall, and recovery

Both the server and `Euryphos-Agent` repositories are public. No GitHub token is needed to retrieve either public installer or source. The Linux agent installer now authenticates enrollment using a named local account; the administrator or a reusable `enroller` user supplies a username and password interactively. The password is not written to the agent configuration.

All server installer actions run as root inside the supported Debian 13 systemd CT. The current installer revision is `2026-11-29.13`. Source-build mode downloads the current public server source, builds it locally with Debian's Go toolchain, and keeps the Go toolchain in the CT.

**Initial install:**

```bash
apt-get update && apt-get install -y ca-certificates curl && curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- install
```

On a clean install, the account database is empty. Navigate to the web UI; `/login` redirects to the dedicated `/setup` page while no account exists. The first trusted operator enters an administrator username and password of at least 12 characters. No setup code is generated, stored, or displayed. The server creates the primary administrator in a transaction; the database prevents a second primary administrator, and subsequent setup API requests are rejected. After successful creation, the browser redirects to `/login`; later requests to `/setup` also redirect to `/login`.

**Upgrade an existing server** (preserves the database, users, device credentials, inventory, jobs, audit history, and listener/configuration settings; takes an integrity-checked SQLite backup):

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- upgrade
```

Installer revision 2026-11-29.13 runs the read-only operating-system and resource pre-flight before the first approval, so the operator sees CPU, RAM, disk, and system warnings before deciding whether to proceed. The first maintenance impact review then authorizes dependency installation, source download/build, and release staging; it does not authorize or precede the already-completed pre-flight. After the new release is built and verified, a second approval appears immediately before stopping the active service. Approval authorizes the final SQLite backup, atomic release activation, and restart of only `euryphos.service`. Declining the first prompt cancels before package changes; declining the second leaves the existing service running and the verified release staged. The API and UI are briefly interrupted only during the service restart. Resource findings do not create separate prompts. The installer never reboots the Debian CT or Proxmox host. If Debian sets `/run/reboot-required`, the installer displays the reason and manual `systemctl reboot` command, leaving the reboot to a separately scheduled maintenance window. If backup checks fail, it attempts to restart the previous service. SQLite is embedded; it is not a separate daemon, and schema compatibility changes run as part of Euryphos startup. If the service was inactive before the update, the installer preserves that inactive state.

For approved non-interactive change control, `EURYPHOS_CONFIRM_UPGRADE=1` acknowledges both approval stages. When the service was already inactive, the installer preserves that state and skips the second activation approval because no service interruption is required.

At completion, the installer checks for Debian's `/run/reboot-required` marker. If present, it displays the marker details and a manual `systemctl reboot` command. It does not prompt again or reboot the container automatically. A container reboot interrupts all services in the Debian CT and must be scheduled separately; the Proxmox hypervisor is never rebooted by this installer.

Browser sessions are persisted in SQLite and have an eight-hour lifetime. A normal service restart must not invalidate them. The upgrade path does not clear `admin_sessions`; an unexpected forced sign-in after a routine upgrade should be treated as an authentication/session defect and investigated, not as intended maintenance behavior.

A normal upgrade does not create setup/recovery codes or reset user passwords. The installer also removes retired `EURYPHOS_ADMIN_TOKEN` and `EURYPHOS_ENROLLMENT_TOKEN` entries from `/etc/euryphos/euryphos.env`; account and per-device credentials replace those global secrets.

**Reset the primary administrator password without reinstalling or restarting the service:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- reset-password
```

The installer securely prompts for the new password twice. The Go server updates the Argon2id password verifier in a single SQLite transaction, revokes the primary administrator's existing sessions, and writes an audit event. New/reset passwords require at least 15 characters. It does not stop or restart `euryphos.service`.

**Recover when every administrator account is inaccessible, preserving all data:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- reinstall --preserve-data
```

This is a software reinstall, not a database purge. It preserves the SQLite database and all existing accounts, devices, inventory, job history, and audit history. It does not reset passwords or provide account recovery. To regain access to the primary administrator account, use the installer's `reset-password` action; another administrator can also reset an account's password from **Access**.

**Uninstall while preserving data:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- uninstall
```

This removes the systemd unit and `/opt/euryphos` binaries, but intentionally retains `/etc/euryphos`, `/var/lib/euryphos`, the SQLite database and backups, user accounts, and the `euryphos` service account. A later `install` can reuse this state.

**Full uninstall and data purge:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- uninstall --purge
```

**Clean reinstall, deliberately discarding all prior data and accounts:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- reinstall --purge
```

Both purge actions require an interactive terminal and the exact typed phrase `DELETE EURYPHOS DATA`. Purge removes `/etc/euryphos`, `/var/lib/euryphos` (SQLite, WAL files, backups, users, and recovery state), `/opt/euryphos`, the systemd unit, and the `euryphos` service account. Purging is irreversible; do not use it for an ordinary upgrade or password recovery.

The Bash terminal UI checks effective CPU capacity (including cgroup quota when exposed), container RAM (cgroup v2/v1 limit, falling back to visible `/proc/meminfo` when the LXC ceiling is unavailable), and total/free bytes on the filesystem containing `/var/lib/euryphos`. An unavailable cgroup memory limit is an informational note, not a resource warning; the fallback reading is explicitly not presented as a verified CT limit. Disk thresholds use decimal GB to match Proxmox disk allocation units, while displayed capacities remain GiB. Baseline guidance: 2 vCPU, 2 GiB RAM, 10 GB disk with 5 GB free; recommended starting point: 4 vCPU for larger fleets/concurrent work, 4 GiB RAM, 20 GB disk with 10 GB free. Resource findings are displayed before apt or Go build work and do not create resource-specific prompts; an existing-server upgrade has the two maintenance approvals described above. The installer does not modify Proxmox resource settings. These are small-test starting points, not a production capacity guarantee.

The server uses `EURYPHOS_LISTEN=0.0.0.0:8080` for the IPv4-only web UI and `EURYPHOS_API_LISTEN=0.0.0.0:80` for the IPv4-only agent/API listener. Both sockets are opened explicitly with Go's `tcp4` network. The installer verifies `/api/health` on the API listener and `/login` on the UI listener, then prints IPv4 addresses only. The agent's `ServerURL` must be the API base URL, `http://<server-host>` when the API uses port 80. Browser API requests use credentialed CORS restricted to the same hostname and configured UI port. The default `EURYPHOS_COOKIE_SECURE=true` means authenticated browser sessions require HTTPS. Configure a trusted HTTPS reverse proxy before normal use or external exposure; the installer does not configure DNS, TLS, firewall rules, or the proxy.

### Non-data-destructive upgrade contract

1. Download, checksum-verify, build (when source-build mode is selected), and stage the release while the current service remains online.
2. Stop only `euryphos.service` to begin the short application maintenance window. The server handles SIGTERM/SIGINT, gracefully shuts down the UI and API listeners, and closes its SQLite handles.
3. Create the final pre-upgrade SQLite snapshot with `sqlite3 .backup` while the application is stopped; validate it with `PRAGMA integrity_check`. If backup validation fails, restart the previous service and leave the active release unchanged.
4. Complete release staging and verify the new server binary before asking for final service-activation approval. A failed pre-activation check restarts the previous service.
5. Never overwrite the live DB, config file, generated tokens, or agent device credentials as part of binary installation.
6. Install the release into a new immutable version directory, switch `current` using an atomic symlink rename, and reload systemd's unit definitions.
7. Restart only `euryphos.service` when it was active before the update. If it was inactive, preserve that state. A first install starts the new service.
8. On an active service, verify `GET http://127.0.0.1:80/api/health` plus `GET http://127.0.0.1:8080/login` locally (or the configured listener ports).
9. If startup/health fails, stop the new process, restore the prior symlink and service unit, remove stale WAL/SHM sidecars, restore the SQLite backup, and restart the old version.
10. Keep the pre-upgrade backup for manual recovery even after a successful upgrade.
11. Do not reboot the Debian container or Proxmox hypervisor for an application-only change. Prompt before rebooting the Debian container only when the OS reports `/run/reboot-required`; never reboot automatically.

A version's Go schema initializer may only make compatible additive changes automatically. Never use an application upgrade to wipe/reseed populated data. Before shipping any schema change, test it against a copy of a populated prior-version DB and prove devices, credentials, history, groups, jobs, audit, and sessions are preserved.

### Environment configuration

- `EURYPHOS_LISTEN` — browser web UI listen address; default `:8080`.
- `EURYPHOS_API_LISTEN` — agent/API listen address; default `:80`. The installer adds this setting to existing configuration without changing database settings.
- `EURYPHOS_DB_PATH` — SQLite file; installer default `/var/lib/euryphos/euryphos.db`.
- Local account records, password hashes, user roles, and browser sessions are stored in SQLite. No setup/recovery code table or global administrator/enrollment bearer token is used.
- `EURYPHOS_AUTO_MIGRATE` — Go schema initialization/compatibility upgrade toggle; default true.
- `EURYPHOS_ONLINE_GRACE_SECONDS` — server-derived device online grace, default 90, allowed 15–3600 seconds.
- `EURYPHOS_JOB_STALE_SECONDS` — running-job heartbeat visibility grace, default 180, allowed 60–86400 seconds. Overdue is observational only and never causes automatic requeue.
- `EURYPHOS_COOKIE_SECURE` — secure cookie behavior; installed default true.

Never expose unencrypted HTTP directly to untrusted networks. Terminate TLS at a correctly configured trusted proxy. Forwarded client-IP headers must be honored only from explicitly configured trusted proxies.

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

### Immediate next task

1. On a disposable Debian 13 or Ubuntu Linux endpoint, run the public `Euryphos-Agent` installer as root. Supply `http://<server-host>` as the server URL while the API listener uses port 80, then enter a username/password for an active administrator or enrollment-only account when prompted. The credentials are used for the one enrollment request and are not saved in the agent config; only the new endpoint's unique device credential is retained. Approve the pending device in the console and verify heartbeat, all five inventory categories, observation times, normalized server records, and device detail. Then run `inventory.refresh` and one safe service-control action.
2. Test the Linux agent's restart, reboot persistence, upgrade identity preservation, failed-upgrade rollback, repair, preserving uninstall, and purge only in a disposable VM. The installer is new and none of these runtime paths is yet qualified.
3. Repeat the end-to-end server-agent workflow on a disposable Windows VM. There is no Windows installer/service integration yet; use a controlled development launch and record exact OS/commit evidence.
4. Complete the remaining server CT lifecycle qualification: verify user/account and device credential preservation across upgrade, SQLite backup contents and restore, `reset-password` operation against a running service, `reinstall --preserve-data`, data-preserving uninstall/reinstall, failed-upgrade rollback, reboot persistence, and disk-full/backup-failure handling. Test purge only in a disposable CT.
5. Implement the distinct performance telemetry collection/ingestion/storage path and only then add the Performance UI. Keep this separate from 15-minute inventory snapshots and the 30-second heartbeat.
6. Finish signed agent releases and runtime qualification. The agent repository is already public; its Linux installer still needs real endpoint testing, and Windows installer/service support remains unimplemented. Publish the first tagged server release only after deployment qualification.
7. Keep patch discovery and installation deferred until real Linux/Windows collection and job lifecycle behavior is verified.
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

The agent's local JSON configuration remains a protected settings file, not a client database. It will hold server/connector URL and trust configuration, reconnect/backoff settings, local data-retention days, data directory, sample cadence/rollup policy and privacy controls. Local security/privacy restrictions take precedence over server policy; GPS remains locally opt-in and disabled by default.

### Protected local data files

The agent will maintain encrypted flat-file segments for versioned policies, offline commands, durable job state/results, boot events and performance telemetry. The client must be able to keep collecting bounded telemetry and execute explicitly authorized offline-safe tasks while disconnected, then upload queued results after reconnection.

Telemetry tiers are live/current, second-level, minute, hourly, daily and monthly. Metric rollups should preserve sample count, minimum, maximum, average, first and last values (and sum where meaningful). Average-only rollups hide short spikes. Monotonic counters must be converted to rates/deltas where appropriate. Discrete events (boot, shutdown, service change, job execution, policy application) remain timestamped event records and are never averaged. All tiers and local retention must be bounded by local configuration.

### Encryption and certificates

Use authenticated encryption (AES-256-GCM) with unique per-segment data-encryption keys. Wrap each segment key separately for (1) the local agent's protected key, so it can decrypt/aggregate offline files, and (2) a dedicated server data-encryption certificate, so the server can decrypt uploaded files. The corresponding server private key remains on the server or in its managed secret/HSM service and is never distributed to endpoints.

TLS trust is separate: clients validate the server TLS certificate/CA, and each endpoint receives a unique revocable device identity/certificate for mutual TLS. The data-encryption certificate must not be confused with the HTTPS listener certificate. Policies and commands also require server authenticity protection through signed, versioned payloads; transport encryption alone does not protect stored commands against local tampering.

This protects against ordinary local users and offline media theft. It cannot make data absolutely inaccessible to a fully privileged local root/Administrator while the service is running: such an administrator can inspect process memory or keys available to the agent. TPM/OS-backed key storage and least-privilege service execution reduce exposure but do not provide an absolute secrecy guarantee against the host owner.

### Persistent connection and connector tier

The selected leading implementation is **NATS Server as the live endpoint connection and message-routing tier**, rather than a custom Euryphos gRPC gateway farm. NATS Server and its maintained Go client are Apache-2.0 licensed. Confirm and record exact release/component licenses in the dependency inventory when integrating it.

### Deployment and data flow

- Start with one NATS Server process on the same host as the Euryphos master/control plane. This adds no separate physical server; NATS runs as a separately managed service/process.
- Scale out by joining additional NATS servers into a cluster. NATS forms a server routing mesh. Clients that connect to one cluster member learn available members and can reconnect to another member after a connection failure.
- Agents use one logical customer-facing connection service. Prefer TLS-native NATS or secure WebSocket (WSS) on TCP 443 according to customer firewall/proxy requirements. The official Go client supports WebSocket transport. If a customer permits raw outbound TLS but blocks WebSocket, expose native NATS/TLS on 443; if the network requires HTTP-compatible proxying, use WSS and test proxy behavior.
- Each endpoint has a unique revocable NATS identity/credential and tightly scoped permissions to publish/subscribe only to its own device subjects. Use TLS/mTLS and never embed a shared fleet-wide secret.
- The agent maintains a long-lived subscription such as `euryphos.device.<device-id>.command`. Euryphos writes the job and target to durable storage first, then publishes a NATS notification. NATS routes it to the node holding the endpoint connection.
- The same live channel carries command delivery, acknowledgements, results, policy update notifications and telemetry-transfer control messages.

### Durability and recovery boundary

Use **Core NATS** as the live notification/transport plane initially, not as the authoritative job store. Core NATS is intentionally not the durable record of a command. The Euryphos database remains the source of truth for queued jobs, policy versions, acknowledgements and results. If a notification is missed or a NATS node restarts, the agent reconnects and synchronizes to retrieve outstanding work. This avoids tying job durability to transient broker memory or requiring a per-device durable stream/consumer for every endpoint.

Do not use broker delivery as proof that an endpoint received or completed a job. Keep the existing claim/acknowledgement/result state machine and make delivery idempotent. NATS is a wake-up/transport signal; durable server-side state determines what work remains.

### High availability and NICs

A NATS cluster routes between server nodes, and clients can reconnect to other known members when one server disappears. A load balancer may distribute *new* connections, but it cannot move an established TCP/WebSocket session or preserve its live process/socket state after a node crash. On broker failure, agents reconnect with exponential backoff and jitter; commands remain durable and are reconciled after reconnection. This is fast recovery, not zero packet loss or transparent session migration.

For a minimal deployment, one host with NATS and Euryphos together is viable as a starting profile but is a single point of failure. For better availability, use at least two independently reachable NATS nodes or an appropriate cluster topology. If JetStream replication is later used, use the documented odd-sized quorum topology (typically three nodes) rather than a two-node quorum. The current plan does not require JetStream because Euryphos DB is the durable source of truth.

Multiple NIC ports are optional network capacity/redundancy, not a prerequisite for many TCP sessions. Linux bonding/LACP can distribute different client flows across physical links; a single TCP connection normally remains on one member link. NATS connection count is instead constrained by RAM for connection/subscription state, file descriptors, CPU (especially TLS handshakes and reconnect storms), kernel socket/network state, NIC throughput and actual message rates. The NATS sizing guide identifies connections/subscriptions as memory consumers and recommends raising `LimitNOFILE` substantially for large installations (its example hardened service uses 800,000); this is a tuning reference, not a 300,000-connection guarantee.

### Alternatives and licensing

EMQX is not the preferred dependency for Euryphos: since 5.9.0, its BSL 1.1 license requires a commercial license for clustered deployments and restricts third-party hosted/embedded use. Do not assume older Apache-licensed EMQX versions describe current releases. NATS Apache-2.0 is materially better aligned with the no-per-connection/no-cluster-license requirement. Recheck license notices when pinning exact versions.

### Scale qualification

300,000 persistent endpoint connections remains a target, not a tested capacity. Load-test one-node and clustered NATS with representative TLS/WSS sessions, unique device authentication, idle keepalives, command bursts, telemetry throughput, slow consumers, server restarts, node failure, DNS/LB changes and synchronized reconnect storms. Measure RAM per client, total FDs, CPU/TLS, p95/p99 command delivery, message loss/recovery and aggregate network throughput before publishing server sizing.

The master/control plane is a separate availability problem. NATS can remain connected while the master is down, but operators cannot issue new commands until an active master returns. A standby master needs safe database ownership/failover and durable database recovery. Do not run two active Euryphos processes against one SQLite database file over a network share; SQLite remains a single-host database here. Broker HA does not automatically make the master or SQLite state highly available.

## 17. Current implementation status for this scope

- Server configuration table, initial defaults, validated central Go configuration manager and administrator settings API: implemented in the development branch; CI passed for commit `d4e69a77492c7b660eb5cb77845539b043bc32e0`.
- Settings UI: not implemented.
- Configurable retention enforcement and archive-before-purge jobs: requirements documented; not implemented.
- Automated SQLite maintenance scheduler and metrics: requirements documented; not implemented.
- Client encrypted segment format/key wrapping: architecture documented; no implementation committed yet.
- Client metric collection, hierarchical rollups, local retention cleanup and upload: not implemented.
- Device certificate issuance/rotation and dedicated server data-encryption certificate delivery: not implemented.
- Persistent connector tier, broker and connection failover: architecture required; not implemented.
- Linux systemd service: initial implementation exists. Windows service and macOS launchd: not implemented.


---

## 18. Modular deployment roles and scale profiles

### Logical components

Euryphos must be modular enough to deploy its three workload roles together or independently:

1. **Master / control plane:** web console, public API, administrator/device authentication, policy and configuration management, job orchestration, authorization, reporting and administrative workflows.
2. **Database / persistence:** durable devices, inventory, users, sessions, jobs, audit records, policies, telemetry indexes/metadata, server configuration and maintenance state.
3. **Connection / messaging plane:** NATS Server maintains persistent agent connections, subscriptions and live message routing. The NATS role can run on the master host initially and later be moved to its own host or cluster.

These are logical roles and service boundaries. They must not require separate physical machines in a small deployment.

### Supported deployment profiles (target architecture)

**Profile A — All-in-one (default):**
- One VM runs Euryphos Master, embedded SQLite and NATS Server.
- Installer configures all three services locally.
- SQLite database, WAL and SHM files remain on local persistent storage.
- No database server installation, license or separate VM is required.
- Appropriate for smaller deployments whose measured write rate and availability requirements fit a single host.

**Profile B — Split database:**
- Master runs on its own application VM.
- NATS may remain alongside Master or run on independent node(s).
- A customer-provided network database engine runs on a dedicated database VM or managed database service.
- Master connects over a private network using authenticated TLS and a least-privilege database identity.
- Microsoft SQL Server is the leading external-backend candidate, but is not implemented yet. It is installed, operated and licensed by the customer; Euryphos does not bundle or pay for it.
- SQLite remains embedded/local only; it is not the remote database option.

**Profile C — Separated enterprise / HA:**
- Multiple Master application instances behind an application load balancer.
- NATS cluster across independent hosts/failure zones.
- External database service with its own availability, backup, recovery, sizing and monitoring plan.
- All Master instances use the same supported external database and NATS service.
- Requires stateless/shared session behavior, distributed-safe background scheduling, singleton/lease-based task ownership, idempotent event processing, schema coordination and tested leader/failover behavior.
- Do not run multiple active Master instances against one SQLite file or a network-shared SQLite database.

### Database backend boundary

Current source has a useful initial `database/sql` dependency but is SQLite-only in reality: `openDatabase`, schema setup, PRAGMA statements, SQLite-specific DDL, and SQL constructs (including `INSERT OR IGNORE`, `AUTOINCREMENT`, `rowid`, `COLLATE NOCASE`, SQLite time functions and conflict behavior) are embedded in the consolidated server source. Switching only the driver or DSN is not enough.

Before implementing a remote engine:
- Introduce a defined database/repository boundary while preserving clear transaction ownership.
- Separate dialect-specific schema creation/upgrades from application services.
- Replace SQLite-only SQL with portable operations where practical and isolate necessary dialect differences.
- Define backend capability/version checks and safe connection-pool defaults.
- Move bootstrap database driver/DSN/credentials and TLS trust into protected deployment configuration (the service must read these before querying `server_config`).
- Keep runtime-adjustable operational settings in `server_config`; never store the only database connection credentials in that table.
- Add backend-specific integration tests for migrations, transactions, constraints, indexes, concurrency, backup/restore and failure handling.
- The installer must support a local SQLite option without prompting for a remote DB. External mode should validate connectivity/permissions and must never silently create or switch to a local database if the configured external DB is unavailable.

Euryphos remains a free product. External database software is customer-provided; the applicable database license, subscription and infrastructure costs are borne by the customer. Microsoft SQL Server is the current candidate because the product owner has experience with it. Do not bundle SQL Server binaries, credentials or extensions, and do not represent SQL Server Express as sufficient for the highest scale target without benchmarking and checking its edition limits.

### NATS separation

NATS Server is an independently configurable service role. Initial installation can start it on the Master host. Larger deployments can move it to a dedicated host or cluster without requiring endpoint re-enrollment, provided the customer-facing NATS DNS identity and certificate trust remain stable. Master connects to NATS through an authenticated internal endpoint. Agents know only the logical connection service and their device identity; they must not know where the database or Master instances are physically located.

### Configuration boundary

- `server_config` holds customer-adjustable application settings such as retention, maintenance cadence, agent defaults and job limits.
- Bootstrap configuration (database driver/DSN/secret, NATS URLs/credentials, service listen addresses, certificate/key paths and storage paths) must remain in protected deployment files/environment or a secret provider. The application needs these before the database-backed configuration table is accessible.
- The admin UI should eventually expose only safe operational settings. Database credentials, private keys and bootstrap topology are not editable as ordinary settings-table values.

### Current status

- All-in-one Master + SQLite is the only implemented deployment.
- NATS is documented as the selected live connection tier but has not been integrated into executable code yet.
- Remote database support is not implemented. Microsoft SQL Server is a candidate only; no external database backend, installer mode or HA master mode should be advertised as available.
- Multiple active Master instances are not supported with the current SQLite-only code.
- The project needs load tests to publish supported device counts and server sizing for each deployment profile.


---

## 19. Server installer: Basic/Custom topology wizard and private trust

### Installer interaction

The installer can start the on-demand browser-based Setup UI locally on an administrator workstation, separate from the persistent Main Server → Maintenance area and Main Console fleet pages. Setup is used for initial installation and supported Euryphos server-component lifecycle work; it is not an always-running service. For an existing Master, an authorized Maintenance administrator generates a short-lived code; the operator starts Setup locally, connects to the Master over verified SSH and redeems the code. The Master does not launch a process on the workstation. The temporary Setup listener runs only for the selected operation and exits afterward. Code-level target support includes Debian 13 and RHEL/Rocky/AlmaLinux 9/10; Red Hat-family runtime certification remains outstanding. The updater changes Euryphos application components only and never updates the host operating system. The installer prints a local setup URL for access through the Proxmox/local console browser or an SSH tunnel. A desktop app or terminal-only installer wizard is not the intended primary experience. Equivalent explicit CLI automation remains available.

**Basic — all-in-one (default):**
- Master application on the current host.
- SQLite database file on local persistent storage.
- NATS Server on the same host.
- Installer configures local service processes, loopback/private listeners, startup dependencies, service accounts, local certs and health checks.
- A clean installation should not ask the operator to provision or locate an external database or NATS host.

**Custom — distributed placement:**
- Master application host is the machine where the Master installer is run.
- Database placement: local SQLite (supported) or customer-provided external SQL Server (future; reject selection until SQL Server adapter is implemented and qualified).
- NATS placement: same host as Master or a separately provisioned NATS host/cluster.
- For each remote component, prompt for a hostname/FQDN or IP, port, TLS identity and trust configuration. Validate hostname/SAN and certificate chain; test connection and authentication before enabling/restarting Master.
- If the component is installed on a different machine, the installer runs there separately in a role-specific mode. Do not use an implicit SSH remote installer and do not transfer private keys between hosts.
- Include a review screen showing the exact role placement, endpoint URLs, ports, trust CA identity and unsupported/unavailable features before writing configuration.
- Support command-line flags/environment variables for non-interactive automation, with secrets read from protected files/stdin or a secret manager, not echoed or placed in process command lines.

Proposed interface (not yet implemented):
- `install --profile basic`
- `install --profile custom --role master`
- `install --role nats` on each NATS host/cluster member
- Custom Master configuration values: `EURYPHOS_NATS_URLS`, `EURYPHOS_DB_DRIVER`, `EURYPHOS_DB_HOST`, `EURYPHOS_DB_PORT`, `EURYPHOS_DB_NAME`, and protected secret/certificate paths.
- Database engine selection must be constrained to supported implementations. For the current source, only local SQLite is valid. A Custom choice pointing at SQL Server must fail clearly before making changes until an actual SQL Server backend ships.

The current `scripts/install.sh` accepts install/upgrade/reset-password/uninstall/reinstall actions and installs only the current SQLite-based Master. Preserve existing upgrade, backup, rollback and purge safeguards while evolving the lifecycle workflow. Setup must support first installation, reinstall/repair, cluster expansion, component addition/removal, supported topology/configuration changes, and coordinated Euryphos server-component upgrades. A normal upgrade preserves the saved topology and settings unless the operator explicitly selects a reviewed topology change. Each lifecycle operation requires preflight, impact review, backup where state may change, staged activation, health/compatibility verification and rollback.

### Private Euryphos service trust

The user's intent is to allow only authorized Euryphos servers/services to communicate, preventing an intermediary from impersonating or silently intercepting a service.

Implement a private service PKI with these rules:

1. A customer can either import an existing private enterprise CA chain or initialize a dedicated Euryphos service CA.
2. The CA public certificate is installed on the services that must trust it. The CA private signing key is retained on the designated protected trust authority (preferably offline/HSM-backed or under a restricted CA service). It is not copied to every server.
3. Each Master instance and each NATS server/node generates its own private key locally and receives its own signed leaf certificate. A SQL Server host receives a server-authentication certificate configured in SQL Server's certificate store.
4. Certificates contain role/hostname DNS or IP SANs and narrowly scoped EKUs. NATS cluster route certificates need both serverAuth and clientAuth because each node acts as both TLS server and client on cluster links. Master-to-NATS clients use client identity; NATS presents its server identity. Do not reuse the agent device cert or data-encryption cert.
5. Master↔NATS client connections require TLS with client certificate validation (mTLS), plus NATS authentication and subject-level authorization. A certificate trusted by the CA must not automatically receive arbitrary publish/subscribe permissions.
6. NATS↔NATS cluster routes have their own TLS configuration and require mTLS. NATS documentation explicitly distinguishes client TLS, WebSocket TLS, and cluster TLS; enabling one does not secure the others.
7. Master↔SQL Server uses encrypted TLS with validation of the SQL Server certificate chain and hostname/SAN, plus separate least-privilege DB authentication and network ACLs. Do not claim ordinary SQL Server TDS connections support the same client-certificate mutual authentication model as the NATS service links.
8. Public/browser HTTPS certificate, internal service CA, agent/device identity CA, and server data-encryption certificate are distinct roles. They may be chained to customer-approved roots only with deliberately defined EKU/SAN/policy and separation-of-purpose; default to distinct signing intermediates.
9. Enrollment/join flow must never accept arbitrary self-signed peers or disable verification. Preferred remote-node flow: generate private key/CSR on the node, authenticate the join request with a one-time scoped bootstrap authorization or controlled offline CSR transfer, approve the role/hostname on Master, sign the CSR, and return only the leaf certificate + chain. The node private key never leaves that node.
10. Support certificate expiry monitoring, renewal before expiry, overlap during rotation, revocation/disablement, and audit records for node enrollment and trust changes. CA compromise procedures must permit replacement of the CA and rotation of every dependent leaf.

The private CA certificate is the common trust anchor, not a common shared private key/certificate. Sharing one service private key across Master, NATS and DB would make any one host compromise compromise all identities and make per-node revocation impossible.

### Installer ports and topology checks

The installer must display required inbound/outbound connections per selected role. At minimum:
- Agent→NATS customer-facing TLS/WSS endpoint: typically TCP 443 if configured there.
- Master→NATS internal client endpoint: private network, TLS/mTLS.
- NATS↔NATS cluster routes: private network, TLS/mTLS (default route port must be explicitly documented/configured).
- Master→database: private network, TLS certificate verification and DB authentication (SQL Server default instance commonly uses TCP 1433, but the customer may configure another port).
- Administrator→Master web/API: configured HTTPS endpoint or customer-managed trusted reverse proxy.

Do not imply that any protocol becomes HTTP-compatible simply because it listens on TCP 443. NATS native TLS on port 443 may be blocked by HTTP-only proxies. Offer WSS on TCP 443 for environments that permit WebSocket upgrades, and test the customer's proxy/load balancer path. NATS's client, WebSocket and cluster TLS blocks must all be configured independently.

### Current status

- Current installer: all-in-one Master + SQLite only.
- Workstation-driven local browser Setup UI for clean Debian 13 Basic-profile installation and first-admin bootstrap: implemented. The guarded single-node Euryphos application update is also implemented. Existing-deployment repair/reinstall, expansion, arbitrary reconfiguration, node/topology changes and multi-node lifecycle operations remain unavailable.
- Remote NATS install/configuration and Master connection: NATS not yet integrated in Go code or installer.
- External SQL Server backend: not implemented; customer installation remains future option.
- Private service CA, node CSR enrollment, mTLS enforcement, certificate rotation/revocation: architecture specified, not implemented.
- Existing agent HTTP polling remains the only working connection protocol; persistent NATS transport is not implemented.

---



## 20. Setup lifecycle workflow and persistent Main Server Maintenance

### Product boundary

There are three distinct areas. Setup is not just a first-install form, and it is not the ongoing maintenance interface.

1. **Setup UI — deployment lifecycle, invoked on demand.** Used for initial installation, reinstall/repair, deployment expansion, topology/configuration changes, and coordinated upgrades of Euryphos server components. It runs only for the selected operation and exits after completion.
2. **Main Server → Maintenance — persistent operations.** Served continuously by the always-running Main Server. It provides ongoing server administration and issues a secure one-time handoff code when the operator needs to pair a locally started Setup session with this Master.
3. **Main Console — fleet operations.** Device inventory, groups, policies, jobs, endpoint status/performance and fleet audit remain focused on managing the customer's computers.

Do not build a second always-running Setup/Maintenance daemon. Do not put server administration into endpoint pages. Setup is an on-demand workflow; Maintenance is a persistent area of the Main Server.

### Setup UI — deployment lifecycle

Setup must be available for these lifecycle scenarios:

**Initial installation**
- Select Basic or Custom deployment.
- Configure supported role placement for Master, Database and NATS.
- Configure local or remote hosts, FQDN/IP, ports, data paths, listeners and trust configuration.
- Import customer certificates or generate an internal Euryphos service CA and initial role certificates.
- Validate DNS, network reachability, service endpoints, certificate chains, SAN/EKU and version compatibility.
- Create the first primary server administrator only after the initial server configuration is validated.
- Install/start the selected Euryphos-managed components and provide the Main Console and Server → Maintenance addresses.

**Reinstall or repair**
- Reinstall/repair one component or the server stack without automatically erasing its configuration, certificates, database or administrator accounts.
- Detect existing installations, record the current versions and component roles, and present exactly what will be replaced.
- Back up configuration, certificate metadata/material (securely), database and any component state affected by the operation.
- Distinguish application reinstall from clean deployment reset/data purge. Destructive reset requires a separate explicit confirmation and backup warning.
- Preserve user accounts, sessions where compatible, device identities, inventory, jobs, audit and customer settings unless the operator explicitly chooses a supported reset operation.

**Expansion and cluster changes**
- Add or remove supported Master instances, NATS nodes or other Euryphos-managed server components.
- Expand a NATS cluster or change supported node membership and connection routes.
- Change role placement, endpoints, listeners, network settings and service trust relationships.
- Validate cluster membership, unique node identity/certificate, connectivity, authorization, version compatibility, capacity prerequisites and health before committing changes.
- Show which services and agents may experience reconnection or interruption. Do not promise session migration or zero downtime unless the particular topology has been tested to provide it.
- For an unsupported role/topology (for example, external SQL Server before the adapter ships), fail clearly before changing the deployment.

**Configuration changes**
- Allow supported changes to current deployment configuration, including role endpoints, cluster topology, service ports, trusted CA roots and component settings.
- Distinguish application settings that can safely be changed in Main Server → Maintenance from deployment/bootstrap configuration that changes how components connect or trust each other.
- Require a pre-change snapshot, validation, explicit review and rollback path for topology, network, trust-root or persistent storage changes.

**Coordinated server component upgrades**
- Setup is the deployment-level workflow for upgrading Euryphos server components, individually or as a coordinated compatible set. This includes the Master application, NATS integration/broker where Euryphos manages its version, server-side APIs/web assets, database adapter/schema and other Euryphos-managed server components as they are implemented.
- Read the current deployment manifest and component versions; compare them with the selected release's compatibility matrix and upgrade prerequisites.
- Identify dependency ordering, schema changes, certificate/configuration format changes, required backups, expected downtime, rollback limits and agent reconnection impact.
- Stage downloads/packages and verify authenticity/integrity before service interruption.
- Create and verify backups before any irreversible state/schema transition.
- Upgrade components in a defined order, coordinate schema/application compatibility, start/reload only affected services, then run health checks and cross-component TLS/connectivity tests.
- Do not allow unsupported mixed-version combinations. Where a rolling upgrade is supported, state that explicitly; otherwise use a controlled maintenance window and coordinated restart.
- Keep the previous component versions and configuration available for rollback when schema compatibility permits. If a migration is irreversible, disclose the boundary and require a verified recoverable backup before proceeding.
- A failed health check must stop further rollout and invoke the planned rollback/recovery path; never report success based only on a process starting.

Customer-managed external database engine upgrades are controlled by the customer and the database vendor. Setup may detect/report supported engine and schema compatibility and coordinate Euryphos-owned adapter/schema changes only when implemented, but it must not silently upgrade or patch a customer's SQL Server installation. Similarly, any third-party service not installed/managed by Euryphos remains customer-controlled unless an explicit supported management integration is developed.

### Invocation, lifetime and security

- Initial Setup is launched by the installer or explicitly by a host administrator. For an existing Master, an authorized Maintenance administrator issues a short-lived Setup handoff code under **Deployment**; the operator starts Setup on the workstation and redeems the code after verifying the SSH host key.
- The handoff is a scoped pairing mechanism, not remote workstation process launch. Maintenance remains the persistent service; Setup is not a permanent daemon.
- Setup listener should default to loopback-only (proposed 127.0.0.1:8090) and be accessed through the local console or SSH port forwarding. Do not expose an unauthenticated setup listener to the public internet.
- Require host-level authorization for operations that replace binaries, change service topology, modify trust roots, or alter persistent storage. A Main Server session alone must not grant arbitrary operating-system command execution.
- The browser-facing Setup process must not run as root. Use a narrowly scoped privileged helper/installer executor with a strict operation allowlist; validate operation schemas, component IDs, file paths, service names, certificate roles and requested target versions. Never provide arbitrary shell execution.
- Stop and disable the temporary listener after the lifecycle operation succeeds, fails safely or is cancelled. Preserve an auditable operation record in Main Server maintenance history.
- For interrupted/retried operations, persist a durable lifecycle state/journal so the operator can see which steps completed and safely resume or roll back; do not blindly repeat non-idempotent schema migrations or node enrollment.

### Main Server → Maintenance — always running

Ongoing server-side administration belongs in a persistent **Server → Maintenance** area served by the Main Server. It remains available after installation and does not require Setup for routine tasks.

Include:
- **Certificates:** inventory and inspect certificate role, issuer, fingerprint, SAN/EKU, expiry and trust status; upload/replace certificates and chains; generate renewal CSRs; initiate renewal/rotation; validate changes; stage files atomically; reload only the affected service; verify connectivity; and roll back if checks fail. Never display or export private keys. Routine leaf renewal/replacement belongs here; changes to deployment trust architecture or CA roots may trigger a Setup lifecycle workflow.
- **Administrator accounts:** create/disable ongoing administrator and enrollment-only accounts, manage roles and permissions, and reset administrator passwords. First-primary-admin bootstrap creation is handled by Setup only during new installation.
- **Password recovery:** provide authenticated admin-driven resets when an authorized administrator is available. Retain a host-administrator/root break-glass recovery method if the Main Server UI cannot be authenticated or reached. A forgotten password must not require reinstalling or changing the deployment.
- **Server services:** view component health and approved start/stop/restart/reload controls for Euryphos-managed services, with confirmations and audit records.
- **Database operations:** connectivity/health, backups, restore, retention, integrity checks, optimize/checkpoint, maintenance status and safe storage management.
- **Server configuration:** ordinary application-level settings, operational limits and status. Bootstrap connection secrets and private key material remain in protected host configuration/secret storage, not ordinary application settings.
- **Deployment operations:** display the current deployment manifest, nodes, component versions and compatibility/health status. Provide explicit launch actions for Setup when reinstall, repair, expansion, topology changes or coordinated upgrades are needed.
- **Audit:** log administrator account changes, password resets, certificate operations, configuration changes, service operations, backup/restore and lifecycle orchestration.

This is server-management functionality, not device management. It belongs in the persistent Main Server UI under a dedicated Server → Maintenance/Deployment navigation group, separate from Devices, Groups and Jobs.

### Main Console — fleet operations only

The normal fleet area remains responsible for:
- Device inventory, discovery, identity and lifecycle.
- Device groups, targeting, policies and configuration assignment.
- Fleet jobs, approvals, command dispatch, execution results and verification.
- Endpoint heartbeat, online/offline status and performance telemetry.
- Fleet and device audit/reporting.

Do not put server service controls, database maintenance or administrator password reset forms on Devices, Groups or Jobs pages. The fleet UI and Server → Maintenance area may share the authenticated Main Server application, but must use explicit authorization checks and distinct routes/pages.

### Certificate and service-trust workflows

During initial installation or a deployment-level trust change in Setup, the operator chooses either customer-provided PKI or a generated Euryphos internal service CA.

**Import customer PKI:**
- Import the CA/public certificate chain and the role certificate chain.
- Prefer generating each service private key on its destination host and creating a CSR there. Submit the CSR for signing and import the signed leaf certificate plus issuer chain.
- Support PEM certificate/chain and private-key handling as the first format. Additional formats can be added only with secure passphrase handling.
- If an existing private key must be imported, accept it only through a protected upload path, never echo/log/display key bytes, write it with strict ownership/modes, and clear temporary buffers/files. Do not distribute a customer CA private key to service nodes.

**Generate internal Euryphos service CA:**
- Use an offline root CA plus a distinct online issuing intermediate. Create and retain the root private key on an administrator-controlled offline workstation or HSM-backed trust authority; install only the root public certificate on the Master.
- Generate the intermediate private key on the Master and protect it root-only for use by a fixed-purpose host signer; the Main Server process cannot read it.
- Generate each service's private key locally and issue a unique leaf certificate with role-specific EKU, DNS/IP SANs and the deployment/node-bound URI SAN where required.
- Distribute only the CA public certificate and each service's own leaf certificate.
- Never share one leaf certificate/private key between Master, NATS or other services.
- Show root/intermediate and leaf fingerprints, issuers, SANs, EKUs and expiration in the Setup review summary. Warn that every participant must trust the public CA chain; the root private key remains offline.
- Establish expiry monitoring, renewal, rotation, revocation and audit as persistent Server → Maintenance functions.

Separate certificate purposes:
- Public/browser HTTPS certificate.
- Internal service CA and service-role certificates (Master↔NATS, NATS cluster, external database server trust).
- Agent/device identity CA and per-device certificates.
- Server public data-encryption certificate used to wrap agent telemetry file keys.

Master↔NATS connections require mTLS plus NATS authentication and subject-level authorization. NATS cluster routes require their own mTLS configuration. Master↔SQL Server uses TLS with server certificate/hostname validation and separate least-privilege DB authentication; do not assume the normal SQL Server TDS client-authentication model is identical to NATS mTLS. Never bypass certificate verification or trust arbitrary self-signed peers. A certificate issued by the internal CA must not imply unrestricted message permissions.

Initial certificate generation/import and trust topology changes belong in Setup. Routine leaf certificate expiry monitoring and renewal/replacement belong in Server → Maintenance. A CA replacement or trust-root topology migration may require launching a reviewed Setup lifecycle operation.

### Admin bootstrap and account lifecycle

- Workstation Setup creates the first primary administrator only during a new installation, after the Master passes its health check and the users table is empty.
- Bootstrap creation closes permanently after the first successful primary-admin creation. The Main Server has no hosted `/setup` page; its bootstrap API rejects non-loopback callers.
- Setup is not used for routine administrator creation, role changes, enablement or password resets.
- Maintenance → Accounts now exposes authenticated account creation, administrator/enroller role changes, enable/disable and administrator-driven password reset. Maintenance also exposes a self-service password-change screen for a signed-in administrator.
- The primary administrator cannot be disabled or demoted. Active administrator safeguards remain in force. Role/password/disable mutations revoke target sessions, and account creation/role/enable/disable/reset events are audited. Self-service password change requires the current password and a new password of at least 15 characters; it updates the Argon2id verifier, revokes every active session, clears the current browser cookies and writes a success audit event. Incorrect current-password attempts are audited; password-change requests require the signed-in session and CSRF proof.
- The host-root break-glass password-reset path is the installer `reset-password` action, which invokes the server's `reset-primary-password` CLI. It is the supported browser-independent recovery path; it does not stop/restart the server or remove customer data.
- Authenticated self-service password change is implemented at `POST /api/v1/auth/password` and in Maintenance → Change my password. There is no email/SMS/identity-provider reset channel; the login page directs a locked-out primary administrator to the host-root installer `reset-password` action. Do not expose an unauthenticated web reset endpoint.
- Reinstall/upgrade/expansion must preserve existing administrator accounts and credentials unless the operator explicitly selects a separately reviewed destructive reset. Setup must not silently create a second primary administrator.

### Typical Setup lifecycle flow

1. Host administrator invokes Setup from the installer or Server → Maintenance.
2. Setup reads the current deployment manifest and identifies current versions, roles, nodes, endpoints, certificate trust and health.
3. Operator selects the task: install, reinstall/repair, expand, remove/replace a node, reconfigure, upgrade one component, or coordinated upgrade.
4. Setup validates platform support, compatibility, resources, network paths, certificates, database capabilities and prerequisites.
5. Setup presents exact changes, dependencies, backup plan, outage/reconnect impact, rollback limits and unsupported selections.
6. Operator approves the operation; Setup snapshots relevant configuration/state and verifies required backups.
7. Setup stages and applies changes in a controlled order, verifying each stage before proceeding.
8. Setup performs cross-component health/TLS/connectivity/version checks. On failure it stops rollout and executes the defined rollback/recovery plan.
9. Setup writes the final deployment manifest and operation audit, then closes its temporary listener.
10. Main Server → Maintenance displays the updated deployment status and component versions.

### Current implementation status and migration constraints

- The Main Server now has a distinct Maintenance navigation area and landing page. Account administration and the audit-log link are separated from fleet navigation.
- Maintenance → Accounts supports account listing/creation, administrator/enroller role change, enable/disable and admin-driven password reset. Primary-account and active-admin safeguards, session revocation and audit writes are enforced server-side.
- The workstation-driven Setup UI remains an on-demand local application. Its existing-deployment single-node Euryphos application-update workflow and durable journal are implemented. Main Server → Maintenance now issues a five-minute single-use handoff code; the operator starts Setup locally, connects to the Master over host-key-verified SSH, then redeems the code through an SSH direct-tcpip connection to the Master API loopback listener. The handoff is audited and binds the deployment/Master identity. The server does not start a workstation process.
- The root/installer `reset-password` action is the break-glass route for a forgotten primary password or unavailable browser session, and its command is shown on the login page. Self-service password change and administrator-driven resets are implemented for authenticated accounts.
- The Maintenance area now includes SQLite database status, integrity/foreign-key checks, optimize/passive checkpoint, verified manual backups, host-side restore, validated operational settings, a read-only deployment manifest view, filtered Maintenance audit and read-only leaf-certificate and CA trust-hierarchy inventories (merged PRs #9 and #10). Certificate issuance/renewal/replacement/rotation/revocation, CA root/intermediate lifecycle and privileged systemd controls remain outstanding. The secure Maintenance-to-Setup one-time workstation handoff is implemented; automatic process launch on the workstation is intentionally not provided.
- Existing first-admin and password recovery mechanisms must not be removed until replacements are tested and an upgrade-safe transition is available. Prevent administrator lockout.
- Do not leave the workstation Setup process/listener running after a lifecycle operation completes. A subsequent operation requires explicit authorized invocation.
- NATS connection tier and external database support remain unimplemented; Setup must not offer a role or engine as operational until its corresponding runtime integration is implemented and qualified.


---

## 21. Documentation authority and consolidated implementation backlog

The repository documentation has three distinct jobs:

- `README.md`: short public-facing overview, product boundaries, architecture direction and current limitations.
- `docs/PROJECT_HANDOFF.md`: canonical detailed continuation context, source map, architecture decisions, API behavior, current implementation facts and engineering constraints.
- `docs/IMPLEMENTATION_BACKLOG.md`: consolidated outstanding implementation inventory, dependency-oriented sequencing and acceptance criteria. This is not yet the owner's final phased implementation plan.

### Final product boundary: Setup, Maintenance and Main Console

These responsibilities are intentionally separate and this section supersedes any earlier wording in this handoff that conflates them:

1. **Setup — deployment lifecycle, invoked on demand.** Initial install, reinstall/repair, expansion, component placement, topology and deployment configuration changes, trust topology changes, and coordinated upgrades of Euryphos-managed server components. It performs a selected lifecycle operation and exits. It is not a permanent daemon or day-to-day maintenance UI.
2. **Main Server → Maintenance — persistent server operations.** Always available as part of the running Main Server. It handles ongoing server administrator account creation/disablement/role changes, password resets and recovery, certificate inventory and routine leaf renewal/replacement, service health and approved controls, database maintenance/backup/restore, operational settings, audit, deployment status and issuance of an explicit local Setup handoff code. The operator starts Setup on the workstation; the Master does not launch it remotely. Retain a host-administrator break-glass recovery path.
3. **Main Console — fleet operations.** Endpoint inventory, discovery, groups, policies, jobs, device status, performance and fleet reporting. Do not put server administration or server service/database controls in endpoint workflows.

The first primary administrator is created only during initial Setup, after deployment configuration is validated and only while no primary administrator exists. Bootstrap closes after success. Ongoing account administration and password reset/recovery belong in Main Server → Maintenance, not Setup and not fleet pages. Aggregate expiry/trust attention counts from P1.6.4d are implemented in merged PR #11. Proactive email/SMS/webhook notifications and approval-bound renewal/replacement operations remain outstanding. Existing routes and CLI recovery must remain until their replacements have passed fresh-install, upgrade and recovery tests.

### Setup lifecycle scope

Setup is a temporary workflow started by the initial installer or explicitly by an authorized host operator. For an existing Master, Main Server → Maintenance issues a one-time handoff code that pairs a locally started Setup session to that deployment over verified SSH. Setup must support the following as their underlying component integrations become available:

- Basic all-in-one and supported Custom role placement; colocating roles remains valid.
- Initial install, reinstall, repair and replacement of Euryphos-managed components.
- Adding/removing nodes and expanding supported Master/NATS deployments.
- Changing endpoints, role placement, listeners, ports, data paths and deployment trust.
- Coordinated upgrade of Euryphos-managed Master, NATS integration/broker, API/web assets and Euryphos-owned schema/adapter components.
- Compatibility and resource checks, pre-change snapshots/backups, review/approval, staged operations, health checks, durable progress and rollback/recovery.
- Customer PKI import or Euryphos private service CA generation, initial role certificate provisioning and trust topology changes.

A feature/topology must not be selectable until its component runtime, installer, health check, upgrade/rollback contract and tests exist. Remote hosts are separately provisioned through an explicit host-local role installer or approved workflow; Setup must not silently SSH into them or copy private keys. Customer-managed database engine upgrades remain the customer's responsibility.

### Implementation backlog is authoritative for remaining work

See [IMPLEMENTATION_BACKLOG.md](IMPLEMENTATION_BACKLOG.md). It consolidates the outstanding work across:
- Lifecycle contracts, deployment manifest, privilege boundaries and Setup invocation.
- Setup UI and initial administrator bootstrap.
- Persistent Main Server Maintenance and safe transition of existing account/recovery functions.
- PKI, certificate upload/generation, service identity, TLS/mTLS and renewal.
- NATS runtime and agent persistent connectivity.
- SQLite maintenance, retention/archive and backup/restore.
- External SQL Server backend, distributed Master/HA and cluster operations.
- Agent durable local state, endpoint identity, least privilege and platform installers.
- Job safety, patch/software/configuration management and telemetry/performance UI.
- RBAC/MFA/SSO, security review, scale, failover and disaster-recovery qualification.

The suggested sequence in the backlog is dependency-oriented only. The project owner will later create a concrete phase plan with scope, testable deliverables and acceptance gates. Keep each implementation increment small enough to build, test and review independently.

### Milestone-based development and continuation rules

The default work unit for Euryphos is a complete milestone, not a single small task.

- Read this handoff and `docs/IMPLEMENTATION_BACKLOG.md` before starting a milestone. Select the next dependency-ready scope and record its objective, included work, exclusions, dependencies, acceptance criteria, validation matrix and external prerequisites in the backlog.
- Batch related code, tests, CI guards, installer/package changes and documentation into one milestone branch and normally one consolidated pull request. Split work only for a real dependency, safety, ownership or reviewability reason.
- Continue automatically through routine subtasks within that approved scope. Do not ask the owner to approve every file, test or minor implementation decision. Pause for material product-direction choices, credentials/access, live/destructive authorization, unresolved safety ambiguity or an external prerequisite.
- Run focused checks while implementing and the full required CI once against the final PR head. Avoid repeated full CI cycles for isolated edits unless required by a failed check or repository policy.
- At milestone completion, update README (short summary), implementation backlog (status and next scope) and this handoff (technical detail, exact commits/CI evidence and continuation instructions) together.
- Maintain separate evidence states: planned, implemented, unit/integration tests passed, GitHub CI passed, disposable-target qualified, and production-ready. CI is not real-host qualification; do not promote one state into another.
- Prefer one milestone PR with several coherent commits over a stream of tiny PRs. Preserve traceability and rollback; never combine unrelated features merely to reduce PR count.
- Continue to the next unambiguous milestone after closing the current one. Do not wait for another prompt between ordinary milestones unless the next scope requires an owner decision or external access.
- Throughput does not override project constraints: Go-first implementation, SQLite, Debian 13 Proxmox CT as the initial server target, no Docker Compose requirement, no host OS/package upgrades, least privilege, explicit approvals, data preservation and fail-closed recovery.

P1.6.4.5 is implemented and merged in [PR #27](https://github.com/gitarman94/Euryphos/pull/27), commit `9e0b2a93dd34e42efdd9fce3553531427e3900aa`; CI run [#46767560420](https://github.com/gitarman94/Euryphos/actions/runs/46767560420) passed. It adds bounded CRL generation signed by the online issuing intermediate and explicit leaf revocation checks against a supplied current CRL. It does not change existing runtime certificate validation.

P1.6.4.6 implementation in [PR #30](https://github.com/gitarman94/Euryphos/pull/30) adds `internal/pki/protected_crl_linux.go` with a fixed `/etc/euryphos/pki/trust/intermediate.crl.pem` path, strict root ownership/mode validation, bounded no-follow reads, same-directory atomic inode replacement, file and directory fsync, issuer/signature/freshness validation, and monotonic CRL numbers. The root-only `euryphos-pki` operations `ensure-crl`, `inspect-crl`, and `revoke-certificates` create an initial empty CRL, return public metadata, append serials without removing existing revocations, and refresh an expired but signature-valid CRL with a higher number while preserving every revoked entry. Runtime validation remains strict-current; the separate update inspector is only for controlled recovery and never accepts stale identities. `internal/pki/revocation_identity.go` adds `ValidateIdentityCertificateWithCRL`. `configure-nats` and `activate-master-nats` now require a current CRL and reject revoked server or client identities. The Setup SSH helper allowlist includes only these named operations. A missing CRL deliberately blocks NATS configuration/activation; initialize one after CA installation before using those flows. No browser/customer-PKI runtime behavior is changed in PR #30. PR #31 extends `GET /api/v1/maintenance/certificates` with `crl_status` and renders an Internal CA revocation list panel under Main Server → Maintenance → Certificates. Public fields include current/stale/not-initialized/invalid/unavailable status, issuer subject, CRL number, thisUpdate, nextUpdate and revoked count. The API does not return CRL bytes, private keys or sensitive filesystem paths. Tests cover missing CRL, current CRL, corrupt CRL, missing issuer and private-key non-disclosure. Both PRs passed full CI: [#46769305930](https://github.com/gitarman94/Euryphos/actions/runs/46769305930) and [#46769782798](https://github.com/gitarman94/Euryphos/actions/runs/46769782798). P1.6.4.6 browser HTTPS enforcement merged in PR #32 at `505ecb6fab494723ca10d5acee22d3259370526c`; full CI passed in [run #46771105052](https://github.com/gitarman94/Euryphos/actions/runs/46771105052). Issue [#28](https://github.com/gitarman94/Euryphos/issues/28) is closed for code completion; the separate disposable Debian 13/systemd qualification is still open. PR #32 adds and merges browser HTTPS startup enforcement in `cmd/euryphos-server/tls_runtime_linux.go`. After the existing explicit certificate/key/trust/SAN validation succeeds, the loader checks whether the browser leaf issuer is the reserved Euryphos intermediate identity and whether the direct issuer certificate exactly matches the installed intermediate. If it does, a current signature-valid CRL is mandatory and `ValidateIdentityCertificateWithCRL` rejects revoked leaves. Missing issuer chain, missing CRL, stale CRL, invalid signature or revoked leaf fails startup. A customer-PKI chain with a different direct issuer remains on the existing explicit trust/identity path; matching subject text alone is not enough to classify it as Euryphos-issued. Tests cover missing/current/revoked/stale CRLs and customer-PKI compatibility. No arbitrary network CRL fetching or OCSP is added. Disposable Debian 13/systemd qualification remains outstanding. P1.6.4.4g's actual systemd/broker/restart/SSH/reboot failure matrix still requires a disposable Debian 13/systemd target and remains unqualified until run there.

### Documentation and implementation discipline

- Keep this handoff synchronized with actual code, CI and deployment behavior.
- Do not describe planned Setup, Maintenance, PKI, NATS, SQL Server, retention, telemetry or agent functionality as implemented.
- Do not remove transitional administrator bootstrap or password-reset routes until their replacement and upgrade path are tested.
- The Euryphos product is intended to be 100% free. Optional infrastructure/database software may be separately licensed by its vendor/customer; do not introduce Euryphos per-device, per-server, per-connection or feature licensing fees.
- Use the backlog as the source for future phase planning rather than creating another overlapping roadmap document.


---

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

It binds to `127.0.0.1:0`, prints the random local URL, and opens the default browser. Use `--no-browser` to suppress automatic browser launch. The app only accepts loopback peers and requires a random per-run header token for its local API. It does not listen on a network interface and does not require the remote server to host a GUI.

### Initial remote connection

- Operator enters target hostname/IP, SSH port, SSH username and one of password, workstation private-key file or SSH agent authentication.
- SSH usernames accept UPN/down-level AD-style forms such as `user@domain` and `DOMAIN\\user` when the remote sshd/PAM policy is configured to authenticate them.
- GSSAPI/Kerberos and Microsoft Entra/Azure-specific SSH authentication are not integrated in this first build. Do not claim federation support based only on accepting a domain-qualified username.
- On unknown host key, Setup displays its SHA-256 fingerprint and requires the operator to verify it via the remote console or another trusted channel before trusting it. Accepted key is added to the workstation's `~/.ssh/known_hosts`; changed/mismatched existing keys fail closed.
- Inspects `/etc/os-release`, architecture, systemd, apt and root privilege. Current supported target is Debian 13, and the account must be root or have non-interactive sudo to root.
- Measures CPU using the visible cgroup quota where available, memory using the cgroup limit where exposed (otherwise labels it as visible system memory), and total/free capacity on the `/var/lib` filesystem. It surfaces the same CPU, RAM and disk baselines used by the installer; undersized resources warn but do not automatically block a small test deployment.
- Checks TCP 80 (Agent/API) and TCP 8080 (web UI) from the target's listening sockets. Either occupied port blocks Setup before install mutation.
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

The UI currently offers an executable Basic profile only: **Master + embedded SQLite on the connected Debian 13 host**. The Custom selector is disabled, not merely blocked at the final install button, because NATS, remote SQL Server, multiple Master and multi-node installer/rollback paths do not exist yet. Do not describe NATS as installed by Basic.

After the operator approves the reviewed plan, the workstation controller:
1. Transfers the exact installer bytes held by the plan over the authenticated SSH session to a uniquely scoped temporary file.
2. Runs those bytes on the target with `EURYPHOS_SOURCE_BUILD=1` and the reviewed `EURYPHOS_SOURCE_SHA`, as root or with `sudo -n`.
3. Collects remote output and checks `http://127.0.0.1:80/api/health` from the target over SSH after install.
4. Uses the installer's existing local manifest creation path. Master manifest default remains `/var/lib/euryphos/deployment/manifest.json`.

The local controller requires workstation and remote host connectivity to GitHub and Debian package repositories for this source-build workflow. A packaged signed workstation binary and offline artifact bundle are future release work.

### First primary administrator creation

The Main Server-hosted `GET /setup` page and `/assets/setup.js` route have been removed. After the Master health check succeeds, the workstation Setup UI asks for the first primary administrator and posts the JSON request through SSH to the Master localhost endpoint `http://127.0.0.1:80/api/v1/auth/setup`. The request body is streamed to remote `curl` stdin; the password is not placed in the shell command, persisted in the manifest or stored in remote config.

The server-side `POST /api/v1/auth/setup` endpoint now rejects non-loopback source addresses. It still checks that no administrator exists and uses the existing password validation/hash/audit behavior. Login UI for an uninitialized server explains that initial Setup must be run from the workstation.

Ongoing account creation, role/enablement changes and administrator-driven password resets are provided under Main Server → Maintenance → Accounts. The login page directs a locked-out primary administrator to the root installer `reset-password` path; signed-in administrators can change their own passwords in Maintenance. Database maintenance/backup/restore, validated operational settings, read-only deployment status and Maintenance audit filtering are available for the current SQLite Master. Do not confuse first-admin bootstrap with ongoing account administration.

### TLS/certificates and limitations

- No HTTPS Master URL is needed to bootstrap a blank target. SSH encrypts the workstation-to-host connection before Euryphos is present.
- The Main Server now has an opt-in HTTPS listener for the browser console and same-origin browser API. It consumes the provisioned Master browser certificate from protected storage; HTTPS is disabled by default and does not secure the legacy agent/Setup HTTP API.
- Customer certificate import and Euryphos two-tier CA provisioning for the Master browser identity, plus typed internal-service CSR/import/issuance workflows, are implemented. Certificate inventory/expiry monitoring in Maintenance, leaf replacement/rotation/revocation, endpoint mTLS, internal-service/NATS mTLS and agent secure enrollment remain unimplemented.
- Custom topology layout, node addition/removal, remote SQL Server, NATS, multi-Master, Windows remoting and coordinated multi-node upgrades remain unimplemented. The private persistent Setup operation journal is implemented (schema v4); distributed operation records and execution remain gated by later P2/P3 prerequisites.
- Existing-cluster Setup now supports the bounded single-node Debian 13 + embedded SQLite upgrade lifecycle through a separate approved workflow; it still refuses to route an existing deployment through the clean-install path. Unsupported repair, arbitrary reconfiguration, component placement, node/topology changes and multi-node actions remain blocked.
- `scripts/cluster-update.sh` is an interim CLI helper for an already-running single Master. It retrieves the manifest using the Master HTTPS API, so it requires a valid, workstation-trusted HTTPS certificate. It is not the clean-install bootstrap path, and it is not a multi-node updater.

### Current validation and remaining P1.5 gates

The Basic single-node P1.2 installation path remains implemented: measured CPU/RAM/disk, required-port and GitHub facts; isolated APT repository preflight; SHA-256-bound plan/review; one-time approval; execution of the pinned installer bytes; health verification; and first-primary-admin bootstrap. The existing-deployment P1.5 path now adds the saved-review/typed-approval workflow, signed release verification, protected staging, inactive publication, final recovery snapshot/off-host verification, one-shot activation, compensating rollback, terminal receipt journaling, read-only interruption inspection and typed journal-only reconciliation.

Full CI for the activation/reconciliation implementation passed at commit `8ebf2f4362d0a4d48d42008d4cf65e4590cd3a77` ([run 46550629857](https://github.com/gitarman94/Euryphos/actions/runs/46550629857)). It runs `go test ./...`, `go vet ./...`, embedded Bash syntax and approval-order guards, Linux release packaging/provenance checks, server/Setup builds and Windows/macOS Setup cross-compilation.

Remaining gates:
1. **Real signed release:** no production Euryphos tag or GitHub Release exists. Create one only after explicit owner approval, then verify both architecture assets, `SHA256SUMS` and SLSA attestations.
2. **Real Debian 13 qualification:** run on disposable amd64 and arm64 systemd/SQLite hosts. Inject stop/start, link switch, unit replacement, daemon-reload, API/UI health, database restore, SSH loss, Setup termination and disk-full failures. Verify exact original service state and data recovery. CI tests do not replace this drill.
3. **Maintenance-to-Setup pairing:** implemented as a five-minute single-use code, hash-only SQLite storage, loopback-only redemption via the verified SSH channel, deployment identity matching and audit. The operator starts Setup locally; remote arbitrary process execution and reusable credentials remain prohibited.
4. **P1.5.5 multi-node lifecycle:** keep Custom/multi-node, node addition/removal, distributed upgrades, multi-Master, NATS and external SQL Server disabled until P2/P3 service identity/internal mTLS, messaging, database abstraction, component installers, remote authorization, dependency ordering, health and rollback contracts are implemented and qualified.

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

Dependency-gated items are still open: certificate issuance/renewal/replacement/rotation/revocation, CA root/intermediate rotation and recovery, agent/service mTLS, NATS runtime and privileged systemd start/stop/restart (requires a constrained host helper and service allowlist), and unsupported repair/reinstall/reconfigure, node and multi-node lifecycle actions. Read-only leaf and CA hierarchy inventories are implemented in merged PRs #9 and #10. The single-node Euryphos application-update transaction and one-time Maintenance-to-Setup handoff are implemented. Scheduled maintenance/retention/archive belongs to P4. The absence of email/SMS reset remains deliberate: the login page explains the host-root installer reset; no unauthenticated reset endpoint is exposed.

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

When SSH preflight detects an existing Euryphos installation, Setup offers **Inspect existing deployment**. It reads only the fixed path `/var/lib/euryphos/deployment/manifest.json` through the already verified SSH connection; the path and command are constants, not user-controlled shell input. This does not use the Master HTTPS endpoint and does not modify the remote host.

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
- the local Master health endpoint at `http://127.0.0.1:80/api/health`;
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
- The redemption endpoint refuses non-loopback peers. Workstation Setup uses the already-verified SSH connection's direct-tcpip channel to request the Master API at 127.0.0.1:80; it does not make a public API call or execute a remote shell command for the handoff.
- Redemption is atomic, single-use and audited. Setup first reads the deployment manifest over the same SSH connection, then checks that the redeemed deployment and Master node IDs match. Setup retains only paired deployment metadata and the SSH fingerprint; it never stores the handoff code.
- The operator starts Setup locally. The Main Server does not remotely launch a workstation process, browser-to-local arbitrary process execution is not exposed, and no SSH password/private key is carried in the handoff.
- Tests cover hash-only persistence, public/LAN rejection, expiry, replay rejection, audit records and local code-format validation.

### Remaining P1.5 work

The source implementation is in place for the supported single-node activation and reconciliation path, but P1.5 is **not production-qualified or fully closed**:

- **Product update/recovery drill:** no disposable Debian 13 systemd/SQLite target has completed an end-to-end Euryphos application update with destructive failure injection. Test service stop/start, release link, systemd unit/daemon reload, API/UI health, SQLite integrity/restore, SSH loss, Setup termination, disk-full and restart inspection/reconciliation. Verify exact Euryphos database/binary recovery and original service state. Do not update Debian or host packages in this drill.
- **Published Euryphos artifact check (later release task, not a coding gate):** the release workflow packages the Euryphos application, `SHA256SUMS` and provenance attestations. No public version has been published yet. Test the installer against a published Euryphos build when the product is ready for a normal release; this is not an operating-system update.
- **P2 service identity and TLS:** implement certificate lifecycle, HTTPS and verified internal service trust; leave TLS/mTLS-dependent topology unavailable until runtime and rollback checks pass.
- **P1.5.5 multi-node lifecycle:** node add/remove, distributed upgrades, Custom topology, multi-Master, NATS and external SQL Server remain disabled until P2/P3 service trust/internal mTLS, messaging, external database, component installer, remote authorization, dependency ordering, health and rollback prerequisites are delivered and qualified.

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
- Server HTTPS is enabled with `EURYPHOS_HTTPS_ENABLED=true`; the browser TLS listener serves both console and `/api/` routes using the Master browser HTTPS identity. The separate compatibility API listener defaults to `:80` and remains plaintext for legacy agent/Setup traffic. Keep it restricted to trusted networks until migration. Agent device certificates are now supported for API authentication when `agent_api_url` is configured; those requests omit bearer credentials and fail closed. The default remains on the legacy bearer path until the dedicated listener is explicitly configured after end-to-end qualification.
- The Linux agent service currently runs as root. Windows service installation/lifecycle is missing; macOS is future work. Encrypted agent segment storage, telemetry, NATS persistent agent transport, patch/software/configuration executors and signed self-update remain outstanding.
- Server platform work remains CI-validated but not target-certified. No published product release, real Linux/Windows server-agent vertical-slice qualification, RHEL-family runtime qualification, representative scale/HA test or disaster-recovery drill has passed.

Next: complete P5.1.3c3 disposable Debian 13 server-agent qualification. Verify valid mTLS succeeds; bearer-only, missing, wrong-device, pending, merged, expired and CRL-revoked identities fail; browser HTTPS and Setup remain unaffected. Do not enable the listener for a live fleet until this gate passes. Then implement Agent-side P5.1.3d1 renewal staging, P5.1.3d2 proof-of-possession activation, and P5.1.3d3 old-certificate revocation/CRL publication and recovery. Agent NATS/WSS transport is not an approved follow-on milestone. Do not begin it after these gates unless the owner separately approves it; direct HTTPS machine API communication is the confirmed direction.


## 1. Mission and product direction

Euryphos is an enterprise systems-management platform. It is intended to give authorized operators a detailed, searchable, current view of an organization's managed computers and servers, and to let them perform controlled changes across one device, selected devices, groups, or the wider fleet.

It is not just a patch dashboard or a remote shell. Its long-term responsibilities are:

- Inventory and visibility: hardware, operating system, software, services, network, configuration, security posture, certificates, sessions, and operational health.
- Fleet search: find devices using normalized hardware, OS, software/version, service, directory, configuration, patch, and security facts.
- Fleet operations: create authorized jobs against one endpoint, a static group, a dynamic group, or all eligible endpoints.
- Patch and software lifecycle: discover, approve, stage, deploy, verify, report, and where supported roll back updates and approved software.
- Configuration management: assign versioned desired-state policies, detect drift, remediate, and verify.
- Operational evidence: record who requested an action, which targets were resolved, when each endpoint received and executed it, the outcome, and verification evidence.

The governing product loop is:

**Discover → Normalize → Search → Target → Approve → Dispatch → Execute → Verify → Audit → Report**

A command being accepted, queued, dispatched, received, started, completed, and verified are different states. The UI must not claim success merely because a request was queued or a process returned exit code zero. Remote execution cannot be guaranteed to finish in milliseconds; the goal is immediate server acknowledgement, low-latency dispatch to connected clients, durable delivery to offline clients, and truthful per-device results.

### Product principles

1. Fleet-first: capabilities must work on one endpoint and scale to groups and the estate.
2. Inventory before automation: management decisions use timestamped and queryable facts.
3. Secure by default: administrator, device, command, package, and update identities are authenticated and authorized.
4. Safe operations: large changes require target previews, approval/maintenance controls, concurrency limits, and recovery policies.
5. Honest status: never invent, fabricate, or silently treat missing/stale/unsupported data as current.
6. Resilience: endpoints disconnect, machines sleep, server processes restart, and partial failures are expected.
7. Cross-platform consistency: expose common management concepts while using native platform mechanisms.
8. No unrestricted shell executor by default. Use typed actions with validation, authorization, audit, timeouts, and bounded output.

## 2. Non-negotiable project decisions

These decisions come from the project owner and must not be silently changed:

- **Implementation language:** Go. Do not introduce Python or Rust dependencies, helper services, installer runtimes, or build requirements.
- **Database:** Embedded SQLite is the default all-in-one option, using the pure-Go `modernc.org/sqlite` driver. Large deployments must be able to use a customer-provided network database engine on a separate host. Microsoft SQL Server is the leading external-backend candidate, subject to an explicit implementation decision and customer-provided installation/licensing. Do not treat SQLite as a network database or place its WAL file on a shared network filesystem. Do not reintroduce PostgreSQL or MariaDB without explicit approval.
- **Repository split:** server and endpoint agent remain separate repositories. The server repository must not contain the agent source or binary; the agent repository must not contain the server, admin UI, migrations, or a SQLite runtime.
- **Server deployment targets:** Debian 13 Proxmox LXC is the first implemented deployment target. The intended Linux server support matrix also includes RHEL 9/10 and compatible Rocky Linux/AlmaLinux systems through separate native deployment adapters. The current installer and Setup preflight are Debian-specific; do not claim Red Hat compatibility until its DNF/RPM/SELinux path is implemented and qualified.
- **Endpoint targets:** Linux distributions in the Arch, Debian, and Fedora families, Windows client/server, and a native macOS client in a later phase.
- **Keep the project compact:** avoid unnecessary files, duplicate documentation, speculative abstractions, and unrelated refactors. Add a new source file only when it creates a useful platform or responsibility boundary.
- **Performance matters:** bound request sizes, work concurrency, memory, database connections, inventory collection, and UI result sets. Do not load the whole fleet or repository into memory/context.
- **Preserve data and identity:** database-generated internal device IDs and the agent-facing UUID must remain distinct. Duplicate merges must preserve history and old agent-token continuity.
- **GPS:** must stay disabled by default and be locally controlled. A server policy must never override a local disabled state. Timezone collection is separate from GPS.
- **Product cost:** Euryphos is intended to be 100% free. Do not introduce per-device, per-server, per-connection, feature, broker, or database licensing fees for Euryphos itself. Customer-provided infrastructure and optional third-party products may have their own costs and licenses. Preserve all third-party and existing source-license obligations; do not misrepresent the license of code whose provenance has not been audited.

## 3. Repository ownership and source map

### Server repository: this project

- `cmd/euryphos-server/main.go` — current Go HTTP API, SQLite migration/queries, device, group, job, audit, and authentication logic. It is currently a large consolidated entry point; do not split it into many packages without a clear testability or ownership benefit.
- `cmd/euryphos-server/certificate_identity.go` — platform-independent, purpose-bound X.509 chain, SAN, EKU, validity and private-key-strength validation used by the HTTPS runtime.
- `cmd/euryphos-server/tls_runtime.go`, `tls_runtime_linux.go`, and `tls_runtime_other.go` — opt-in browser HTTPS configuration, protected Master identity loading on Linux, TLS listener routing and explicit unsupported-platform behavior.
- `cmd/euryphos-server/tls_runtime_test.go` and `tls_runtime_linux_test.go` — certificate, trust, protected-store, routing, HSTS and custom-port regression tests.
- `cmd/euryphos-server/maintenance_certificates_linux.go` and `maintenance_certificates_other.go` — read-only protected-slot leaf and CA hierarchy inventory for Linux, plus an explicit unsupported-platform response.
- `cmd/euryphos-server/maintenance_certificates_linux_test.go` — protected-store fixtures, four typed leaf slots, trusted-root/online-intermediate chain validation, metadata non-disclosure, expiry and configured-name mismatch tests.
- `cmd/euryphos-server/ui.go` — Go-served browser console and UI assets; browser API calls retain the configured same-origin HTTPS port, and Maintenance includes a Certificates view.
- `cmd/euryphos-server/main_test.go` — SQLite-backed server integration and regression tests.
- SQLite schema creation and compatibility upgrades are defined in `migrate()` and its helpers in `cmd/euryphos-server/main.go`. This is the single canonical schema source; there is no separate SQL migration file.
- `scripts/install.sh` — root-run Linux server installer/updater. It now has APT dependency handling for Debian 13 and a DNF/baseline SELinux file-context path for RHEL/Rocky/AlmaLinux 9/10 (P1.7.2.1, merged PR #39). Red Hat-family runtime qualification and first tagged RPM release publication remain open. Dedicated SELinux process confinement is merged in PR #41; it has not yet been exercised on a live target. The shared installer preserves configuration, backs up SQLite, verifies listeners, and rolls back failed activation.
- `deploy/euryphos.service` — native systemd unit for the unprivileged `euryphos` account, with only `CAP_NET_BIND_SERVICE` granted so the API can bind TCP 80 and the optional browser HTTPS listener can bind TCP 443.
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

Duplicate detection creates candidates; it never merges automatically. Strong match: normalized SMBIOS UUID. Fallback: serial number + manufacturer + model. Reject placeholder values such as unknown/OEM defaults. An administrator reviews candidates and explicitly chooses the canonical record.

A merge transfers relevant history, normalized child rows, memberships, and job associations; fills missing canonical scalar facts where appropriate; leaves a merged alias; and preserves old agent-token continuity by routing authenticated alias requests to the approved canonical device. Any change to merge semantics requires regression tests.

### Groups

Static groups have explicit membership. Dynamic groups use a bounded allowlist of typed fields and operators such as `eq`, `ne`, `contains`, `starts_with`, and `ends_with`, with `all` or `any` match semantics. Compile rules to parameterized SQL, never concatenate user-supplied SQL. Directory facts are normalized across Windows AD and Linux SSSD/realmd where available.

### Communication topology

The current agent checks in over authenticated HTTP requests and polls jobs; it does not yet use a persistent bidirectional message channel or broker. The protocol is an early contract, not a stable public API. The browser console and its same-origin browser API can use the opt-in HTTPS listener backed by the protected Master browser identity. HTTPS remains disabled by default. The separate HTTP API on TCP 80 remains for current agents and workstation Setup compatibility; it is not secured by browser HTTPS and must be restricted to trusted networks. P1.6.1 supplies purpose-bound X.509 validation primitives, and P1.6.4a wires the browser-server purpose into the listener. Endpoint mTLS policy, secure enrollment/bootstrap, enterprise CA/proxy lifecycle, retry/backoff, version negotiation, token rotation and replay protection remain open. Agent NATS transport is a proposal only, not an approved requirement.

## P1.6.4.4f — explicit NATS service activation and recovery (merged PR #20)

Merged into `main` at `efadde74c93d07b6b1de233088b8066d96656155` ([PR #20](https://github.com/gitarman94/Euryphos/pull/20)). Setup exposes distinct protected configuration, fingerprint-confirmed activation and recovery actions. Activation revalidates the Master client and NATS server identities, trust roots, exact rendered configuration, pinned NATS binary and systemd unit. It accepts only the expected disabled/inactive origin state, writes a root:nats 0640 durable journal with fsync/no-replace publication, starts NATS, proves the Master mTLS authorized publish/subscribe health probe, enables only after success, verifies enabled/active state and then removes the journal. Failure stops/disables NATS; an incomplete rollback retains the journal and the systemd pre-start guard blocks unattended startup. Recovery validates the journal and restores disabled/stopped state before removing it.

GitHub Actions validation passed on [run #46762469194](https://github.com/gitarman94/Euryphos/actions/runs/46762469194), including Go tests/vet, pinned NATS integration, release packaging, server/PKI builds and Setup cross-compilation. This is CI evidence only; isolated Debian 13/systemd ownership, activation and interruption qualification remains outstanding.

**Boundary:** PR #20 does not change `/etc/euryphos/euryphos.env`, set `EURYPHOS_NATS_ENABLED`, or restart the Master. The long-running Master NATS client remains separately opt-in and disabled by default. No business messaging, cluster routes, endpoint mTLS or secure enrollment are implemented.

## P1.6.4.4g — Setup-controlled Master NATS client activation and recovery (merged PR #23)

Implement a separate, operator-approved transaction for enabling the already-built Master NATS client after the local NATS broker has been configured and activated. Do not couple this to broker activation or installer execution.

Required behavior:
- Require explicit confirmation bound to the exact Master client certificate fingerprint, NATS server fingerprint, deployment/node identity and verified SSH target.
- Revalidate both role-specific certificate/key pairs, EKUs, SANs, trust roots, protected config and broker enabled/active state immediately before mutation.
- Capture the exact prior `EURYPHOS_NATS_ENABLED` setting and Euryphos service active/enabled state. Persist a root-only, fsynced pending journal before changing the environment file or restarting the service.
- Change only the Euryphos product environment setting; do not run OS package upgrades, change Debian/RHEL configuration, or restart unrelated services.
- Restart `euryphos.service` only within the explicit transaction. Verify the service is active, its API health reports `messaging=nats-mtls`, and a fresh authorized probe succeeds against the confirmed broker identity.
- On failure, restore the exact prior environment and service state, then verify the prior health state. Retain the journal and block unattended startup if rollback is incomplete.
- Provide read-only inspect and explicit recovery through Setup over the existing verified SSH channel. Recovery must never replay an uncertain activation automatically.
- Test successful enablement, invalid/mismatched fingerprints, unavailable broker, failed mTLS/ACL probe, service restart failure, SSH interruption, process termination and reboot recovery. Preserve the disabled-by-default behavior.

Merged into `main` in [PR #23](https://github.com/gitarman94/Euryphos/pull/23) at `47b3be9d7ae5a7a5af47f094fc768830b97fcc3a`, implementing [issue #22](https://github.com/gitarman94/Euryphos/issues/22). GitHub Actions run [#46765330861](https://github.com/gitarman94/Euryphos/actions/runs/46765330861) passed the full Go validation workflow. The merged source adds:
- `cmd/euryphos-pki/master_nats_activation.go`: root-only helper commands `activate-master-nats`, `inspect-master-nats` and `recover-master-nats`. Activation validates the exact NATS server and Master client certificate/key/trust identities, compares both operator-confirmed SHA-256 fingerprints, revalidates the rendered broker configuration and active broker, journals the prior environment and systemd state, changes only `EURYPHOS_NATS_ENABLED`, restarts only `euryphos.service`, checks API health for `messaging=nats-mtls`, and runs a fresh authorized NATS probe. Failure restores the exact prior environment and verifies disabled health; an incomplete rollback retains the journal.
- `cmd/euryphos-setup/pki_workflow.go` and `main.go`: local-token-protected activation, read-only inspection and explicit recovery routes, using the existing verified SSH channel and strict helper-operation allowlist.
- `cmd/euryphos-setup/ui.html`: separate Master-client controls and exact server/client fingerprint confirmations. Certificate issue/import flows prefill the Master client fingerprint when the Master client leaf is handled.
- `deploy/euryphos.service`: root-only `ExecStartPre` recovery guard for a pending Master-client activation journal.

**Current limitations / review gates:** CI passed, but it does not prove systemd transaction behavior on a real host. The unit tests cover environment parsing/preservation, strict journal validation (including malformed prior state), dual-fingerprint request validation, oversized request rejection, health URL validation and Setup helper allowlisting; the complete transaction failure-injection matrix remains to be added. In particular, verify journal recovery across a real reboot and confirm the pre-start guard restores the environment before the server process receives its EnvironmentFile. A disposable Debian 13/systemd qualification target is mandatory. The helper requires the Euryphos service to be active before activation; it preserves whether the unit is enabled or disabled. No live target has been changed.

**Disposable systemd qualification harness:** `scripts/qualify-master-nats-systemd.sh` exercises the actual `recover-master-nats --pre-start` helper through a temporary systemd unit. It creates a controlled pending journal, starts an isolated oneshot unit with the same `EnvironmentFile`/pre-start ordering, asserts that the launched process receives the restored `EURYPHOS_NATS_ENABLED=false` value, compares the complete restored environment bytes, and verifies journal cleanup. It does not stop or restart `euryphos.service`. Run only on a disposable Debian 13/systemd CT with the Euryphos helper installed:

```sh
sudo bash scripts/qualify-master-nats-systemd.sh
```

The harness temporarily replaces `/etc/euryphos/euryphos.env` and creates the production pending-journal path; its exit trap restores the original environment file and removes its fixture/unit. Do not run it on a production server. CI checks its Bash syntax and safety assertions, but the actual systemd execution result must be recorded from the disposable target. This harness covers the pre-start/environment-load ordering only; it does not replace full broker activation, failure injection, or reboot qualification.

Out of scope: broadening the current health-probe-only NATS ACL, business producers/consumers, agent persistent connections, cluster routing, certificate rotation, host OS updates, or enabling NATS from the installer. Debian 13/systemd qualification is a separate required gate.

## P1.6.4.4e — Master NATS mTLS client and authorized probe (merged PR #19)

Merged in [PR #19](https://github.com/gitarman94/Euryphos/pull/19), commit `d2ef0f2ca298fd97477e713804056ccfe0e30b0a`. The Master uses pinned `nats.go v1.48.0`, TLS-only loopback endpoint, explicit trust and exact server-name validation, and a bounded random-nonce authorized publish/subscribe probe on `euryphos.v1.health.probe`. Server connection is disabled by default and only enabled with `EURYPHOS_NATS_ENABLED=true`. The pinned NATS Server 2.15.3 integration test validates positive mTLS/ACL behavior, denied unauthorized subjects and rejection without a client certificate. CI passed in [run #46760736986](https://github.com/gitarman94/Euryphos/actions/runs/46760736986).

## P1.6.4.4d — protected NATS configuration provisioning (merged PR #18)

Merged in [PR #18](https://github.com/gitarman94/Euryphos/pull/18), commit `1e580ba4f440cdca8abc7eefb6e947271c45152e`. The root-only `euryphos-pki configure-nats` helper validates both role-specific chains, key pairs, exact EKUs/SANs and trust roots; requires the NATS server leaf to contain exactly the loopback IP SAN `127.0.0.1`; and validates the rendered config with pinned NATS Server v2.15.3 `-t -c` mode. It installs `/etc/euryphos/nats/nats.conf` as root:nats 0640 via same-directory temporary file, fsync and no-replace atomic rename. Setup exposes local-token-protected `POST /api/pki/configure-nats`. This writes configuration only, never enables or starts the broker. CI passed in [run #46759151538](https://github.com/gitarman94/Euryphos/actions/runs/46759151538). Debian 13 target qualification remains outstanding.

## P1.6.4.4c — NATS client identity and authorization contract (branch implementation)

Branch: `feature/p1.6.4.4c-nats-auth-contract`.

The `internal/natsconfig` package renders a single-node NATS configuration bound to `127.0.0.1:4222`. It configures the dedicated NATS server leaf and trusted-root bundle, requires client certificates, and maps the Master client certificate's SPIFFE URI SAN to the configured NATS user. The only current permission is separate publish and subscribe access to `euryphos.v1.health.probe`; no wildcard ACL, password/token, plaintext listener or cluster route is emitted.

This is currently a tested renderer contract only. It is not wired to Setup, the installer or the Master process, does not write `nats.conf`, and does not start NATS. Before operational use, Setup must validate both role-specific leaf identities and the loopback SAN, atomically write the protected config, and validate it with the pinned server binary. The Master must then use an explicit TLS client configuration and prove an authorized health-probe exchange. Do not add broad subject permissions until concrete producers/consumers are implemented.

## P1.6.4.4b — pinned NATS runtime and systemd packaging (branch implementation)

Branch: `feature/p1.6.4.4b-nats-runtime`.

- The Debian installer provisions the dedicated non-login `nats:nats` account, verifies it is not in the `euryphos` group, and verifies the Master account is not in the `nats` group.
- NATS Server v2.15.3 is pinned to official upstream Linux amd64/arm64 tarballs. The installer checks the upstream SHA-256 digest before extraction, rejects unsafe archive paths, verifies the single expected server binary and Apache-2.0 LICENSE, checks the binary version, and records upstream version/digest/URL.
- The packaged `euryphos-nats.service` runs as `nats:nats`, is systemd-sandboxed, requires the NATS server key/certificate and trusted-root bundle before startup, and is restricted to `/var/lib/nats` for writes.
- Both release and source-build package paths include the unit. CI checks archive contents, pinned digests and the fail-closed systemd unit contract.
- Installer deliberately does not enable or start NATS and does not generate a plaintext or placeholder config. No NATS TLS listener or active service is created by this increment.

Still required: protected configuration generation, server/client TLS and explicit mTLS, NATS authentication and subject-level authorization, Master-to-NATS client integration, real authorized request/response health probes, and independent activation/rollback/recovery. Isolated Debian 13 systemd qualification remains outstanding. See the P1.6.4.4b section in `docs/IMPLEMENTATION_BACKLOG.md` for the next implementation sequence.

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
- Internal service keys are currently root-owned mode `0640` and readable by the common `euryphos` group. This is per-purpose file separation, not dedicated NATS OS-user/group isolation. Dedicated NATS account/group permissions must be implemented with the NATS runtime and installer.
- Certificate/key replacement, rotation, revocation and rollback are not implemented.

**P1.6.3 qualification remaining**
- A reviewed replacement/rotation transaction with staging, overlap, connection checks and rollback.
- Revocation/disablement semantics and leaf reissuance workflow.
- Encrypted backup and tested offline-root/intermediate recovery.
- Injected low-disk, fsync, rename and partial-write failures.
- Actual target owner/mode/SELinux qualification.
- Dedicated NATS OS account/group integration with the future NATS runtime.

**Validation**
- P1.6.2 branch/docs full CI passed ([run 46644496328](https://github.com/gitarman94/Euryphos/actions/runs/46644496328), [run 46646821058](https://github.com/gitarman94/Euryphos/actions/runs/46646821058)).
- P1.6.3 multi-role code full CI passed ([run 46658245541](https://github.com/gitarman94/Euryphos/actions/runs/46658245541), [run 46658235197](https://github.com/gitarman94/Euryphos/actions/runs/46658235197)).
- P1.6.3 documentation follow-up full CI passed ([run 46658593237](https://github.com/gitarman94/Euryphos/actions/runs/46658593237), [run 46658575847](https://github.com/gitarman94/Euryphos/actions/runs/46658575847)).
- Post-merge `main` CI for merge commit `1d841a0` passed ([run 46662634102](https://github.com/gitarman94/Euryphos/actions/runs/46662634102)). The documentation/status synchronization commit also passed full CI ([run 46663102427](https://github.com/gitarman94/Euryphos/actions/runs/46663102427)).

**Strict runtime boundary**
P1.6.4a wires only the Master browser identity into an opt-in HTTPS listener for the console and same-origin browser API. HTTPS is disabled by default; invalid or missing enabled-mode certificate material stops startup. P1.6.4b adds read-only inventory of the Master browser leaf and three typed internal-service leaf slots; private key bytes are never returned to the API/UI. Internal-service certificates remain inactive because their runtimes are not integrated. Neither increment configures NATS, enforces agent/service mTLS, modifies SQLite schema, nor automatically enables/reconfigures a live deployment. No live deployment or customer certificate was modified.
 
## P1.6.4b Maintenance leaf-certificate inventory — merged PR #9

PR #9 is merged into `main` at merge commit `3760a3581850b547c23745d8e8ef72bffdedaf82`. Final branch push and pull-request validation both passed ([run 46675403075](https://github.com/gitarman94/Euryphos/actions/runs/46675403075), [run 46675419510](https://github.com/gitarman94/Euryphos/actions/runs/46675419510)); post-merge `main` validation is tracked separately.

**API and UI**
- Authenticated administrator endpoint: `GET /api/v1/maintenance/certificates`.
- Main Server → Maintenance → Certificates lists four protected leaf slots: Master browser HTTPS, Master-to-NATS client, NATS server, and NATS cluster client.
- The response includes subject, issuer, DNS/IP/URI SANs, serial number, SHA-256 fingerprint, chain length, not-before/not-after, days remaining, validation status, activation state, configured browser server name and generation time.
- The Linux handler reads certificates and corresponding private keys only from the protected PKI store. Private keys are used transiently to verify key correspondence and certificate trust, wiped from the temporary byte buffer, and never serialized or returned.
- Identity is reconstructed from the typed URI/DNS/IP SANs. Internal service role and deployment/node identifiers must match the typed slot; the service EKU, key match, expiry and trust chain are validated.
- The browser leaf is called active only when the HTTPS runtime flag is enabled. The three internal-service slots are reported inactive because NATS runtime/mTLS is not implemented. This view does not activate any certificate.
- Missing, malformed, expired, not-yet-valid, trust-unavailable, key-unavailable, invalid-role, wrong configured browser name and expiry-band states are explicit. This inventory covers leaf identities only, not CA root/intermediate lifecycle.

**Not included**
Certificate upload/issuance, renewal/replacement/rotation, revocation, CA root/intermediate inventory/recovery, agent mTLS, NATS runtime/mTLS, secure enrollment and privileged systemd controls remain unimplemented. The inventory does not modify SQLite schema or certificate files and does not change runtime configuration.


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
CA rotation/renewal, offline-root recovery, intermediate key replacement, backup/restore drills, failure injection, agent mTLS, NATS runtime/mTLS and secure enrollment remain outstanding. The additional CA metadata does not change SQLite schema, trust configuration or runtime listeners.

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
- HTTPS is opt-in. Set `EURYPHOS_HTTPS_ENABLED=true`, `EURYPHOS_HTTPS_SERVER_NAME=master.example.com`, and optionally `EURYPHOS_HTTPS_LISTEN=0.0.0.0:443` in the root-owned `/etc/euryphos/euryphos.env` file. The server name must match the installed certificate's DNS/IP SAN. HTTPS remains disabled by default to preserve existing deployments.
- The Linux server reads the Master key, leaf+issuer chain and explicit trust roots from the fixed protected PKI store. It verifies key correspondence, role EKU, certificate validity, chain trust and configured identity at startup. Missing or invalid material stops startup rather than falling back to HTTP.
- The browser console and browser API share one TLS listener. The old browser UI listener on TCP 8080 is not opened in HTTPS mode. TLS 1.2 is the minimum; HSTS is sent on TLS responses and browser session cookies are forced secure.
- The existing HTTP API on TCP 80 remains for current agents and workstation Setup compatibility. It is not protected by this browser HTTPS change. Keep it on a trusted endpoint/management network and restrict it with firewall policy. Agent mTLS and secure enrollment are separate future work.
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
- Initial lifetime defaults: offline root 10 years, issuing intermediate 3 years, service leaf 90 days. Begin a leaf renewal review 30 days before expiry. Rotation is explicit and approved; no silent replacement or unreviewed restart.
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

The initial CA/key primitives and Setup CSR/import/issuance workflows are merged. Remaining work is recovery/rotation/failure-injection and actual target qualification as listed above. Browser HTTPS runtime was integrated by P1.6.4a; endpoint/service mTLS, runtime trust enforcement for other services, and Maintenance certificate inventory/renewal remain in P1.6.4. The merged certificate workflows do not change current HTTP agent/Setup listener behavior or automatically enable HTTPS.

### Required tests before enabling CA issuance

Test CA hierarchy and issuer constraints, SAN/EKU boundaries, signature/key strength, certificate expiry, serial uniqueness, customer-CA import, offline-root never sent to the Master, intermediate key inaccessible to the Euryphos service account, leaf key unreadable by unrelated service accounts, and no key bytes in database/journal/logs. Failure-inject symlink/path traversal, wrong owner/mode, oversized PEM, low disk, interrupted writes, fsync/rename failure and rollback. Validate the same file ownership contract on Debian and the later RHEL/SELinux target matrix.

## Server distribution portability

The Go server binary and SQLite runtime are Linux-portable, but host integration remains distribution-specific. P1.7.2.1 is merged in PR #39 at `09aaa9fb42c2d3abf104f1490a3ca69491f1c7f7`: APT/DNF dependency adapters, GitHub CLI RPM signing-key verification, Setup DNF repository preflight, early SELinux state checks, persistent file-context mappings and deployment-manifest distribution metadata. CI passed on PR head in run #46784143875. No actual RHEL-family target drill has been completed. A first tagged RPM release/installer drill and real SELinux AVC review remain open; the dedicated service domains are implemented in merged PR #41. Do not disable SELinux or run broad OS updates; the product updater remains limited to Euryphos files.

## 5. Implemented server capabilities (source baseline)

Treat this section as a snapshot, not a substitute for checking current source and tests.

### Enrollment, identity, and API security

- Local accounts are stored in SQLite. Each account has a unique case-insensitive username, display name, salted Argon2id password verifier, role (`admin` or `enroller`), enabled/disabled state, and last-login timestamp. New verifiers use a 16-byte random salt, 32-byte derived value, and OWASP baseline parameters (19 MiB memory, 2 passes, 1 lane), encoded in a PHC string with algorithm/version/parameters. Existing PBKDF2-HMAC-SHA256 verifiers (600,000 iterations) are still accepted and upgraded to Argon2id after successful sign-in or enrollment authentication. Passwords are never stored in plaintext or reversibly encrypted. New/reset passwords require at least 15 characters, following the NIST SP 800-63B-4 single-factor minimum; no composition rules are imposed. This is not a FIPS 140 validated implementation and is not a compliance certification.
- First-primary-administrator bootstrap now runs from the workstation-driven Setup application. The Main Server no longer serves a /setup page or setup JavaScript; the bootstrap API accepts only loopback-originated calls from the target host.
- Ongoing server-account provisioning is now in the persistent Main Server → Maintenance area, not Setup and not fleet navigation. The Maintenance → Accounts view supports listing/creating administrator and enrollment-only accounts, changing roles, enabling/disabling accounts and resetting another user's password. The primary administrator cannot be disabled or demoted; active administrator-count checks remain in force. Role changes, password resets and disablement revoke target browser sessions, and create/role/enable/disable/reset changes are audited. Bootstrap still requires an empty users table and closes permanently after success; a unique SQLite index still permits only one primary administrator.
- The installer `reset-password` action prompts for a new primary administrator password twice with terminal echo disabled, changes the password hash in SQLite without restarting the service, revokes the primary administrator's sessions, and adds an `auth.admin.password_reset` audit event. It requires an existing active primary administrator and a server binary that supports the reset CLI; the installer checks for that capability and refuses to proceed with older binaries. Upgrade the server once before using `reset-password` if the currently installed binary predates this feature. There is no web-based password recovery flow; use the installer `reset-password` action when primary administrator access must be restored. `reinstall --preserve-data` only reinstalls software and preserves the database; it does not reset account passwords.
- Administrators manage accounts in **Main Server → Maintenance → Accounts**. The page supports account creation, role changes between administrator/enroller, enable/disable and administrator-driven password reset. An `enroller` can enroll endpoints but cannot sign in to the management console. Password resets, role changes and disablement revoke the target user's sessions. The primary administrator cannot be disabled or demoted; active-admin safeguards remain in the API.
- Enrollment uses the enrolling account's username/password once. Both `admin` and `enroller` roles can enroll endpoints. The agent installer does not persist that account password; the server returns a unique per-device bearer credential and stores only its hash.
- New endpoints remain pending until administrator approval. Approved-device authentication is checked on heartbeat, inventory, job polling, and result routes. Revocation clears the stored token hash.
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

The server can create/edit/delete static or dynamic groups, manage static membership, reevaluate dynamic rules, and target approved devices and/or groups with jobs. Group membership is expanded transactionally at job creation; overlapping targets are deduplicated; selected group ID/name snapshots remain in job history even if the live group changes or is deleted.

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

The server atomically marks a queued device target as `received` when the agent polls. The response includes a random per-delivery `claim_id` and a per-target `attempt` counter. A new claim ID is generated every time a queued target is claimed; the attempt counter increments. A **10-minute receive lease** returns an unacknowledged `received` target to `queued`, clears its previous claim ID, records `job.target.requeued`, and permits a new claim. Recovery is indexed by device/status/time. A job already in `running` may still dispatch its other queued device targets.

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

- `POST /api/v1/enrollment` — JSON username/password plus endpoint hostname/OS identity; accepts an active `admin` or `enroller` account and returns a new device UUID, per-device bearer credential, and pending-approval state.
- `POST /api/v1/devices/{id}/heartbeat` — approved device bearer.
- `POST /api/v1/devices/{id}/inventory` — approved device bearer.
- `GET /api/v1/devices/{id}/jobs/next` — atomically claim one queued device target; a returned job includes `claim_id` and incrementing `attempt`.
- `POST /api/v1/devices/{id}/jobs/{job}/result` — report started/succeeded/failed/cancelled outcome and the required `claim_id`; stale claims are rejected and duplicate matching terminal results are idempotently acknowledged.

Administrator-authenticated routes use an individual administrator's server-side session cookie and CSRF protection for state-changing requests:

- `POST /api/v1/auth/setup` — loopback-only bootstrap endpoint called over SSH by workstation Setup after the clean installation health check. It creates the first administrator only while the users table is empty; it is not available to remote browser clients.
- `POST /api/v1/auth/session`, `POST /api/v1/auth/logout` — authenticate with username/password and end an individual user session.
- `GET /api/v1/users`, `POST /api/v1/users`, `PUT /api/v1/users/{id}`, `POST /api/v1/users/{id}/password`, `POST /api/v1/users/{id}/disable`, `POST /api/v1/users/{id}/enable` — list/create accounts, change administrator/enroller role, reset another user's password, or disable/enable an account. Role and account-state mutations are audited; role/password/disable operations revoke target sessions where applicable.
- `POST /api/v1/devices/{id}/approve`, `POST /api/v1/devices/{id}/revoke`.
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

For the LAN-only browser test, the operator previously changed `EURYPHOS_COOKIE_SECURE=false` because a Secure cookie is not sent by browsers over plain HTTP. Treat this as a temporary insecure exception, not a production configuration. Restore `EURYPHOS_COOKIE_SECURE=true` after configuring and testing an appropriate HTTPS deployment; do not expose the raw HTTP listeners outside a trusted isolated network. No end-to-end server/agent enrollment has yet been reported.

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
2. The agent's initial Linux service runs as root. A least-privilege capability split and hardening are still required.
3. The agent currently permits HTTP only through explicit opt-in; HTTP exposes enrollment credentials and device bearer tokens to network interception. Normal deployments require HTTPS and the planned transport trust/mTLS migration.
4. The agent's one-shot source bootstrap downloads the current public branch without signed release provenance. The product release/update/rollback path for the agent is not complete.
5. Windows has a cross-build but no installer/service lifecycle. macOS is planned, not implemented.
6. P1.7.2.1 adds source-level DNF dependency handling, Setup DNF preflight and baseline SELinux file contexts for RHEL/Rocky/AlmaLinux 9/10. P1.7.2.2 RPM publication/staging and P1.7.2.3 process confinement are now merged. Runtime certification remains open until tagged-release consumption and real-target install/upgrade/recovery/AVC drills pass.
7. Populated-data upgrade, restore, failed-upgrade rollback, reboot recovery, and uninstall/purge behavior require repeatable disposable-target drills. Earlier operator-reported CT health checks do not validate the latest authentication and PKI revisions.
8. Fleet-scale load, failover, independent penetration/security review, and production support certification remain outstanding.

**Audit conclusion:** source validation is progressing and one CI defect was corrected, but the product is not production-ready. Keep the above blockers in the active backlog and do not label a platform or workflow production-supported until the corresponding real-target acceptance evidence exists.

## 8. Target product requirements to preserve

### Fleet/device record

One computer per device row. The Devices view must be server-paginated and searchable. Required default columns: hostname, local IP, server-observed connecting IP, OS/version, agent version, connectivity, last connected, and last boot. Administrative state (pending/approved/revoked) is separate from connection state (online/offline/never connected).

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

Fleet overview should include total/approved/pending/revoked, online/offline, OS/version, hardware/software summaries, patch/compliance, vulnerable/unsupported devices, agent version drift, job activity/failures, configuration drift, and inventory freshness. Every count drills down to real matching devices.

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

- Enrollment, approval, device heartbeat, and all five current inventory categories.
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

1. Enroll and receive its device token.
2. Wait for administrator approval.
3. Heartbeat and upload all five inventory categories.
4. Show normalized device fields, disks, volumes, services, and installed software in SQLite and the console.
5. Receive a typed job, execute a safe test action, and report success/failure.
6. Lose connectivity/restart and recover without losing or silently duplicating state.
7. Be revoked; old credentials must fail.
8. Preserve duplicate merge continuity where applicable.

Add protocol schema/version negotiation and compatibility tests. Then address RBAC/multi-admin, MFA/SSO, device certificate issuance/rotation/revocation, signed commands/artifacts, action approvals, privilege separation, least-privilege identities, proxy/custom-CA configuration, request replay resistance, secret rotation, sensitive inventory permissions, and tamper-evident audit/retention. The current local `admin`/`enroller` role split and per-user browser sessions are not a complete enterprise RBAC model.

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

### Debian 13 Proxmox CT layout

- Binary releases: `/opt/euryphos/releases/<version>-<checksum>/euryphos-server`.
- Active binary: `/opt/euryphos/current/euryphos-server` (atomic symlink).
- systemd unit: `/etc/systemd/system/euryphos.service`; use systemd drop-ins for local overrides rather than editing the release-managed unit.
- Root-only configuration: `/etc/euryphos/euryphos.env` (mode 0600). Upgrades must never regenerate or overwrite this file.
- Persistent state: `/var/lib/euryphos/euryphos.db`; SQLite WAL sidecars live beside it.
- Pre-upgrade backups: `/var/lib/euryphos/backups/`, root-only and integrity-checked.
- Service identity: unprivileged `euryphos:euryphos`.
- Logs: systemd journal; inspect with `journalctl -u euryphos`.
- No Docker, Compose, PostgreSQL, or separate database host.

### Install, upgrade, uninstall, and recovery

Both the server and `Euryphos-Agent` repositories are public. No GitHub token is needed to retrieve either public installer or source. The Linux agent installer now authenticates enrollment using a named local account; the administrator or a reusable `enroller` user supplies a username and password interactively. The password is not written to the agent configuration.

All server installer actions run as root inside the supported Debian 13 systemd CT. The current installer revision is `2026-11-29.13`. Source-build mode downloads the current public server source, builds it locally with Debian's Go toolchain, and keeps the Go toolchain in the CT.

**Initial install:**

```bash
apt-get update && apt-get install -y ca-certificates curl && curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- install
```

On a clean install, the account database is empty. Navigate to the web UI; `/login` redirects to the dedicated `/setup` page while no account exists. The first trusted operator enters an administrator username and password of at least 12 characters. No setup code is generated, stored, or displayed. The server creates the primary administrator in a transaction; the database prevents a second primary administrator, and subsequent setup API requests are rejected. After successful creation, the browser redirects to `/login`; later requests to `/setup` also redirect to `/login`.

**Upgrade an existing server** (preserves the database, users, device credentials, inventory, jobs, audit history, and listener/configuration settings; takes an integrity-checked SQLite backup):

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- upgrade
```

Installer revision 2026-11-29.13 runs the read-only operating-system and resource pre-flight before the first approval, so the operator sees CPU, RAM, disk, and system warnings before deciding whether to proceed. The first maintenance impact review then authorizes dependency installation, source download/build, and release staging; it does not authorize or precede the already-completed pre-flight. After the new release is built and verified, a second approval appears immediately before stopping the active service. Approval authorizes the final SQLite backup, atomic release activation, and restart of only `euryphos.service`. Declining the first prompt cancels before package changes; declining the second leaves the existing service running and the verified release staged. The API and UI are briefly interrupted only during the service restart. Resource findings do not create separate prompts. The installer never reboots the Debian CT or Proxmox host. If Debian sets `/run/reboot-required`, the installer displays the reason and manual `systemctl reboot` command, leaving the reboot to a separately scheduled maintenance window. If backup checks fail, it attempts to restart the previous service. SQLite is embedded; it is not a separate daemon, and schema compatibility changes run as part of Euryphos startup. If the service was inactive before the update, the installer preserves that inactive state.

For approved non-interactive change control, `EURYPHOS_CONFIRM_UPGRADE=1` acknowledges both approval stages. When the service was already inactive, the installer preserves that state and skips the second activation approval because no service interruption is required.

At completion, the installer checks for Debian's `/run/reboot-required` marker. If present, it displays the marker details and a manual `systemctl reboot` command. It does not prompt again or reboot the container automatically. A container reboot interrupts all services in the Debian CT and must be scheduled separately; the Proxmox hypervisor is never rebooted by this installer.

Browser sessions are persisted in SQLite and have an eight-hour lifetime. A normal service restart must not invalidate them. The upgrade path does not clear `admin_sessions`; an unexpected forced sign-in after a routine upgrade should be treated as an authentication/session defect and investigated, not as intended maintenance behavior.

A normal upgrade does not create setup/recovery codes or reset user passwords. The installer also removes retired `EURYPHOS_ADMIN_TOKEN` and `EURYPHOS_ENROLLMENT_TOKEN` entries from `/etc/euryphos/euryphos.env`; account and per-device credentials replace those global secrets.

**Reset the primary administrator password without reinstalling or restarting the service:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- reset-password
```

The installer securely prompts for the new password twice. The Go server updates the Argon2id password verifier in a single SQLite transaction, revokes the primary administrator's existing sessions, and writes an audit event. New/reset passwords require at least 15 characters. It does not stop or restart `euryphos.service`.

**Recover when every administrator account is inaccessible, preserving all data:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- reinstall --preserve-data
```

This is a software reinstall, not a database purge. It preserves the SQLite database and all existing accounts, devices, inventory, job history, and audit history. It does not reset passwords or provide account recovery. To regain access to the primary administrator account, use the installer's `reset-password` action; another administrator can also reset an account's password from **Access**.

**Uninstall while preserving data:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- uninstall
```

This removes the systemd unit and `/opt/euryphos` binaries, but intentionally retains `/etc/euryphos`, `/var/lib/euryphos`, the SQLite database and backups, user accounts, and the `euryphos` service account. A later `install` can reuse this state.

**Full uninstall and data purge:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- uninstall --purge
```

**Clean reinstall, deliberately discarding all prior data and accounts:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- reinstall --purge
```

Both purge actions require an interactive terminal and the exact typed phrase `DELETE EURYPHOS DATA`. Purge removes `/etc/euryphos`, `/var/lib/euryphos` (SQLite, WAL files, backups, users, and recovery state), `/opt/euryphos`, the systemd unit, and the `euryphos` service account. Purging is irreversible; do not use it for an ordinary upgrade or password recovery.

The Bash terminal UI checks effective CPU capacity (including cgroup quota when exposed), container RAM (cgroup v2/v1 limit, falling back to visible `/proc/meminfo` when the LXC ceiling is unavailable), and total/free bytes on the filesystem containing `/var/lib/euryphos`. An unavailable cgroup memory limit is an informational note, not a resource warning; the fallback reading is explicitly not presented as a verified CT limit. Disk thresholds use decimal GB to match Proxmox disk allocation units, while displayed capacities remain GiB. Baseline guidance: 2 vCPU, 2 GiB RAM, 10 GB disk with 5 GB free; recommended starting point: 4 vCPU for larger fleets/concurrent work, 4 GiB RAM, 20 GB disk with 10 GB free. Resource findings are displayed before apt or Go build work and do not create resource-specific prompts; an existing-server upgrade has the two maintenance approvals described above. The installer does not modify Proxmox resource settings. These are small-test starting points, not a production capacity guarantee.

The server uses `EURYPHOS_LISTEN=0.0.0.0:8080` for the IPv4-only web UI and `EURYPHOS_API_LISTEN=0.0.0.0:80` for the IPv4-only agent/API listener. Both sockets are opened explicitly with Go's `tcp4` network. The installer verifies `/api/health` on the API listener and `/login` on the UI listener, then prints IPv4 addresses only. The agent's `ServerURL` must be the API base URL, `http://<server-host>` when the API uses port 80. Browser API requests use credentialed CORS restricted to the same hostname and configured UI port. The default `EURYPHOS_COOKIE_SECURE=true` means authenticated browser sessions require HTTPS. Configure a trusted HTTPS reverse proxy before normal use or external exposure; the installer does not configure DNS, TLS, firewall rules, or the proxy.

### Non-data-destructive upgrade contract

1. Download, checksum-verify, build (when source-build mode is selected), and stage the release while the current service remains online.
2. Stop only `euryphos.service` to begin the short application maintenance window. The server handles SIGTERM/SIGINT, gracefully shuts down the UI and API listeners, and closes its SQLite handles.
3. Create the final pre-upgrade SQLite snapshot with `sqlite3 .backup` while the application is stopped; validate it with `PRAGMA integrity_check`. If backup validation fails, restart the previous service and leave the active release unchanged.
4. Complete release staging and verify the new server binary before asking for final service-activation approval. A failed pre-activation check restarts the previous service.
5. Never overwrite the live DB, config file, generated tokens, or agent device credentials as part of binary installation.
6. Install the release into a new immutable version directory, switch `current` using an atomic symlink rename, and reload systemd's unit definitions.
7. Restart only `euryphos.service` when it was active before the update. If it was inactive, preserve that state. A first install starts the new service.
8. On an active service, verify `GET http://127.0.0.1:80/api/health` plus `GET http://127.0.0.1:8080/login` locally (or the configured listener ports).
9. If startup/health fails, stop the new process, restore the prior symlink and service unit, remove stale WAL/SHM sidecars, restore the SQLite backup, and restart the old version.
10. Keep the pre-upgrade backup for manual recovery even after a successful upgrade.
11. Do not reboot the Debian container or Proxmox hypervisor for an application-only change. Prompt before rebooting the Debian container only when the OS reports `/run/reboot-required`; never reboot automatically.

A version's Go schema initializer may only make compatible additive changes automatically. Never use an application upgrade to wipe/reseed populated data. Before shipping any schema change, test it against a copy of a populated prior-version DB and prove devices, credentials, history, groups, jobs, audit, and sessions are preserved.

### Environment configuration

- `EURYPHOS_LISTEN` — browser web UI listen address; default `:8080`.
- `EURYPHOS_API_LISTEN` — agent/API listen address; default `:80`. The installer adds this setting to existing configuration without changing database settings.
- `EURYPHOS_DB_PATH` — SQLite file; installer default `/var/lib/euryphos/euryphos.db`.
- Local account records, password hashes, user roles, and browser sessions are stored in SQLite. No setup/recovery code table or global administrator/enrollment bearer token is used.
- `EURYPHOS_AUTO_MIGRATE` — Go schema initialization/compatibility upgrade toggle; default true.
- `EURYPHOS_ONLINE_GRACE_SECONDS` — server-derived device online grace, default 90, allowed 15–3600 seconds.
- `EURYPHOS_JOB_STALE_SECONDS` — running-job heartbeat visibility grace, default 180, allowed 60–86400 seconds. Overdue is observational only and never causes automatic requeue.
- `EURYPHOS_COOKIE_SECURE` — secure cookie behavior; installed default true.

Never expose unencrypted HTTP directly to untrusted networks. Terminate TLS at a correctly configured trusted proxy. Forwarded client-IP headers must be honored only from explicitly configured trusted proxies.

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

### Immediate next task

1. On a disposable Debian 13 or Ubuntu Linux endpoint, run the public `Euryphos-Agent` installer as root. Supply `http://<server-host>` as the server URL while the API listener uses port 80, then enter a username/password for an active administrator or enrollment-only account when prompted. The credentials are used for the one enrollment request and are not saved in the agent config; only the new endpoint's unique device credential is retained. Approve the pending device in the console and verify heartbeat, all five inventory categories, observation times, normalized server records, and device detail. Then run `inventory.refresh` and one safe service-control action.
2. Test the Linux agent's restart, reboot persistence, upgrade identity preservation, failed-upgrade rollback, repair, preserving uninstall, and purge only in a disposable VM. The installer is new and none of these runtime paths is yet qualified.
3. Repeat the end-to-end server-agent workflow on a disposable Windows VM. There is no Windows installer/service integration yet; use a controlled development launch and record exact OS/commit evidence.
4. Complete the remaining server CT lifecycle qualification: verify user/account and device credential preservation across upgrade, SQLite backup contents and restore, `reset-password` operation against a running service, `reinstall --preserve-data`, data-preserving uninstall/reinstall, failed-upgrade rollback, reboot persistence, and disk-full/backup-failure handling. Test purge only in a disposable CT.
5. Implement the distinct performance telemetry collection/ingestion/storage path and only then add the Performance UI. Keep this separate from 15-minute inventory snapshots and the 30-second heartbeat.
6. Finish signed agent releases and runtime qualification. The agent repository is already public; its Linux installer still needs real endpoint testing, and Windows installer/service support remains unimplemented. Publish the first tagged server release only after deployment qualification.
7. Keep patch discovery and installation deferred until real Linux/Windows collection and job lifecycle behavior is verified.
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

The agent's local JSON configuration remains a protected settings file, not a client database. It will hold server/connector URL and trust configuration, reconnect/backoff settings, local data-retention days, data directory, sample cadence/rollup policy and privacy controls. Local security/privacy restrictions take precedence over server policy; GPS remains locally opt-in and disabled by default.

### Protected local data files

The agent will maintain encrypted flat-file segments for versioned policies, offline commands, durable job state/results, boot events and performance telemetry. The client must be able to keep collecting bounded telemetry and execute explicitly authorized offline-safe tasks while disconnected, then upload queued results after reconnection.

Telemetry tiers are live/current, second-level, minute, hourly, daily and monthly. Metric rollups should preserve sample count, minimum, maximum, average, first and last values (and sum where meaningful). Average-only rollups hide short spikes. Monotonic counters must be converted to rates/deltas where appropriate. Discrete events (boot, shutdown, service change, job execution, policy application) remain timestamped event records and are never averaged. All tiers and local retention must be bounded by local configuration.

### Encryption and certificates

Use authenticated encryption (AES-256-GCM) with unique per-segment data-encryption keys. Wrap each segment key separately for (1) the local agent's protected key, so it can decrypt/aggregate offline files, and (2) a dedicated server data-encryption certificate, so the server can decrypt uploaded files. The corresponding server private key remains on the server or in its managed secret/HSM service and is never distributed to endpoints.

TLS trust is separate: clients validate the server TLS certificate/CA, and each endpoint receives a unique revocable device identity/certificate for mutual TLS. The data-encryption certificate must not be confused with the HTTPS listener certificate. Policies and commands also require server authenticity protection through signed, versioned payloads; transport encryption alone does not protect stored commands against local tampering.

This protects against ordinary local users and offline media theft. It cannot make data absolutely inaccessible to a fully privileged local root/Administrator while the service is running: such an administrator can inspect process memory or keys available to the agent. TPM/OS-backed key storage and least-privilege service execution reduce exposure but do not provide an absolute secrecy guarantee against the host owner.

### Persistent connection and connector tier

The selected leading implementation is **NATS Server as the live endpoint connection and message-routing tier**, rather than a custom Euryphos gRPC gateway farm. NATS Server and its maintained Go client are Apache-2.0 licensed. Confirm and record exact release/component licenses in the dependency inventory when integrating it.

### Deployment and data flow

- Start with one NATS Server process on the same host as the Euryphos master/control plane. This adds no separate physical server; NATS runs as a separately managed service/process.
- Scale out by joining additional NATS servers into a cluster. NATS forms a server routing mesh. Clients that connect to one cluster member learn available members and can reconnect to another member after a connection failure.
- Agents use one logical customer-facing connection service. Prefer TLS-native NATS or secure WebSocket (WSS) on TCP 443 according to customer firewall/proxy requirements. The official Go client supports WebSocket transport. If a customer permits raw outbound TLS but blocks WebSocket, expose native NATS/TLS on 443; if the network requires HTTP-compatible proxying, use WSS and test proxy behavior.
- Each endpoint has a unique revocable NATS identity/credential and tightly scoped permissions to publish/subscribe only to its own device subjects. Use TLS/mTLS and never embed a shared fleet-wide secret.
- The agent maintains a long-lived subscription such as `euryphos.device.<device-id>.command`. Euryphos writes the job and target to durable storage first, then publishes a NATS notification. NATS routes it to the node holding the endpoint connection.
- The same live channel carries command delivery, acknowledgements, results, policy update notifications and telemetry-transfer control messages.

### Durability and recovery boundary

Use **Core NATS** as the live notification/transport plane initially, not as the authoritative job store. Core NATS is intentionally not the durable record of a command. The Euryphos database remains the source of truth for queued jobs, policy versions, acknowledgements and results. If a notification is missed or a NATS node restarts, the agent reconnects and synchronizes to retrieve outstanding work. This avoids tying job durability to transient broker memory or requiring a per-device durable stream/consumer for every endpoint.

Do not use broker delivery as proof that an endpoint received or completed a job. Keep the existing claim/acknowledgement/result state machine and make delivery idempotent. NATS is a wake-up/transport signal; durable server-side state determines what work remains.

### High availability and NICs

A NATS cluster routes between server nodes, and clients can reconnect to other known members when one server disappears. A load balancer may distribute *new* connections, but it cannot move an established TCP/WebSocket session or preserve its live process/socket state after a node crash. On broker failure, agents reconnect with exponential backoff and jitter; commands remain durable and are reconciled after reconnection. This is fast recovery, not zero packet loss or transparent session migration.

For a minimal deployment, one host with NATS and Euryphos together is viable as a starting profile but is a single point of failure. For better availability, use at least two independently reachable NATS nodes or an appropriate cluster topology. If JetStream replication is later used, use the documented odd-sized quorum topology (typically three nodes) rather than a two-node quorum. The current plan does not require JetStream because Euryphos DB is the durable source of truth.

Multiple NIC ports are optional network capacity/redundancy, not a prerequisite for many TCP sessions. Linux bonding/LACP can distribute different client flows across physical links; a single TCP connection normally remains on one member link. NATS connection count is instead constrained by RAM for connection/subscription state, file descriptors, CPU (especially TLS handshakes and reconnect storms), kernel socket/network state, NIC throughput and actual message rates. The NATS sizing guide identifies connections/subscriptions as memory consumers and recommends raising `LimitNOFILE` substantially for large installations (its example hardened service uses 800,000); this is a tuning reference, not a 300,000-connection guarantee.

### Alternatives and licensing

EMQX is not the preferred dependency for Euryphos: since 5.9.0, its BSL 1.1 license requires a commercial license for clustered deployments and restricts third-party hosted/embedded use. Do not assume older Apache-licensed EMQX versions describe current releases. NATS Apache-2.0 is materially better aligned with the no-per-connection/no-cluster-license requirement. Recheck license notices when pinning exact versions.

### Scale qualification

300,000 persistent endpoint connections remains a target, not a tested capacity. Load-test one-node and clustered NATS with representative TLS/WSS sessions, unique device authentication, idle keepalives, command bursts, telemetry throughput, slow consumers, server restarts, node failure, DNS/LB changes and synchronized reconnect storms. Measure RAM per client, total FDs, CPU/TLS, p95/p99 command delivery, message loss/recovery and aggregate network throughput before publishing server sizing.

The master/control plane is a separate availability problem. NATS can remain connected while the master is down, but operators cannot issue new commands until an active master returns. A standby master needs safe database ownership/failover and durable database recovery. Do not run two active Euryphos processes against one SQLite database file over a network share; SQLite remains a single-host database here. Broker HA does not automatically make the master or SQLite state highly available.

## 17. Current implementation status for this scope

- Server configuration table, initial defaults, validated central Go configuration manager and administrator settings API: implemented in the development branch; CI passed for commit `d4e69a77492c7b660eb5cb77845539b043bc32e0`.
- Settings UI: not implemented.
- Configurable retention enforcement and archive-before-purge jobs: requirements documented; not implemented.
- Automated SQLite maintenance scheduler and metrics: requirements documented; not implemented.
- Client encrypted segment format/key wrapping: architecture documented; no implementation committed yet.
- Client metric collection, hierarchical rollups, local retention cleanup and upload: not implemented.
- Device certificate issuance/rotation and dedicated server data-encryption certificate delivery: not implemented.
- Persistent connector tier, broker and connection failover: architecture required; not implemented.
- Linux systemd service: initial implementation exists. Windows service and macOS launchd: not implemented.


---

## 18. Modular deployment roles and scale profiles

### Logical components

Euryphos must be modular enough to deploy its three workload roles together or independently:

1. **Master / control plane:** web console, public API, administrator/device authentication, policy and configuration management, job orchestration, authorization, reporting and administrative workflows.
2. **Database / persistence:** durable devices, inventory, users, sessions, jobs, audit records, policies, telemetry indexes/metadata, server configuration and maintenance state.
3. **Connection / messaging plane:** NATS Server maintains persistent agent connections, subscriptions and live message routing. The NATS role can run on the master host initially and later be moved to its own host or cluster.

These are logical roles and service boundaries. They must not require separate physical machines in a small deployment.

### Supported deployment profiles (target architecture)

**Profile A — All-in-one (default):**
- One VM runs Euryphos Master, embedded SQLite and NATS Server.
- Installer configures all three services locally.
- SQLite database, WAL and SHM files remain on local persistent storage.
- No database server installation, license or separate VM is required.
- Appropriate for smaller deployments whose measured write rate and availability requirements fit a single host.

**Profile B — Split database:**
- Master runs on its own application VM.
- NATS may remain alongside Master or run on independent node(s).
- A customer-provided network database engine runs on a dedicated database VM or managed database service.
- Master connects over a private network using authenticated TLS and a least-privilege database identity.
- Microsoft SQL Server is the leading external-backend candidate, but is not implemented yet. It is installed, operated and licensed by the customer; Euryphos does not bundle or pay for it.
- SQLite remains embedded/local only; it is not the remote database option.

**Profile C — Separated enterprise / HA:**
- Multiple Master application instances behind an application load balancer.
- NATS cluster across independent hosts/failure zones.
- External database service with its own availability, backup, recovery, sizing and monitoring plan.
- All Master instances use the same supported external database and NATS service.
- Requires stateless/shared session behavior, distributed-safe background scheduling, singleton/lease-based task ownership, idempotent event processing, schema coordination and tested leader/failover behavior.
- Do not run multiple active Master instances against one SQLite file or a network-shared SQLite database.

### Database backend boundary

Current source has a useful initial `database/sql` dependency but is SQLite-only in reality: `openDatabase`, schema setup, PRAGMA statements, SQLite-specific DDL, and SQL constructs (including `INSERT OR IGNORE`, `AUTOINCREMENT`, `rowid`, `COLLATE NOCASE`, SQLite time functions and conflict behavior) are embedded in the consolidated server source. Switching only the driver or DSN is not enough.

Before implementing a remote engine:
- Introduce a defined database/repository boundary while preserving clear transaction ownership.
- Separate dialect-specific schema creation/upgrades from application services.
- Replace SQLite-only SQL with portable operations where practical and isolate necessary dialect differences.
- Define backend capability/version checks and safe connection-pool defaults.
- Move bootstrap database driver/DSN/credentials and TLS trust into protected deployment configuration (the service must read these before querying `server_config`).
- Keep runtime-adjustable operational settings in `server_config`; never store the only database connection credentials in that table.
- Add backend-specific integration tests for migrations, transactions, constraints, indexes, concurrency, backup/restore and failure handling.
- The installer must support a local SQLite option without prompting for a remote DB. External mode should validate connectivity/permissions and must never silently create or switch to a local database if the configured external DB is unavailable.

Euryphos remains a free product. External database software is customer-provided; the applicable database license, subscription and infrastructure costs are borne by the customer. Microsoft SQL Server is the current candidate because the product owner has experience with it. Do not bundle SQL Server binaries, credentials or extensions, and do not represent SQL Server Express as sufficient for the highest scale target without benchmarking and checking its edition limits.

### NATS separation

NATS Server is an independently configurable service role. Initial installation can start it on the Master host. Larger deployments can move it to a dedicated host or cluster without requiring endpoint re-enrollment, provided the customer-facing NATS DNS identity and certificate trust remain stable. Master connects to NATS through an authenticated internal endpoint. Agents know only the logical connection service and their device identity; they must not know where the database or Master instances are physically located.

### Configuration boundary

- `server_config` holds customer-adjustable application settings such as retention, maintenance cadence, agent defaults and job limits.
- Bootstrap configuration (database driver/DSN/secret, NATS URLs/credentials, service listen addresses, certificate/key paths and storage paths) must remain in protected deployment files/environment or a secret provider. The application needs these before the database-backed configuration table is accessible.
- The admin UI should eventually expose only safe operational settings. Database credentials, private keys and bootstrap topology are not editable as ordinary settings-table values.

### Current status

- All-in-one Master + SQLite is the only implemented deployment.
- NATS is documented as the selected live connection tier but has not been integrated into executable code yet.
- Remote database support is not implemented. Microsoft SQL Server is a candidate only; no external database backend, installer mode or HA master mode should be advertised as available.
- Multiple active Master instances are not supported with the current SQLite-only code.
- The project needs load tests to publish supported device counts and server sizing for each deployment profile.


---

## 19. Server installer: Basic/Custom topology wizard and private trust

### Installer interaction

The installer can start the on-demand browser-based Setup UI locally on an administrator workstation, separate from the persistent Main Server → Maintenance area and Main Console fleet pages. Setup is used for initial installation and supported Euryphos server-component lifecycle work; it is not an always-running service. For an existing Master, an authorized Maintenance administrator generates a short-lived code; the operator starts Setup locally, connects to the Master over verified SSH and redeems the code. The Master does not launch a process on the workstation. The temporary Setup listener runs only for the selected operation and exits afterward. Code-level target support includes Debian 13 and RHEL/Rocky/AlmaLinux 9/10; Red Hat-family runtime certification remains outstanding. The updater changes Euryphos application components only and never updates the host operating system. The installer prints a local setup URL for access through the Proxmox/local console browser or an SSH tunnel. A desktop app or terminal-only installer wizard is not the intended primary experience. Equivalent explicit CLI automation remains available.

**Basic — all-in-one (default):**
- Master application on the current host.
- SQLite database file on local persistent storage.
- NATS Server on the same host.
- Installer configures local service processes, loopback/private listeners, startup dependencies, service accounts, local certs and health checks.
- A clean installation should not ask the operator to provision or locate an external database or NATS host.

**Custom — distributed placement:**
- Master application host is the machine where the Master installer is run.
- Database placement: local SQLite (supported) or customer-provided external SQL Server (future; reject selection until SQL Server adapter is implemented and qualified).
- NATS placement: same host as Master or a separately provisioned NATS host/cluster.
- For each remote component, prompt for a hostname/FQDN or IP, port, TLS identity and trust configuration. Validate hostname/SAN and certificate chain; test connection and authentication before enabling/restarting Master.
- If the component is installed on a different machine, the installer runs there separately in a role-specific mode. Do not use an implicit SSH remote installer and do not transfer private keys between hosts.
- Include a review screen showing the exact role placement, endpoint URLs, ports, trust CA identity and unsupported/unavailable features before writing configuration.
- Support command-line flags/environment variables for non-interactive automation, with secrets read from protected files/stdin or a secret manager, not echoed or placed in process command lines.

Proposed interface (not yet implemented):
- `install --profile basic`
- `install --profile custom --role master`
- `install --role nats` on each NATS host/cluster member
- Custom Master configuration values: `EURYPHOS_NATS_URLS`, `EURYPHOS_DB_DRIVER`, `EURYPHOS_DB_HOST`, `EURYPHOS_DB_PORT`, `EURYPHOS_DB_NAME`, and protected secret/certificate paths.
- Database engine selection must be constrained to supported implementations. For the current source, only local SQLite is valid. A Custom choice pointing at SQL Server must fail clearly before making changes until an actual SQL Server backend ships.

The current `scripts/install.sh` accepts install/upgrade/reset-password/uninstall/reinstall actions and installs only the current SQLite-based Master. Preserve existing upgrade, backup, rollback and purge safeguards while evolving the lifecycle workflow. Setup must support first installation, reinstall/repair, cluster expansion, component addition/removal, supported topology/configuration changes, and coordinated Euryphos server-component upgrades. A normal upgrade preserves the saved topology and settings unless the operator explicitly selects a reviewed topology change. Each lifecycle operation requires preflight, impact review, backup where state may change, staged activation, health/compatibility verification and rollback.

### Private Euryphos service trust

The user's intent is to allow only authorized Euryphos servers/services to communicate, preventing an intermediary from impersonating or silently intercepting a service.

Implement a private service PKI with these rules:

1. A customer can either import an existing private enterprise CA chain or initialize a dedicated Euryphos service CA.
2. The CA public certificate is installed on the services that must trust it. The CA private signing key is retained on the designated protected trust authority (preferably offline/HSM-backed or under a restricted CA service). It is not copied to every server.
3. Each Master instance and each NATS server/node generates its own private key locally and receives its own signed leaf certificate. A SQL Server host receives a server-authentication certificate configured in SQL Server's certificate store.
4. Certificates contain role/hostname DNS or IP SANs and narrowly scoped EKUs. NATS cluster route certificates need both serverAuth and clientAuth because each node acts as both TLS server and client on cluster links. Master-to-NATS clients use client identity; NATS presents its server identity. Do not reuse the agent device cert or data-encryption cert.
5. Master↔NATS client connections require TLS with client certificate validation (mTLS), plus NATS authentication and subject-level authorization. A certificate trusted by the CA must not automatically receive arbitrary publish/subscribe permissions.
6. NATS↔NATS cluster routes have their own TLS configuration and require mTLS. NATS documentation explicitly distinguishes client TLS, WebSocket TLS, and cluster TLS; enabling one does not secure the others.
7. Master↔SQL Server uses encrypted TLS with validation of the SQL Server certificate chain and hostname/SAN, plus separate least-privilege DB authentication and network ACLs. Do not claim ordinary SQL Server TDS connections support the same client-certificate mutual authentication model as the NATS service links.
8. Public/browser HTTPS certificate, internal service CA, agent/device identity CA, and server data-encryption certificate are distinct roles. They may be chained to customer-approved roots only with deliberately defined EKU/SAN/policy and separation-of-purpose; default to distinct signing intermediates.
9. Enrollment/join flow must never accept arbitrary self-signed peers or disable verification. Preferred remote-node flow: generate private key/CSR on the node, authenticate the join request with a one-time scoped bootstrap authorization or controlled offline CSR transfer, approve the role/hostname on Master, sign the CSR, and return only the leaf certificate + chain. The node private key never leaves that node.
10. Support certificate expiry monitoring, renewal before expiry, overlap during rotation, revocation/disablement, and audit records for node enrollment and trust changes. CA compromise procedures must permit replacement of the CA and rotation of every dependent leaf.

The private CA certificate is the common trust anchor, not a common shared private key/certificate. Sharing one service private key across Master, NATS and DB would make any one host compromise compromise all identities and make per-node revocation impossible.

### Installer ports and topology checks

The installer must display required inbound/outbound connections per selected role. At minimum:
- Agent→NATS customer-facing TLS/WSS endpoint: typically TCP 443 if configured there.
- Master→NATS internal client endpoint: private network, TLS/mTLS.
- NATS↔NATS cluster routes: private network, TLS/mTLS (default route port must be explicitly documented/configured).
- Master→database: private network, TLS certificate verification and DB authentication (SQL Server default instance commonly uses TCP 1433, but the customer may configure another port).
- Administrator→Master web/API: configured HTTPS endpoint or customer-managed trusted reverse proxy.

Do not imply that any protocol becomes HTTP-compatible simply because it listens on TCP 443. NATS native TLS on port 443 may be blocked by HTTP-only proxies. Offer WSS on TCP 443 for environments that permit WebSocket upgrades, and test the customer's proxy/load balancer path. NATS's client, WebSocket and cluster TLS blocks must all be configured independently.

### Current status

- Current installer: all-in-one Master + SQLite only.
- Workstation-driven local browser Setup UI for clean Debian 13 Basic-profile installation and first-admin bootstrap: implemented. The guarded single-node Euryphos application update is also implemented. Existing-deployment repair/reinstall, expansion, arbitrary reconfiguration, node/topology changes and multi-node lifecycle operations remain unavailable.
- Remote NATS install/configuration and Master connection: NATS not yet integrated in Go code or installer.
- External SQL Server backend: not implemented; customer installation remains future option.
- Private service CA, node CSR enrollment, mTLS enforcement, certificate rotation/revocation: architecture specified, not implemented.
- Existing agent HTTP polling remains the only working connection protocol; persistent NATS transport is not implemented.

---



## 20. Setup lifecycle workflow and persistent Main Server Maintenance

### Product boundary

There are three distinct areas. Setup is not just a first-install form, and it is not the ongoing maintenance interface.

1. **Setup UI — deployment lifecycle, invoked on demand.** Used for initial installation, reinstall/repair, deployment expansion, topology/configuration changes, and coordinated upgrades of Euryphos server components. It runs only for the selected operation and exits after completion.
2. **Main Server → Maintenance — persistent operations.** Served continuously by the always-running Main Server. It provides ongoing server administration and issues a secure one-time handoff code when the operator needs to pair a locally started Setup session with this Master.
3. **Main Console — fleet operations.** Device inventory, groups, policies, jobs, endpoint status/performance and fleet audit remain focused on managing the customer's computers.

Do not build a second always-running Setup/Maintenance daemon. Do not put server administration into endpoint pages. Setup is an on-demand workflow; Maintenance is a persistent area of the Main Server.

### Setup UI — deployment lifecycle

Setup must be available for these lifecycle scenarios:

**Initial installation**
- Select Basic or Custom deployment.
- Configure supported role placement for Master, Database and NATS.
- Configure local or remote hosts, FQDN/IP, ports, data paths, listeners and trust configuration.
- Import customer certificates or generate an internal Euryphos service CA and initial role certificates.
- Validate DNS, network reachability, service endpoints, certificate chains, SAN/EKU and version compatibility.
- Create the first primary server administrator only after the initial server configuration is validated.
- Install/start the selected Euryphos-managed components and provide the Main Console and Server → Maintenance addresses.

**Reinstall or repair**
- Reinstall/repair one component or the server stack without automatically erasing its configuration, certificates, database or administrator accounts.
- Detect existing installations, record the current versions and component roles, and present exactly what will be replaced.
- Back up configuration, certificate metadata/material (securely), database and any component state affected by the operation.
- Distinguish application reinstall from clean deployment reset/data purge. Destructive reset requires a separate explicit confirmation and backup warning.
- Preserve user accounts, sessions where compatible, device identities, inventory, jobs, audit and customer settings unless the operator explicitly chooses a supported reset operation.

**Expansion and cluster changes**
- Add or remove supported Master instances, NATS nodes or other Euryphos-managed server components.
- Expand a NATS cluster or change supported node membership and connection routes.
- Change role placement, endpoints, listeners, network settings and service trust relationships.
- Validate cluster membership, unique node identity/certificate, connectivity, authorization, version compatibility, capacity prerequisites and health before committing changes.
- Show which services and agents may experience reconnection or interruption. Do not promise session migration or zero downtime unless the particular topology has been tested to provide it.
- For an unsupported role/topology (for example, external SQL Server before the adapter ships), fail clearly before changing the deployment.

**Configuration changes**
- Allow supported changes to current deployment configuration, including role endpoints, cluster topology, service ports, trusted CA roots and component settings.
- Distinguish application settings that can safely be changed in Main Server → Maintenance from deployment/bootstrap configuration that changes how components connect or trust each other.
- Require a pre-change snapshot, validation, explicit review and rollback path for topology, network, trust-root or persistent storage changes.

**Coordinated server component upgrades**
- Setup is the deployment-level workflow for upgrading Euryphos server components, individually or as a coordinated compatible set. This includes the Master application, NATS integration/broker where Euryphos manages its version, server-side APIs/web assets, database adapter/schema and other Euryphos-managed server components as they are implemented.
- Read the current deployment manifest and component versions; compare them with the selected release's compatibility matrix and upgrade prerequisites.
- Identify dependency ordering, schema changes, certificate/configuration format changes, required backups, expected downtime, rollback limits and agent reconnection impact.
- Stage downloads/packages and verify authenticity/integrity before service interruption.
- Create and verify backups before any irreversible state/schema transition.
- Upgrade components in a defined order, coordinate schema/application compatibility, start/reload only affected services, then run health checks and cross-component TLS/connectivity tests.
- Do not allow unsupported mixed-version combinations. Where a rolling upgrade is supported, state that explicitly; otherwise use a controlled maintenance window and coordinated restart.
- Keep the previous component versions and configuration available for rollback when schema compatibility permits. If a migration is irreversible, disclose the boundary and require a verified recoverable backup before proceeding.
- A failed health check must stop further rollout and invoke the planned rollback/recovery path; never report success based only on a process starting.

Customer-managed external database engine upgrades are controlled by the customer and the database vendor. Setup may detect/report supported engine and schema compatibility and coordinate Euryphos-owned adapter/schema changes only when implemented, but it must not silently upgrade or patch a customer's SQL Server installation. Similarly, any third-party service not installed/managed by Euryphos remains customer-controlled unless an explicit supported management integration is developed.

### Invocation, lifetime and security

- Initial Setup is launched by the installer or explicitly by a host administrator. For an existing Master, an authorized Maintenance administrator issues a short-lived Setup handoff code under **Deployment**; the operator starts Setup on the workstation and redeems the code after verifying the SSH host key.
- The handoff is a scoped pairing mechanism, not remote workstation process launch. Maintenance remains the persistent service; Setup is not a permanent daemon.
- Setup listener should default to loopback-only (proposed 127.0.0.1:8090) and be accessed through the local console or SSH port forwarding. Do not expose an unauthenticated setup listener to the public internet.
- Require host-level authorization for operations that replace binaries, change service topology, modify trust roots, or alter persistent storage. A Main Server session alone must not grant arbitrary operating-system command execution.
- The browser-facing Setup process must not run as root. Use a narrowly scoped privileged helper/installer executor with a strict operation allowlist; validate operation schemas, component IDs, file paths, service names, certificate roles and requested target versions. Never provide arbitrary shell execution.
- Stop and disable the temporary listener after the lifecycle operation succeeds, fails safely or is cancelled. Preserve an auditable operation record in Main Server maintenance history.
- For interrupted/retried operations, persist a durable lifecycle state/journal so the operator can see which steps completed and safely resume or roll back; do not blindly repeat non-idempotent schema migrations or node enrollment.

### Main Server → Maintenance — always running

Ongoing server-side administration belongs in a persistent **Server → Maintenance** area served by the Main Server. It remains available after installation and does not require Setup for routine tasks.

Include:
- **Certificates:** inventory and inspect certificate role, issuer, fingerprint, SAN/EKU, expiry and trust status; upload/replace certificates and chains; generate renewal CSRs; initiate renewal/rotation; validate changes; stage files atomically; reload only the affected service; verify connectivity; and roll back if checks fail. Never display or export private keys. Routine leaf renewal/replacement belongs here; changes to deployment trust architecture or CA roots may trigger a Setup lifecycle workflow.
- **Administrator accounts:** create/disable ongoing administrator and enrollment-only accounts, manage roles and permissions, and reset administrator passwords. First-primary-admin bootstrap creation is handled by Setup only during new installation.
- **Password recovery:** provide authenticated admin-driven resets when an authorized administrator is available. Retain a host-administrator/root break-glass recovery method if the Main Server UI cannot be authenticated or reached. A forgotten password must not require reinstalling or changing the deployment.
- **Server services:** view component health and approved start/stop/restart/reload controls for Euryphos-managed services, with confirmations and audit records.
- **Database operations:** connectivity/health, backups, restore, retention, integrity checks, optimize/checkpoint, maintenance status and safe storage management.
- **Server configuration:** ordinary application-level settings, operational limits and status. Bootstrap connection secrets and private key material remain in protected host configuration/secret storage, not ordinary application settings.
- **Deployment operations:** display the current deployment manifest, nodes, component versions and compatibility/health status. Provide explicit launch actions for Setup when reinstall, repair, expansion, topology changes or coordinated upgrades are needed.
- **Audit:** log administrator account changes, password resets, certificate operations, configuration changes, service operations, backup/restore and lifecycle orchestration.

This is server-management functionality, not device management. It belongs in the persistent Main Server UI under a dedicated Server → Maintenance/Deployment navigation group, separate from Devices, Groups and Jobs.

### Main Console — fleet operations only

The normal fleet area remains responsible for:
- Device inventory, discovery, identity and lifecycle.
- Device groups, targeting, policies and configuration assignment.
- Fleet jobs, approvals, command dispatch, execution results and verification.
- Endpoint heartbeat, online/offline status and performance telemetry.
- Fleet and device audit/reporting.

Do not put server service controls, database maintenance or administrator password reset forms on Devices, Groups or Jobs pages. The fleet UI and Server → Maintenance area may share the authenticated Main Server application, but must use explicit authorization checks and distinct routes/pages.

### Certificate and service-trust workflows

During initial installation or a deployment-level trust change in Setup, the operator chooses either customer-provided PKI or a generated Euryphos internal service CA.

**Import customer PKI:**
- Import the CA/public certificate chain and the role certificate chain.
- Prefer generating each service private key on its destination host and creating a CSR there. Submit the CSR for signing and import the signed leaf certificate plus issuer chain.
- Support PEM certificate/chain and private-key handling as the first format. Additional formats can be added only with secure passphrase handling.
- If an existing private key must be imported, accept it only through a protected upload path, never echo/log/display key bytes, write it with strict ownership/modes, and clear temporary buffers/files. Do not distribute a customer CA private key to service nodes.

**Generate internal Euryphos service CA:**
- Use an offline root CA plus a distinct online issuing intermediate. Create and retain the root private key on an administrator-controlled offline workstation or HSM-backed trust authority; install only the root public certificate on the Master.
- Generate the intermediate private key on the Master and protect it root-only for use by a fixed-purpose host signer; the Main Server process cannot read it.
- Generate each service's private key locally and issue a unique leaf certificate with role-specific EKU, DNS/IP SANs and the deployment/node-bound URI SAN where required.
- Distribute only the CA public certificate and each service's own leaf certificate.
- Never share one leaf certificate/private key between Master, NATS or other services.
- Show root/intermediate and leaf fingerprints, issuers, SANs, EKUs and expiration in the Setup review summary. Warn that every participant must trust the public CA chain; the root private key remains offline.
- Establish expiry monitoring, renewal, rotation, revocation and audit as persistent Server → Maintenance functions.

Separate certificate purposes:
- Public/browser HTTPS certificate.
- Internal service CA and service-role certificates (Master↔NATS, NATS cluster, external database server trust).
- Agent/device identity CA and per-device certificates.
- Server public data-encryption certificate used to wrap agent telemetry file keys.

Master↔NATS connections require mTLS plus NATS authentication and subject-level authorization. NATS cluster routes require their own mTLS configuration. Master↔SQL Server uses TLS with server certificate/hostname validation and separate least-privilege DB authentication; do not assume the normal SQL Server TDS client-authentication model is identical to NATS mTLS. Never bypass certificate verification or trust arbitrary self-signed peers. A certificate issued by the internal CA must not imply unrestricted message permissions.

Initial certificate generation/import and trust topology changes belong in Setup. Routine leaf certificate expiry monitoring and renewal/replacement belong in Server → Maintenance. A CA replacement or trust-root topology migration may require launching a reviewed Setup lifecycle operation.

### Admin bootstrap and account lifecycle

- Workstation Setup creates the first primary administrator only during a new installation, after the Master passes its health check and the users table is empty.
- Bootstrap creation closes permanently after the first successful primary-admin creation. The Main Server has no hosted `/setup` page; its bootstrap API rejects non-loopback callers.
- Setup is not used for routine administrator creation, role changes, enablement or password resets.
- Maintenance → Accounts now exposes authenticated account creation, administrator/enroller role changes, enable/disable and administrator-driven password reset. Maintenance also exposes a self-service password-change screen for a signed-in administrator.
- The primary administrator cannot be disabled or demoted. Active administrator safeguards remain in force. Role/password/disable mutations revoke target sessions, and account creation/role/enable/disable/reset events are audited. Self-service password change requires the current password and a new password of at least 15 characters; it updates the Argon2id verifier, revokes every active session, clears the current browser cookies and writes a success audit event. Incorrect current-password attempts are audited; password-change requests require the signed-in session and CSRF proof.
- The host-root break-glass password-reset path is the installer `reset-password` action, which invokes the server's `reset-primary-password` CLI. It is the supported browser-independent recovery path; it does not stop/restart the server or remove customer data.
- Authenticated self-service password change is implemented at `POST /api/v1/auth/password` and in Maintenance → Change my password. There is no email/SMS/identity-provider reset channel; the login page directs a locked-out primary administrator to the host-root installer `reset-password` action. Do not expose an unauthenticated web reset endpoint.
- Reinstall/upgrade/expansion must preserve existing administrator accounts and credentials unless the operator explicitly selects a separately reviewed destructive reset. Setup must not silently create a second primary administrator.

### Typical Setup lifecycle flow

1. Host administrator invokes Setup from the installer or Server → Maintenance.
2. Setup reads the current deployment manifest and identifies current versions, roles, nodes, endpoints, certificate trust and health.
3. Operator selects the task: install, reinstall/repair, expand, remove/replace a node, reconfigure, upgrade one component, or coordinated upgrade.
4. Setup validates platform support, compatibility, resources, network paths, certificates, database capabilities and prerequisites.
5. Setup presents exact changes, dependencies, backup plan, outage/reconnect impact, rollback limits and unsupported selections.
6. Operator approves the operation; Setup snapshots relevant configuration/state and verifies required backups.
7. Setup stages and applies changes in a controlled order, verifying each stage before proceeding.
8. Setup performs cross-component health/TLS/connectivity/version checks. On failure it stops rollout and executes the defined rollback/recovery plan.
9. Setup writes the final deployment manifest and operation audit, then closes its temporary listener.
10. Main Server → Maintenance displays the updated deployment status and component versions.

### Current implementation status and migration constraints

- The Main Server now has a distinct Maintenance navigation area and landing page. Account administration and the audit-log link are separated from fleet navigation.
- Maintenance → Accounts supports account listing/creation, administrator/enroller role change, enable/disable and admin-driven password reset. Primary-account and active-admin safeguards, session revocation and audit writes are enforced server-side.
- The workstation-driven Setup UI remains an on-demand local application. Its existing-deployment single-node Euryphos application-update workflow and durable journal are implemented. Main Server → Maintenance now issues a five-minute single-use handoff code; the operator starts Setup locally, connects to the Master over host-key-verified SSH, then redeems the code through an SSH direct-tcpip connection to the Master API loopback listener. The handoff is audited and binds the deployment/Master identity. The server does not start a workstation process.
- The root/installer `reset-password` action is the break-glass route for a forgotten primary password or unavailable browser session, and its command is shown on the login page. Self-service password change and administrator-driven resets are implemented for authenticated accounts.
- The Maintenance area now includes SQLite database status, integrity/foreign-key checks, optimize/passive checkpoint, verified manual backups, host-side restore, validated operational settings, a read-only deployment manifest view, filtered Maintenance audit and read-only leaf-certificate and CA trust-hierarchy inventories (merged PRs #9 and #10). Certificate issuance/renewal/replacement/rotation/revocation, CA root/intermediate lifecycle and privileged systemd controls remain outstanding. The secure Maintenance-to-Setup one-time workstation handoff is implemented; automatic process launch on the workstation is intentionally not provided.
- Existing first-admin and password recovery mechanisms must not be removed until replacements are tested and an upgrade-safe transition is available. Prevent administrator lockout.
- Do not leave the workstation Setup process/listener running after a lifecycle operation completes. A subsequent operation requires explicit authorized invocation.
- NATS connection tier and external database support remain unimplemented; Setup must not offer a role or engine as operational until its corresponding runtime integration is implemented and qualified.


---

## 21. Documentation authority and consolidated implementation backlog

The repository documentation has three distinct jobs:

- `README.md`: short public-facing overview, product boundaries, architecture direction and current limitations.
- `docs/PROJECT_HANDOFF.md`: canonical detailed continuation context, source map, architecture decisions, API behavior, current implementation facts and engineering constraints.
- `docs/IMPLEMENTATION_BACKLOG.md`: consolidated outstanding implementation inventory, dependency-oriented sequencing and acceptance criteria. This is not yet the owner's final phased implementation plan.

### Final product boundary: Setup, Maintenance and Main Console

These responsibilities are intentionally separate and this section supersedes any earlier wording in this handoff that conflates them:

1. **Setup — deployment lifecycle, invoked on demand.** Initial install, reinstall/repair, expansion, component placement, topology and deployment configuration changes, trust topology changes, and coordinated upgrades of Euryphos-managed server components. It performs a selected lifecycle operation and exits. It is not a permanent daemon or day-to-day maintenance UI.
2. **Main Server → Maintenance — persistent server operations.** Always available as part of the running Main Server. It handles ongoing server administrator account creation/disablement/role changes, password resets and recovery, certificate inventory and routine leaf renewal/replacement, service health and approved controls, database maintenance/backup/restore, operational settings, audit, deployment status and issuance of an explicit local Setup handoff code. The operator starts Setup on the workstation; the Master does not launch it remotely. Retain a host-administrator break-glass recovery path.
3. **Main Console — fleet operations.** Endpoint inventory, discovery, groups, policies, jobs, device status, performance and fleet reporting. Do not put server administration or server service/database controls in endpoint workflows.

The first primary administrator is created only during initial Setup, after deployment configuration is validated and only while no primary administrator exists. Bootstrap closes after success. Ongoing account administration and password reset/recovery belong in Main Server → Maintenance, not Setup and not fleet pages. Aggregate expiry/trust attention counts from P1.6.4d are implemented in merged PR #11. Proactive email/SMS/webhook notifications and approval-bound renewal/replacement operations remain outstanding. Existing routes and CLI recovery must remain until their replacements have passed fresh-install, upgrade and recovery tests.

### Setup lifecycle scope

Setup is a temporary workflow started by the initial installer or explicitly by an authorized host operator. For an existing Master, Main Server → Maintenance issues a one-time handoff code that pairs a locally started Setup session to that deployment over verified SSH. Setup must support the following as their underlying component integrations become available:

- Basic all-in-one and supported Custom role placement; colocating roles remains valid.
- Initial install, reinstall, repair and replacement of Euryphos-managed components.
- Adding/removing nodes and expanding supported Master/NATS deployments.
- Changing endpoints, role placement, listeners, ports, data paths and deployment trust.
- Coordinated upgrade of Euryphos-managed Master, NATS integration/broker, API/web assets and Euryphos-owned schema/adapter components.
- Compatibility and resource checks, pre-change snapshots/backups, review/approval, staged operations, health checks, durable progress and rollback/recovery.
- Customer PKI import or Euryphos private service CA generation, initial role certificate provisioning and trust topology changes.

A feature/topology must not be selectable until its component runtime, installer, health check, upgrade/rollback contract and tests exist. Remote hosts are separately provisioned through an explicit host-local role installer or approved workflow; Setup must not silently SSH into them or copy private keys. Customer-managed database engine upgrades remain the customer's responsibility.

### Implementation backlog is authoritative for remaining work

See [IMPLEMENTATION_BACKLOG.md](IMPLEMENTATION_BACKLOG.md). It consolidates the outstanding work across:
- Lifecycle contracts, deployment manifest, privilege boundaries and Setup invocation.
- Setup UI and initial administrator bootstrap.
- Persistent Main Server Maintenance and safe transition of existing account/recovery functions.
- PKI, certificate upload/generation, service identity, TLS/mTLS and renewal.
- NATS runtime and agent persistent connectivity.
- SQLite maintenance, retention/archive and backup/restore.
- External SQL Server backend, distributed Master/HA and cluster operations.
- Agent durable local state, endpoint identity, least privilege and platform installers.
- Job safety, patch/software/configuration management and telemetry/performance UI.
- RBAC/MFA/SSO, security review, scale, failover and disaster-recovery qualification.

The suggested sequence in the backlog is dependency-oriented only. The project owner will later create a concrete phase plan with scope, testable deliverables and acceptance gates. Keep each implementation increment small enough to build, test and review independently.

### Milestone-based development and continuation rules

The default work unit for Euryphos is a complete milestone, not a single small task.

- Read this handoff and `docs/IMPLEMENTATION_BACKLOG.md` before starting a milestone. Select the next dependency-ready scope and record its objective, included work, exclusions, dependencies, acceptance criteria, validation matrix and external prerequisites in the backlog.
- Batch related code, tests, CI guards, installer/package changes and documentation into one milestone branch and normally one consolidated pull request. Split work only for a real dependency, safety, ownership or reviewability reason.
- Continue automatically through routine subtasks within that approved scope. Do not ask the owner to approve every file, test or minor implementation decision. Pause for material product-direction choices, credentials/access, live/destructive authorization, unresolved safety ambiguity or an external prerequisite.
- Run focused checks while implementing and the full required CI once against the final PR head. Avoid repeated full CI cycles for isolated edits unless required by a failed check or repository policy.
- At milestone completion, update README (short summary), implementation backlog (status and next scope) and this handoff (technical detail, exact commits/CI evidence and continuation instructions) together.
- Maintain separate evidence states: planned, implemented, unit/integration tests passed, GitHub CI passed, disposable-target qualified, and production-ready. CI is not real-host qualification; do not promote one state into another.
- Prefer one milestone PR with several coherent commits over a stream of tiny PRs. Preserve traceability and rollback; never combine unrelated features merely to reduce PR count.
- Continue to the next unambiguous milestone after closing the current one. Do not wait for another prompt between ordinary milestones unless the next scope requires an owner decision or external access.
- Throughput does not override project constraints: Go-first implementation, SQLite, Debian 13 Proxmox CT as the initial server target, no Docker Compose requirement, no host OS/package upgrades, least privilege, explicit approvals, data preservation and fail-closed recovery.

P1.6.4.5 is implemented and merged in [PR #27](https://github.com/gitarman94/Euryphos/pull/27), commit `9e0b2a93dd34e42efdd9fce3553531427e3900aa`; CI run [#46767560420](https://github.com/gitarman94/Euryphos/actions/runs/46767560420) passed. It adds bounded CRL generation signed by the online issuing intermediate and explicit leaf revocation checks against a supplied current CRL. It does not change existing runtime certificate validation.

P1.6.4.6 implementation in [PR #30](https://github.com/gitarman94/Euryphos/pull/30) adds `internal/pki/protected_crl_linux.go` with a fixed `/etc/euryphos/pki/trust/intermediate.crl.pem` path, strict root ownership/mode validation, bounded no-follow reads, same-directory atomic inode replacement, file and directory fsync, issuer/signature/freshness validation, and monotonic CRL numbers. The root-only `euryphos-pki` operations `ensure-crl`, `inspect-crl`, and `revoke-certificates` create an initial empty CRL, return public metadata, append serials without removing existing revocations, and refresh an expired but signature-valid CRL with a higher number while preserving every revoked entry. Runtime validation remains strict-current; the separate update inspector is only for controlled recovery and never accepts stale identities. `internal/pki/revocation_identity.go` adds `ValidateIdentityCertificateWithCRL`. `configure-nats` and `activate-master-nats` now require a current CRL and reject revoked server or client identities. The Setup SSH helper allowlist includes only these named operations. A missing CRL deliberately blocks NATS configuration/activation; initialize one after CA installation before using those flows. No browser/customer-PKI runtime behavior is changed in PR #30. PR #31 extends `GET /api/v1/maintenance/certificates` with `crl_status` and renders an Internal CA revocation list panel under Main Server → Maintenance → Certificates. Public fields include current/stale/not-initialized/invalid/unavailable status, issuer subject, CRL number, thisUpdate, nextUpdate and revoked count. The API does not return CRL bytes, private keys or sensitive filesystem paths. Tests cover missing CRL, current CRL, corrupt CRL, missing issuer and private-key non-disclosure. Both PRs passed full CI: [#46769305930](https://github.com/gitarman94/Euryphos/actions/runs/46769305930) and [#46769782798](https://github.com/gitarman94/Euryphos/actions/runs/46769782798). P1.6.4.6 browser HTTPS enforcement merged in PR #32 at `505ecb6fab494723ca10d5acee22d3259370526c`; full CI passed in [run #46771105052](https://github.com/gitarman94/Euryphos/actions/runs/46771105052). Issue [#28](https://github.com/gitarman94/Euryphos/issues/28) is closed for code completion; the separate disposable Debian 13/systemd qualification is still open. PR #32 adds and merges browser HTTPS startup enforcement in `cmd/euryphos-server/tls_runtime_linux.go`. After the existing explicit certificate/key/trust/SAN validation succeeds, the loader checks whether the browser leaf issuer is the reserved Euryphos intermediate identity and whether the direct issuer certificate exactly matches the installed intermediate. If it does, a current signature-valid CRL is mandatory and `ValidateIdentityCertificateWithCRL` rejects revoked leaves. Missing issuer chain, missing CRL, stale CRL, invalid signature or revoked leaf fails startup. A customer-PKI chain with a different direct issuer remains on the existing explicit trust/identity path; matching subject text alone is not enough to classify it as Euryphos-issued. Tests cover missing/current/revoked/stale CRLs and customer-PKI compatibility. No arbitrary network CRL fetching or OCSP is added. Disposable Debian 13/systemd qualification remains outstanding. P1.6.4.4g's actual systemd/broker/restart/SSH/reboot failure matrix still requires a disposable Debian 13/systemd target and remains unqualified until run there.

### Documentation and implementation discipline

- Keep this handoff synchronized with actual code, CI and deployment behavior.
- Do not describe planned Setup, Maintenance, PKI, NATS, SQL Server, retention, telemetry or agent functionality as implemented.
- Do not remove transitional administrator bootstrap or password-reset routes until their replacement and upgrade path are tested.
- The Euryphos product is intended to be 100% free. Optional infrastructure/database software may be separately licensed by its vendor/customer; do not introduce Euryphos per-device, per-server, per-connection or feature licensing fees.
- Use the backlog as the source for future phase planning rather than creating another overlapping roadmap document.


---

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

It binds to `127.0.0.1:0`, prints the random local URL, and opens the default browser. Use `--no-browser` to suppress automatic browser launch. The app only accepts loopback peers and requires a random per-run header token for its local API. It does not listen on a network interface and does not require the remote server to host a GUI.

### Initial remote connection

- Operator enters target hostname/IP, SSH port, SSH username and one of password, workstation private-key file or SSH agent authentication.
- SSH usernames accept UPN/down-level AD-style forms such as `user@domain` and `DOMAIN\\user` when the remote sshd/PAM policy is configured to authenticate them.
- GSSAPI/Kerberos and Microsoft Entra/Azure-specific SSH authentication are not integrated in this first build. Do not claim federation support based only on accepting a domain-qualified username.
- On unknown host key, Setup displays its SHA-256 fingerprint and requires the operator to verify it via the remote console or another trusted channel before trusting it. Accepted key is added to the workstation's `~/.ssh/known_hosts`; changed/mismatched existing keys fail closed.
- Inspects `/etc/os-release`, architecture, systemd, apt and root privilege. Current supported target is Debian 13, and the account must be root or have non-interactive sudo to root.
- Measures CPU using the visible cgroup quota where available, memory using the cgroup limit where exposed (otherwise labels it as visible system memory), and total/free capacity on the `/var/lib` filesystem. It surfaces the same CPU, RAM and disk baselines used by the installer; undersized resources warn but do not automatically block a small test deployment.
- Checks TCP 80 (Agent/API) and TCP 8080 (web UI) from the target's listening sockets. Either occupied port blocks Setup before install mutation.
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

The UI currently offers an executable Basic profile only: **Master + embedded SQLite on the connected Debian 13 host**. The Custom selector is disabled, not merely blocked at the final install button, because NATS, remote SQL Server, multiple Master and multi-node installer/rollback paths do not exist yet. Do not describe NATS as installed by Basic.

After the operator approves the reviewed plan, the workstation controller:
1. Transfers the exact installer bytes held by the plan over the authenticated SSH session to a uniquely scoped temporary file.
2. Runs those bytes on the target with `EURYPHOS_SOURCE_BUILD=1` and the reviewed `EURYPHOS_SOURCE_SHA`, as root or with `sudo -n`.
3. Collects remote output and checks `http://127.0.0.1:80/api/health` from the target over SSH after install.
4. Uses the installer's existing local manifest creation path. Master manifest default remains `/var/lib/euryphos/deployment/manifest.json`.

The local controller requires workstation and remote host connectivity to GitHub and Debian package repositories for this source-build workflow. A packaged signed workstation binary and offline artifact bundle are future release work.

### First primary administrator creation

The Main Server-hosted `GET /setup` page and `/assets/setup.js` route have been removed. After the Master health check succeeds, the workstation Setup UI asks for the first primary administrator and posts the JSON request through SSH to the Master localhost endpoint `http://127.0.0.1:80/api/v1/auth/setup`. The request body is streamed to remote `curl` stdin; the password is not placed in the shell command, persisted in the manifest or stored in remote config.

The server-side `POST /api/v1/auth/setup` endpoint now rejects non-loopback source addresses. It still checks that no administrator exists and uses the existing password validation/hash/audit behavior. Login UI for an uninitialized server explains that initial Setup must be run from the workstation.

Ongoing account creation, role/enablement changes and administrator-driven password resets are provided under Main Server → Maintenance → Accounts. The login page directs a locked-out primary administrator to the root installer `reset-password` path; signed-in administrators can change their own passwords in Maintenance. Database maintenance/backup/restore, validated operational settings, read-only deployment status and Maintenance audit filtering are available for the current SQLite Master. Do not confuse first-admin bootstrap with ongoing account administration.

### TLS/certificates and limitations

- No HTTPS Master URL is needed to bootstrap a blank target. SSH encrypts the workstation-to-host connection before Euryphos is present.
- The Main Server now has an opt-in HTTPS listener for the browser console and same-origin browser API. It consumes the provisioned Master browser certificate from protected storage; HTTPS is disabled by default and does not secure the legacy agent/Setup HTTP API.
- Customer certificate import and Euryphos two-tier CA provisioning for the Master browser identity, plus typed internal-service CSR/import/issuance workflows, are implemented. Certificate inventory/expiry monitoring in Maintenance, leaf replacement/rotation/revocation, endpoint mTLS, internal-service/NATS mTLS and agent secure enrollment remain unimplemented.
- Custom topology layout, node addition/removal, remote SQL Server, NATS, multi-Master, Windows remoting and coordinated multi-node upgrades remain unimplemented. The private persistent Setup operation journal is implemented (schema v4); distributed operation records and execution remain gated by later P2/P3 prerequisites.
- Existing-cluster Setup now supports the bounded single-node Debian 13 + embedded SQLite upgrade lifecycle through a separate approved workflow; it still refuses to route an existing deployment through the clean-install path. Unsupported repair, arbitrary reconfiguration, component placement, node/topology changes and multi-node actions remain blocked.
- `scripts/cluster-update.sh` is an interim CLI helper for an already-running single Master. It retrieves the manifest using the Master HTTPS API, so it requires a valid, workstation-trusted HTTPS certificate. It is not the clean-install bootstrap path, and it is not a multi-node updater.

### Current validation and remaining P1.5 gates

The Basic single-node P1.2 installation path remains implemented: measured CPU/RAM/disk, required-port and GitHub facts; isolated APT repository preflight; SHA-256-bound plan/review; one-time approval; execution of the pinned installer bytes; health verification; and first-primary-admin bootstrap. The existing-deployment P1.5 path now adds the saved-review/typed-approval workflow, signed release verification, protected staging, inactive publication, final recovery snapshot/off-host verification, one-shot activation, compensating rollback, terminal receipt journaling, read-only interruption inspection and typed journal-only reconciliation.

Full CI for the activation/reconciliation implementation passed at commit `8ebf2f4362d0a4d48d42008d4cf65e4590cd3a77` ([run 46550629857](https://github.com/gitarman94/Euryphos/actions/runs/46550629857)). It runs `go test ./...`, `go vet ./...`, embedded Bash syntax and approval-order guards, Linux release packaging/provenance checks, server/Setup builds and Windows/macOS Setup cross-compilation.

Remaining gates:
1. **Real signed release:** no production Euryphos tag or GitHub Release exists. Create one only after explicit owner approval, then verify both architecture assets, `SHA256SUMS` and SLSA attestations.
2. **Real Debian 13 qualification:** run on disposable amd64 and arm64 systemd/SQLite hosts. Inject stop/start, link switch, unit replacement, daemon-reload, API/UI health, database restore, SSH loss, Setup termination and disk-full failures. Verify exact original service state and data recovery. CI tests do not replace this drill.
3. **Maintenance-to-Setup pairing:** implemented as a five-minute single-use code, hash-only SQLite storage, loopback-only redemption via the verified SSH channel, deployment identity matching and audit. The operator starts Setup locally; remote arbitrary process execution and reusable credentials remain prohibited.
4. **P1.5.5 multi-node lifecycle:** keep Custom/multi-node, node addition/removal, distributed upgrades, multi-Master, NATS and external SQL Server disabled until P2/P3 service identity/internal mTLS, messaging, database abstraction, component installers, remote authorization, dependency ordering, health and rollback contracts are implemented and qualified.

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

Dependency-gated items are still open: certificate issuance/renewal/replacement/rotation/revocation, CA root/intermediate rotation and recovery, agent/service mTLS, NATS runtime and privileged systemd start/stop/restart (requires a constrained host helper and service allowlist), and unsupported repair/reinstall/reconfigure, node and multi-node lifecycle actions. Read-only leaf and CA hierarchy inventories are implemented in merged PRs #9 and #10. The single-node Euryphos application-update transaction and one-time Maintenance-to-Setup handoff are implemented. Scheduled maintenance/retention/archive belongs to P4. The absence of email/SMS reset remains deliberate: the login page explains the host-root installer reset; no unauthenticated reset endpoint is exposed.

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

When SSH preflight detects an existing Euryphos installation, Setup offers **Inspect existing deployment**. It reads only the fixed path `/var/lib/euryphos/deployment/manifest.json` through the already verified SSH connection; the path and command are constants, not user-controlled shell input. This does not use the Master HTTPS endpoint and does not modify the remote host.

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
- the local Master health endpoint at `http://127.0.0.1:80/api/health`;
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
- The redemption endpoint refuses non-loopback peers. Workstation Setup uses the already-verified SSH connection's direct-tcpip channel to request the Master API at 127.0.0.1:80; it does not make a public API call or execute a remote shell command for the handoff.
- Redemption is atomic, single-use and audited. Setup first reads the deployment manifest over the same SSH connection, then checks that the redeemed deployment and Master node IDs match. Setup retains only paired deployment metadata and the SSH fingerprint; it never stores the handoff code.
- The operator starts Setup locally. The Main Server does not remotely launch a workstation process, browser-to-local arbitrary process execution is not exposed, and no SSH password/private key is carried in the handoff.
- Tests cover hash-only persistence, public/LAN rejection, expiry, replay rejection, audit records and local code-format validation.

### Remaining P1.5 work

The source implementation is in place for the supported single-node activation and reconciliation path, but P1.5 is **not production-qualified or fully closed**:

- **Product update/recovery drill:** no disposable Debian 13 systemd/SQLite target has completed an end-to-end Euryphos application update with destructive failure injection. Test service stop/start, release link, systemd unit/daemon reload, API/UI health, SQLite integrity/restore, SSH loss, Setup termination, disk-full and restart inspection/reconciliation. Verify exact Euryphos database/binary recovery and original service state. Do not update Debian or host packages in this drill.
- **Published Euryphos artifact check (later release task, not a coding gate):** the release workflow packages the Euryphos application, `SHA256SUMS` and provenance attestations. No public version has been published yet. Test the installer against a published Euryphos build when the product is ready for a normal release; this is not an operating-system update.
- **P2 service identity and TLS:** implement certificate lifecycle, HTTPS and verified internal service trust; leave TLS/mTLS-dependent topology unavailable until runtime and rollback checks pass.
- **P1.5.5 multi-node lifecycle:** node add/remove, distributed upgrades, Custom topology, multi-Master, NATS and external SQL Server remain disabled until P2/P3 service trust/internal mTLS, messaging, external database, component installer, remote authorization, dependency ordering, health and rollback prerequisites are delivered and qualified.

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
 -count=1 -v`. The separate disposable Debian 13 server-agent qualification remains required; verify browser HTTPS and Setup are unaffected. Do not enable the listener for a live fleet until this gate passes.
- Server HTTPS is enabled with `EURYPHOS_HTTPS_ENABLED=true`; the browser TLS listener serves both console and `/api/` routes using the Master browser HTTPS identity. The separate compatibility API listener defaults to `:80` and remains plaintext for legacy agent/Setup traffic. Keep it restricted to trusted networks until migration. Agent device certificates are now supported for API authentication when `agent_api_url` is configured; those requests omit bearer credentials and fail closed. The default remains on the legacy bearer path until the dedicated listener is explicitly configured after end-to-end qualification.
- The Linux agent service currently runs as root. Windows service installation/lifecycle is missing; macOS is future work. Encrypted agent segment storage, telemetry, NATS persistent agent transport, patch/software/configuration executors and signed self-update remain outstanding.
- Server platform work remains CI-validated but not target-certified. No published product release, real Linux/Windows server-agent vertical-slice qualification, RHEL-family runtime qualification, representative scale/HA test or disaster-recovery drill has passed.

Next: complete P5.1.3c3 disposable Debian 13 server-agent qualification. Verify valid mTLS succeeds; bearer-only, missing, wrong-device, pending, merged, expired and CRL-revoked identities fail; browser HTTPS and Setup remain unaffected. Do not enable the listener for a live fleet until this gate passes. Then implement Agent-side P5.1.3d1 renewal staging, P5.1.3d2 proof-of-possession activation, and P5.1.3d3 old-certificate revocation/CRL publication and recovery. Agent NATS/WSS transport is not an approved follow-on milestone. Do not begin it after these gates unless the owner separately approves it; direct HTTPS machine API communication is the confirmed direction.


## 1. Mission and product direction

Euryphos is an enterprise systems-management platform. It is intended to give authorized operators a detailed, searchable, current view of an organization's managed computers and servers, and to let them perform controlled changes across one device, selected devices, groups, or the wider fleet.

It is not just a patch dashboard or a remote shell. Its long-term responsibilities are:

- Inventory and visibility: hardware, operating system, software, services, network, configuration, security posture, certificates, sessions, and operational health.
- Fleet search: find devices using normalized hardware, OS, software/version, service, directory, configuration, patch, and security facts.
- Fleet operations: create authorized jobs against one endpoint, a static group, a dynamic group, or all eligible endpoints.
- Patch and software lifecycle: discover, approve, stage, deploy, verify, report, and where supported roll back updates and approved software.
- Configuration management: assign versioned desired-state policies, detect drift, remediate, and verify.
- Operational evidence: record who requested an action, which targets were resolved, when each endpoint received and executed it, the outcome, and verification evidence.

The governing product loop is:

**Discover → Normalize → Search → Target → Approve → Dispatch → Execute → Verify → Audit → Report**

A command being accepted, queued, dispatched, received, started, completed, and verified are different states. The UI must not claim success merely because a request was queued or a process returned exit code zero. Remote execution cannot be guaranteed to finish in milliseconds; the goal is immediate server acknowledgement, low-latency dispatch to connected clients, durable delivery to offline clients, and truthful per-device results.

### Product principles

1. Fleet-first: capabilities must work on one endpoint and scale to groups and the estate.
2. Inventory before automation: management decisions use timestamped and queryable facts.
3. Secure by default: administrator, device, command, package, and update identities are authenticated and authorized.
4. Safe operations: large changes require target previews, approval/maintenance controls, concurrency limits, and recovery policies.
5. Honest status: never invent, fabricate, or silently treat missing/stale/unsupported data as current.
6. Resilience: endpoints disconnect, machines sleep, server processes restart, and partial failures are expected.
7. Cross-platform consistency: expose common management concepts while using native platform mechanisms.
8. No unrestricted shell executor by default. Use typed actions with validation, authorization, audit, timeouts, and bounded output.

## 2. Non-negotiable project decisions

These decisions come from the project owner and must not be silently changed:

- **Implementation language:** Go. Do not introduce Python or Rust dependencies, helper services, installer runtimes, or build requirements.
- **Database:** Embedded SQLite is the default all-in-one option, using the pure-Go `modernc.org/sqlite` driver. Large deployments must be able to use a customer-provided network database engine on a separate host. Microsoft SQL Server is the leading external-backend candidate, subject to an explicit implementation decision and customer-provided installation/licensing. Do not treat SQLite as a network database or place its WAL file on a shared network filesystem. Do not reintroduce PostgreSQL or MariaDB without explicit approval.
- **Repository split:** server and endpoint agent remain separate repositories. The server repository must not contain the agent source or binary; the agent repository must not contain the server, admin UI, migrations, or a SQLite runtime.
- **Server deployment targets:** Debian 13 Proxmox LXC is the first implemented deployment target. The intended Linux server support matrix also includes RHEL 9/10 and compatible Rocky Linux/AlmaLinux systems through separate native deployment adapters. The current installer and Setup preflight are Debian-specific; do not claim Red Hat compatibility until its DNF/RPM/SELinux path is implemented and qualified.
- **Endpoint targets:** Linux distributions in the Arch, Debian, and Fedora families, Windows client/server, and a native macOS client in a later phase.
- **Keep the project compact:** avoid unnecessary files, duplicate documentation, speculative abstractions, and unrelated refactors. Add a new source file only when it creates a useful platform or responsibility boundary.
- **Performance matters:** bound request sizes, work concurrency, memory, database connections, inventory collection, and UI result sets. Do not load the whole fleet or repository into memory/context.
- **Preserve data and identity:** database-generated internal device IDs and the agent-facing UUID must remain distinct. Duplicate merges must preserve history and old agent-token continuity.
- **GPS:** must stay disabled by default and be locally controlled. A server policy must never override a local disabled state. Timezone collection is separate from GPS.
- **Product cost:** Euryphos is intended to be 100% free. Do not introduce per-device, per-server, per-connection, feature, broker, or database licensing fees for Euryphos itself. Customer-provided infrastructure and optional third-party products may have their own costs and licenses. Preserve all third-party and existing source-license obligations; do not misrepresent the license of code whose provenance has not been audited.

## 3. Repository ownership and source map

### Server repository: this project

- `cmd/euryphos-server/main.go` — current Go HTTP API, SQLite migration/queries, device, group, job, audit, and authentication logic. It is currently a large consolidated entry point; do not split it into many packages without a clear testability or ownership benefit.
- `cmd/euryphos-server/certificate_identity.go` — platform-independent, purpose-bound X.509 chain, SAN, EKU, validity and private-key-strength validation used by the HTTPS runtime.
- `cmd/euryphos-server/tls_runtime.go`, `tls_runtime_linux.go`, and `tls_runtime_other.go` — opt-in browser HTTPS configuration, protected Master identity loading on Linux, TLS listener routing and explicit unsupported-platform behavior.
- `cmd/euryphos-server/tls_runtime_test.go` and `tls_runtime_linux_test.go` — certificate, trust, protected-store, routing, HSTS and custom-port regression tests.
- `cmd/euryphos-server/maintenance_certificates_linux.go` and `maintenance_certificates_other.go` — read-only protected-slot leaf and CA hierarchy inventory for Linux, plus an explicit unsupported-platform response.
- `cmd/euryphos-server/maintenance_certificates_linux_test.go` — protected-store fixtures, four typed leaf slots, trusted-root/online-intermediate chain validation, metadata non-disclosure, expiry and configured-name mismatch tests.
- `cmd/euryphos-server/ui.go` — Go-served browser console and UI assets; browser API calls retain the configured same-origin HTTPS port, and Maintenance includes a Certificates view.
- `cmd/euryphos-server/main_test.go` — SQLite-backed server integration and regression tests.
- SQLite schema creation and compatibility upgrades are defined in `migrate()` and its helpers in `cmd/euryphos-server/main.go`. This is the single canonical schema source; there is no separate SQL migration file.
- `scripts/install.sh` — root-run Linux server installer/updater. It now has APT dependency handling for Debian 13 and a DNF/baseline SELinux file-context path for RHEL/Rocky/AlmaLinux 9/10 (P1.7.2.1, merged PR #39). Red Hat-family runtime qualification and first tagged RPM release publication remain open. Dedicated SELinux process confinement is merged in PR #41; it has not yet been exercised on a live target. The shared installer preserves configuration, backs up SQLite, verifies listeners, and rolls back failed activation.
- `deploy/euryphos.service` — native systemd unit for the unprivileged `euryphos` account, with only `CAP_NET_BIND_SERVICE` granted so the API can bind TCP 80 and the optional browser HTTPS listener can bind TCP 443.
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

Duplicate detection creates candidates; it never merges automatically. Strong match: normalized SMBIOS UUID. Fallback: serial number + manufacturer + model. Reject placeholder values such as unknown/OEM defaults. An administrator reviews candidates and explicitly chooses the canonical record.

A merge transfers relevant history, normalized child rows, memberships, and job associations; fills missing canonical scalar facts where appropriate; leaves a merged alias; and preserves old agent-token continuity by routing authenticated alias requests to the approved canonical device. Any change to merge semantics requires regression tests.

### Groups

Static groups have explicit membership. Dynamic groups use a bounded allowlist of typed fields and operators such as `eq`, `ne`, `contains`, `starts_with`, and `ends_with`, with `all` or `any` match semantics. Compile rules to parameterized SQL, never concatenate user-supplied SQL. Directory facts are normalized across Windows AD and Linux SSSD/realmd where available.

### Communication topology

The current agent checks in over authenticated HTTP requests and polls jobs; it does not yet use a persistent bidirectional message channel or broker. The protocol is an early contract, not a stable public API. The browser console and its same-origin browser API can use the opt-in HTTPS listener backed by the protected Master browser identity. HTTPS remains disabled by default. The separate HTTP API on TCP 80 remains for current agents and workstation Setup compatibility; it is not secured by browser HTTPS and must be restricted to trusted networks. P1.6.1 supplies purpose-bound X.509 validation primitives, and P1.6.4a wires the browser-server purpose into the listener. Endpoint mTLS policy, secure enrollment/bootstrap, enterprise CA/proxy lifecycle, retry/backoff, version negotiation, token rotation and replay protection remain open. Agent NATS transport is a proposal only, not an approved requirement.

## P1.6.4.4f — explicit NATS service activation and recovery (merged PR #20)

Merged into `main` at `efadde74c93d07b6b1de233088b8066d96656155` ([PR #20](https://github.com/gitarman94/Euryphos/pull/20)). Setup exposes distinct protected configuration, fingerprint-confirmed activation and recovery actions. Activation revalidates the Master client and NATS server identities, trust roots, exact rendered configuration, pinned NATS binary and systemd unit. It accepts only the expected disabled/inactive origin state, writes a root:nats 0640 durable journal with fsync/no-replace publication, starts NATS, proves the Master mTLS authorized publish/subscribe health probe, enables only after success, verifies enabled/active state and then removes the journal. Failure stops/disables NATS; an incomplete rollback retains the journal and the systemd pre-start guard blocks unattended startup. Recovery validates the journal and restores disabled/stopped state before removing it.

GitHub Actions validation passed on [run #46762469194](https://github.com/gitarman94/Euryphos/actions/runs/46762469194), including Go tests/vet, pinned NATS integration, release packaging, server/PKI builds and Setup cross-compilation. This is CI evidence only; isolated Debian 13/systemd ownership, activation and interruption qualification remains outstanding.

**Boundary:** PR #20 does not change `/etc/euryphos/euryphos.env`, set `EURYPHOS_NATS_ENABLED`, or restart the Master. The long-running Master NATS client remains separately opt-in and disabled by default. No business messaging, cluster routes, endpoint mTLS or secure enrollment are implemented.

## P1.6.4.4g — Setup-controlled Master NATS client activation and recovery (merged PR #23)

Implement a separate, operator-approved transaction for enabling the already-built Master NATS client after the local NATS broker has been configured and activated. Do not couple this to broker activation or installer execution.

Required behavior:
- Require explicit confirmation bound to the exact Master client certificate fingerprint, NATS server fingerprint, deployment/node identity and verified SSH target.
- Revalidate both role-specific certificate/key pairs, EKUs, SANs, trust roots, protected config and broker enabled/active state immediately before mutation.
- Capture the exact prior `EURYPHOS_NATS_ENABLED` setting and Euryphos service active/enabled state. Persist a root-only, fsynced pending journal before changing the environment file or restarting the service.
- Change only the Euryphos product environment setting; do not run OS package upgrades, change Debian/RHEL configuration, or restart unrelated services.
- Restart `euryphos.service` only within the explicit transaction. Verify the service is active, its API health reports `messaging=nats-mtls`, and a fresh authorized probe succeeds against the confirmed broker identity.
- On failure, restore the exact prior environment and service state, then verify the prior health state. Retain the journal and block unattended startup if rollback is incomplete.
- Provide read-only inspect and explicit recovery through Setup over the existing verified SSH channel. Recovery must never replay an uncertain activation automatically.
- Test successful enablement, invalid/mismatched fingerprints, unavailable broker, failed mTLS/ACL probe, service restart failure, SSH interruption, process termination and reboot recovery. Preserve the disabled-by-default behavior.

Merged into `main` in [PR #23](https://github.com/gitarman94/Euryphos/pull/23) at `47b3be9d7ae5a7a5af47f094fc768830b97fcc3a`, implementing [issue #22](https://github.com/gitarman94/Euryphos/issues/22). GitHub Actions run [#46765330861](https://github.com/gitarman94/Euryphos/actions/runs/46765330861) passed the full Go validation workflow. The merged source adds:
- `cmd/euryphos-pki/master_nats_activation.go`: root-only helper commands `activate-master-nats`, `inspect-master-nats` and `recover-master-nats`. Activation validates the exact NATS server and Master client certificate/key/trust identities, compares both operator-confirmed SHA-256 fingerprints, revalidates the rendered broker configuration and active broker, journals the prior environment and systemd state, changes only `EURYPHOS_NATS_ENABLED`, restarts only `euryphos.service`, checks API health for `messaging=nats-mtls`, and runs a fresh authorized NATS probe. Failure restores the exact prior environment and verifies disabled health; an incomplete rollback retains the journal.
- `cmd/euryphos-setup/pki_workflow.go` and `main.go`: local-token-protected activation, read-only inspection and explicit recovery routes, using the existing verified SSH channel and strict helper-operation allowlist.
- `cmd/euryphos-setup/ui.html`: separate Master-client controls and exact server/client fingerprint confirmations. Certificate issue/import flows prefill the Master client fingerprint when the Master client leaf is handled.
- `deploy/euryphos.service`: root-only `ExecStartPre` recovery guard for a pending Master-client activation journal.

**Current limitations / review gates:** CI passed, but it does not prove systemd transaction behavior on a real host. The unit tests cover environment parsing/preservation, strict journal validation (including malformed prior state), dual-fingerprint request validation, oversized request rejection, health URL validation and Setup helper allowlisting; the complete transaction failure-injection matrix remains to be added. In particular, verify journal recovery across a real reboot and confirm the pre-start guard restores the environment before the server process receives its EnvironmentFile. A disposable Debian 13/systemd qualification target is mandatory. The helper requires the Euryphos service to be active before activation; it preserves whether the unit is enabled or disabled. No live target has been changed.

**Disposable systemd qualification harness:** `scripts/qualify-master-nats-systemd.sh` exercises the actual `recover-master-nats --pre-start` helper through a temporary systemd unit. It creates a controlled pending journal, starts an isolated oneshot unit with the same `EnvironmentFile`/pre-start ordering, asserts that the launched process receives the restored `EURYPHOS_NATS_ENABLED=false` value, compares the complete restored environment bytes, and verifies journal cleanup. It does not stop or restart `euryphos.service`. Run only on a disposable Debian 13/systemd CT with the Euryphos helper installed:

```sh
sudo bash scripts/qualify-master-nats-systemd.sh
```

The harness temporarily replaces `/etc/euryphos/euryphos.env` and creates the production pending-journal path; its exit trap restores the original environment file and removes its fixture/unit. Do not run it on a production server. CI checks its Bash syntax and safety assertions, but the actual systemd execution result must be recorded from the disposable target. This harness covers the pre-start/environment-load ordering only; it does not replace full broker activation, failure injection, or reboot qualification.

Out of scope: broadening the current health-probe-only NATS ACL, business producers/consumers, agent persistent connections, cluster routing, certificate rotation, host OS updates, or enabling NATS from the installer. Debian 13/systemd qualification is a separate required gate.

## P1.6.4.4e — Master NATS mTLS client and authorized probe (merged PR #19)

Merged in [PR #19](https://github.com/gitarman94/Euryphos/pull/19), commit `d2ef0f2ca298fd97477e713804056ccfe0e30b0a`. The Master uses pinned `nats.go v1.48.0`, TLS-only loopback endpoint, explicit trust and exact server-name validation, and a bounded random-nonce authorized publish/subscribe probe on `euryphos.v1.health.probe`. Server connection is disabled by default and only enabled with `EURYPHOS_NATS_ENABLED=true`. The pinned NATS Server 2.15.3 integration test validates positive mTLS/ACL behavior, denied unauthorized subjects and rejection without a client certificate. CI passed in [run #46760736986](https://github.com/gitarman94/Euryphos/actions/runs/46760736986).

## P1.6.4.4d — protected NATS configuration provisioning (merged PR #18)

Merged in [PR #18](https://github.com/gitarman94/Euryphos/pull/18), commit `1e580ba4f440cdca8abc7eefb6e947271c45152e`. The root-only `euryphos-pki configure-nats` helper validates both role-specific chains, key pairs, exact EKUs/SANs and trust roots; requires the NATS server leaf to contain exactly the loopback IP SAN `127.0.0.1`; and validates the rendered config with pinned NATS Server v2.15.3 `-t -c` mode. It installs `/etc/euryphos/nats/nats.conf` as root:nats 0640 via same-directory temporary file, fsync and no-replace atomic rename. Setup exposes local-token-protected `POST /api/pki/configure-nats`. This writes configuration only, never enables or starts the broker. CI passed in [run #46759151538](https://github.com/gitarman94/Euryphos/actions/runs/46759151538). Debian 13 target qualification remains outstanding.

## P1.6.4.4c — NATS client identity and authorization contract (branch implementation)

Branch: `feature/p1.6.4.4c-nats-auth-contract`.

The `internal/natsconfig` package renders a single-node NATS configuration bound to `127.0.0.1:4222`. It configures the dedicated NATS server leaf and trusted-root bundle, requires client certificates, and maps the Master client certificate's SPIFFE URI SAN to the configured NATS user. The only current permission is separate publish and subscribe access to `euryphos.v1.health.probe`; no wildcard ACL, password/token, plaintext listener or cluster route is emitted.

This is currently a tested renderer contract only. It is not wired to Setup, the installer or the Master process, does not write `nats.conf`, and does not start NATS. Before operational use, Setup must validate both role-specific leaf identities and the loopback SAN, atomically write the protected config, and validate it with the pinned server binary. The Master must then use an explicit TLS client configuration and prove an authorized health-probe exchange. Do not add broad subject permissions until concrete producers/consumers are implemented.

## P1.6.4.4b — pinned NATS runtime and systemd packaging (branch implementation)

Branch: `feature/p1.6.4.4b-nats-runtime`.

- The Debian installer provisions the dedicated non-login `nats:nats` account, verifies it is not in the `euryphos` group, and verifies the Master account is not in the `nats` group.
- NATS Server v2.15.3 is pinned to official upstream Linux amd64/arm64 tarballs. The installer checks the upstream SHA-256 digest before extraction, rejects unsafe archive paths, verifies the single expected server binary and Apache-2.0 LICENSE, checks the binary version, and records upstream version/digest/URL.
- The packaged `euryphos-nats.service` runs as `nats:nats`, is systemd-sandboxed, requires the NATS server key/certificate and trusted-root bundle before startup, and is restricted to `/var/lib/nats` for writes.
- Both release and source-build package paths include the unit. CI checks archive contents, pinned digests and the fail-closed systemd unit contract.
- Installer deliberately does not enable or start NATS and does not generate a plaintext or placeholder config. No NATS TLS listener or active service is created by this increment.

Still required: protected configuration generation, server/client TLS and explicit mTLS, NATS authentication and subject-level authorization, Master-to-NATS client integration, real authorized request/response health probes, and independent activation/rollback/recovery. Isolated Debian 13 systemd qualification remains outstanding. See the P1.6.4.4b section in `docs/IMPLEMENTATION_BACKLOG.md` for the next implementation sequence.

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
- Internal service keys are currently root-owned mode `0640` and readable by the common `euryphos` group. This is per-purpose file separation, not dedicated NATS OS-user/group isolation. Dedicated NATS account/group permissions must be implemented with the NATS runtime and installer.
- Certificate/key replacement, rotation, revocation and rollback are not implemented.

**P1.6.3 qualification remaining**
- A reviewed replacement/rotation transaction with staging, overlap, connection checks and rollback.
- Revocation/disablement semantics and leaf reissuance workflow.
- Encrypted backup and tested offline-root/intermediate recovery.
- Injected low-disk, fsync, rename and partial-write failures.
- Actual target owner/mode/SELinux qualification.
- Dedicated NATS OS account/group integration with the future NATS runtime.

**Validation**
- P1.6.2 branch/docs full CI passed ([run 46644496328](https://github.com/gitarman94/Euryphos/actions/runs/46644496328), [run 46646821058](https://github.com/gitarman94/Euryphos/actions/runs/46646821058)).
- P1.6.3 multi-role code full CI passed ([run 46658245541](https://github.com/gitarman94/Euryphos/actions/runs/46658245541), [run 46658235197](https://github.com/gitarman94/Euryphos/actions/runs/46658235197)).
- P1.6.3 documentation follow-up full CI passed ([run 46658593237](https://github.com/gitarman94/Euryphos/actions/runs/46658593237), [run 46658575847](https://github.com/gitarman94/Euryphos/actions/runs/46658575847)).
- Post-merge `main` CI for merge commit `1d841a0` passed ([run 46662634102](https://github.com/gitarman94/Euryphos/actions/runs/46662634102)). The documentation/status synchronization commit also passed full CI ([run 46663102427](https://github.com/gitarman94/Euryphos/actions/runs/46663102427)).

**Strict runtime boundary**
P1.6.4a wires only the Master browser identity into an opt-in HTTPS listener for the console and same-origin browser API. HTTPS is disabled by default; invalid or missing enabled-mode certificate material stops startup. P1.6.4b adds read-only inventory of the Master browser leaf and three typed internal-service leaf slots; private key bytes are never returned to the API/UI. Internal-service certificates remain inactive because their runtimes are not integrated. Neither increment configures NATS, enforces agent/service mTLS, modifies SQLite schema, nor automatically enables/reconfigures a live deployment. No live deployment or customer certificate was modified.
 
## P1.6.4b Maintenance leaf-certificate inventory — merged PR #9

PR #9 is merged into `main` at merge commit `3760a3581850b547c23745d8e8ef72bffdedaf82`. Final branch push and pull-request validation both passed ([run 46675403075](https://github.com/gitarman94/Euryphos/actions/runs/46675403075), [run 46675419510](https://github.com/gitarman94/Euryphos/actions/runs/46675419510)); post-merge `main` validation is tracked separately.

**API and UI**
- Authenticated administrator endpoint: `GET /api/v1/maintenance/certificates`.
- Main Server → Maintenance → Certificates lists four protected leaf slots: Master browser HTTPS, Master-to-NATS client, NATS server, and NATS cluster client.
- The response includes subject, issuer, DNS/IP/URI SANs, serial number, SHA-256 fingerprint, chain length, not-before/not-after, days remaining, validation status, activation state, configured browser server name and generation time.
- The Linux handler reads certificates and corresponding private keys only from the protected PKI store. Private keys are used transiently to verify key correspondence and certificate trust, wiped from the temporary byte buffer, and never serialized or returned.
- Identity is reconstructed from the typed URI/DNS/IP SANs. Internal service role and deployment/node identifiers must match the typed slot; the service EKU, key match, expiry and trust chain are validated.
- The browser leaf is called active only when the HTTPS runtime flag is enabled. The three internal-service slots are reported inactive because NATS runtime/mTLS is not implemented. This view does not activate any certificate.
- Missing, malformed, expired, not-yet-valid, trust-unavailable, key-unavailable, invalid-role, wrong configured browser name and expiry-band states are explicit. This inventory covers leaf identities only, not CA root/intermediate lifecycle.

**Not included**
Certificate upload/issuance, renewal/replacement/rotation, revocation, CA root/intermediate inventory/recovery, agent mTLS, NATS runtime/mTLS, secure enrollment and privileged systemd controls remain unimplemented. The inventory does not modify SQLite schema or certificate files and does not change runtime configuration.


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
CA rotation/renewal, offline-root recovery, intermediate key replacement, backup/restore drills, failure injection, agent mTLS, NATS runtime/mTLS and secure enrollment remain outstanding. The additional CA metadata does not change SQLite schema, trust configuration or runtime listeners.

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
- HTTPS is opt-in. Set `EURYPHOS_HTTPS_ENABLED=true`, `EURYPHOS_HTTPS_SERVER_NAME=master.example.com`, and optionally `EURYPHOS_HTTPS_LISTEN=0.0.0.0:443` in the root-owned `/etc/euryphos/euryphos.env` file. The server name must match the installed certificate's DNS/IP SAN. HTTPS remains disabled by default to preserve existing deployments.
- The Linux server reads the Master key, leaf+issuer chain and explicit trust roots from the fixed protected PKI store. It verifies key correspondence, role EKU, certificate validity, chain trust and configured identity at startup. Missing or invalid material stops startup rather than falling back to HTTP.
- The browser console and browser API share one TLS listener. The old browser UI listener on TCP 8080 is not opened in HTTPS mode. TLS 1.2 is the minimum; HSTS is sent on TLS responses and browser session cookies are forced secure.
- The existing HTTP API on TCP 80 remains for current agents and workstation Setup compatibility. It is not protected by this browser HTTPS change. Keep it on a trusted endpoint/management network and restrict it with firewall policy. Agent mTLS and secure enrollment are separate future work.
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
- Initial lifetime defaults: offline root 10 years, issuing intermediate 3 years, service leaf 90 days. Begin a leaf renewal review 30 days before expiry. Rotation is explicit and approved; no silent replacement or unreviewed restart.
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

The initial CA/key primitives and Setup CSR/import/issuance workflows are merged. Remaining work is recovery/rotation/failure-injection and actual target qualification as listed above. Browser HTTPS runtime was integrated by P1.6.4a; endpoint/service mTLS, runtime trust enforcement for other services, and Maintenance certificate inventory/renewal remain in P1.6.4. The merged certificate workflows do not change current HTTP agent/Setup listener behavior or automatically enable HTTPS.

### Required tests before enabling CA issuance

Test CA hierarchy and issuer constraints, SAN/EKU boundaries, signature/key strength, certificate expiry, serial uniqueness, customer-CA import, offline-root never sent to the Master, intermediate key inaccessible to the Euryphos service account, leaf key unreadable by unrelated service accounts, and no key bytes in database/journal/logs. Failure-inject symlink/path traversal, wrong owner/mode, oversized PEM, low disk, interrupted writes, fsync/rename failure and rollback. Validate the same file ownership contract on Debian and the later RHEL/SELinux target matrix.

## Server distribution portability

The Go server binary and SQLite runtime are Linux-portable, but host integration remains distribution-specific. P1.7.2.1 is merged in PR #39 at `09aaa9fb42c2d3abf104f1490a3ca69491f1c7f7`: APT/DNF dependency adapters, GitHub CLI RPM signing-key verification, Setup DNF repository preflight, early SELinux state checks, persistent file-context mappings and deployment-manifest distribution metadata. CI passed on PR head in run #46784143875. No actual RHEL-family target drill has been completed. A first tagged RPM release/installer drill and real SELinux AVC review remain open; the dedicated service domains are implemented in merged PR #41. Do not disable SELinux or run broad OS updates; the product updater remains limited to Euryphos files.

## 5. Implemented server capabilities (source baseline)

Treat this section as a snapshot, not a substitute for checking current source and tests.

### Enrollment, identity, and API security

- Local accounts are stored in SQLite. Each account has a unique case-insensitive username, display name, salted Argon2id password verifier, role (`admin` or `enroller`), enabled/disabled state, and last-login timestamp. New verifiers use a 16-byte random salt, 32-byte derived value, and OWASP baseline parameters (19 MiB memory, 2 passes, 1 lane), encoded in a PHC string with algorithm/version/parameters. Existing PBKDF2-HMAC-SHA256 verifiers (600,000 iterations) are still accepted and upgraded to Argon2id after successful sign-in or enrollment authentication. Passwords are never stored in plaintext or reversibly encrypted. New/reset passwords require at least 15 characters, following the NIST SP 800-63B-4 single-factor minimum; no composition rules are imposed. This is not a FIPS 140 validated implementation and is not a compliance certification.
- First-primary-administrator bootstrap now runs from the workstation-driven Setup application. The Main Server no longer serves a /setup page or setup JavaScript; the bootstrap API accepts only loopback-originated calls from the target host.
- Ongoing server-account provisioning is now in the persistent Main Server → Maintenance area, not Setup and not fleet navigation. The Maintenance → Accounts view supports listing/creating administrator and enrollment-only accounts, changing roles, enabling/disabling accounts and resetting another user's password. The primary administrator cannot be disabled or demoted; active administrator-count checks remain in force. Role changes, password resets and disablement revoke target browser sessions, and create/role/enable/disable/reset changes are audited. Bootstrap still requires an empty users table and closes permanently after success; a unique SQLite index still permits only one primary administrator.
- The installer `reset-password` action prompts for a new primary administrator password twice with terminal echo disabled, changes the password hash in SQLite without restarting the service, revokes the primary administrator's sessions, and adds an `auth.admin.password_reset` audit event. It requires an existing active primary administrator and a server binary that supports the reset CLI; the installer checks for that capability and refuses to proceed with older binaries. Upgrade the server once before using `reset-password` if the currently installed binary predates this feature. There is no web-based password recovery flow; use the installer `reset-password` action when primary administrator access must be restored. `reinstall --preserve-data` only reinstalls software and preserves the database; it does not reset account passwords.
- Administrators manage accounts in **Main Server → Maintenance → Accounts**. The page supports account creation, role changes between administrator/enroller, enable/disable and administrator-driven password reset. An `enroller` can enroll endpoints but cannot sign in to the management console. Password resets, role changes and disablement revoke the target user's sessions. The primary administrator cannot be disabled or demoted; active-admin safeguards remain in the API.
- Enrollment uses the enrolling account's username/password once. Both `admin` and `enroller` roles can enroll endpoints. The agent installer does not persist that account password; the server returns a unique per-device bearer credential and stores only its hash.
- New endpoints remain pending until administrator approval. Approved-device authentication is checked on heartbeat, inventory, job polling, and result routes. Revocation clears the stored token hash.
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

The server can create/edit/delete static or dynamic groups, manage static membership, reevaluate dynamic rules, and target approved devices and/or groups with jobs. Group membership is expanded transactionally at job creation; overlapping targets are deduplicated; selected group ID/name snapshots remain in job history even if the live group changes or is deleted.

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

The server atomically marks a queued device target as `received` when the agent polls. The response includes a random per-delivery `claim_id` and a per-target `attempt` counter. A new claim ID is generated every time a queued target is claimed; the attempt counter increments. A **10-minute receive lease** returns an unacknowledged `received` target to `queued`, clears its previous claim ID, records `job.target.requeued`, and permits a new claim. Recovery is indexed by device/status/time. A job already in `running` may still dispatch its other queued device targets.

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

- `POST /api/v1/enrollment` — JSON username/password plus endpoint hostname/OS identity; accepts an active `admin` or `enroller` account and returns a new device UUID, per-device bearer credential, and pending-approval state.
- `POST /api/v1/devices/{id}/heartbeat` — approved device bearer.
- `POST /api/v1/devices/{id}/inventory` — approved device bearer.
- `GET /api/v1/devices/{id}/jobs/next` — atomically claim one queued device target; a returned job includes `claim_id` and incrementing `attempt`.
- `POST /api/v1/devices/{id}/jobs/{job}/result` — report started/succeeded/failed/cancelled outcome and the required `claim_id`; stale claims are rejected and duplicate matching terminal results are idempotently acknowledged.

Administrator-authenticated routes use an individual administrator's server-side session cookie and CSRF protection for state-changing requests:

- `POST /api/v1/auth/setup` — loopback-only bootstrap endpoint called over SSH by workstation Setup after the clean installation health check. It creates the first administrator only while the users table is empty; it is not available to remote browser clients.
- `POST /api/v1/auth/session`, `POST /api/v1/auth/logout` — authenticate with username/password and end an individual user session.
- `GET /api/v1/users`, `POST /api/v1/users`, `PUT /api/v1/users/{id}`, `POST /api/v1/users/{id}/password`, `POST /api/v1/users/{id}/disable`, `POST /api/v1/users/{id}/enable` — list/create accounts, change administrator/enroller role, reset another user's password, or disable/enable an account. Role and account-state mutations are audited; role/password/disable operations revoke target sessions where applicable.
- `POST /api/v1/devices/{id}/approve`, `POST /api/v1/devices/{id}/revoke`.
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

For the LAN-only browser test, the operator previously changed `EURYPHOS_COOKIE_SECURE=false` because a Secure cookie is not sent by browsers over plain HTTP. Treat this as a temporary insecure exception, not a production configuration. Restore `EURYPHOS_COOKIE_SECURE=true` after configuring and testing an appropriate HTTPS deployment; do not expose the raw HTTP listeners outside a trusted isolated network. No end-to-end server/agent enrollment has yet been reported.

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
2. The agent's initial Linux service runs as root. A least-privilege capability split and hardening are still required.
3. The agent currently permits HTTP only through explicit opt-in; HTTP exposes enrollment credentials and device bearer tokens to network interception. Normal deployments require HTTPS and the planned transport trust/mTLS migration.
4. The agent's one-shot source bootstrap downloads the current public branch without signed release provenance. The product release/update/rollback path for the agent is not complete.
5. Windows has a cross-build but no installer/service lifecycle. macOS is planned, not implemented.
6. P1.7.2.1 adds source-level DNF dependency handling, Setup DNF preflight and baseline SELinux file contexts for RHEL/Rocky/AlmaLinux 9/10. P1.7.2.2 RPM publication/staging and P1.7.2.3 process confinement are now merged. Runtime certification remains open until tagged-release consumption and real-target install/upgrade/recovery/AVC drills pass.
7. Populated-data upgrade, restore, failed-upgrade rollback, reboot recovery, and uninstall/purge behavior require repeatable disposable-target drills. Earlier operator-reported CT health checks do not validate the latest authentication and PKI revisions.
8. Fleet-scale load, failover, independent penetration/security review, and production support certification remain outstanding.

**Audit conclusion:** source validation is progressing and one CI defect was corrected, but the product is not production-ready. Keep the above blockers in the active backlog and do not label a platform or workflow production-supported until the corresponding real-target acceptance evidence exists.

## 8. Target product requirements to preserve

### Fleet/device record

One computer per device row. The Devices view must be server-paginated and searchable. Required default columns: hostname, local IP, server-observed connecting IP, OS/version, agent version, connectivity, last connected, and last boot. Administrative state (pending/approved/revoked) is separate from connection state (online/offline/never connected).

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

Fleet overview should include total/approved/pending/revoked, online/offline, OS/version, hardware/software summaries, patch/compliance, vulnerable/unsupported devices, agent version drift, job activity/failures, configuration drift, and inventory freshness. Every count drills down to real matching devices.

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

- Enrollment, approval, device heartbeat, and all five current inventory categories.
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

1. Enroll and receive its device token.
2. Wait for administrator approval.
3. Heartbeat and upload all five inventory categories.
4. Show normalized device fields, disks, volumes, services, and installed software in SQLite and the console.
5. Receive a typed job, execute a safe test action, and report success/failure.
6. Lose connectivity/restart and recover without losing or silently duplicating state.
7. Be revoked; old credentials must fail.
8. Preserve duplicate merge continuity where applicable.

Add protocol schema/version negotiation and compatibility tests. Then address RBAC/multi-admin, MFA/SSO, device certificate issuance/rotation/revocation, signed commands/artifacts, action approvals, privilege separation, least-privilege identities, proxy/custom-CA configuration, request replay resistance, secret rotation, sensitive inventory permissions, and tamper-evident audit/retention. The current local `admin`/`enroller` role split and per-user browser sessions are not a complete enterprise RBAC model.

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

### Debian 13 Proxmox CT layout

- Binary releases: `/opt/euryphos/releases/<version>-<checksum>/euryphos-server`.
- Active binary: `/opt/euryphos/current/euryphos-server` (atomic symlink).
- systemd unit: `/etc/systemd/system/euryphos.service`; use systemd drop-ins for local overrides rather than editing the release-managed unit.
- Root-only configuration: `/etc/euryphos/euryphos.env` (mode 0600). Upgrades must never regenerate or overwrite this file.
- Persistent state: `/var/lib/euryphos/euryphos.db`; SQLite WAL sidecars live beside it.
- Pre-upgrade backups: `/var/lib/euryphos/backups/`, root-only and integrity-checked.
- Service identity: unprivileged `euryphos:euryphos`.
- Logs: systemd journal; inspect with `journalctl -u euryphos`.
- No Docker, Compose, PostgreSQL, or separate database host.

### Install, upgrade, uninstall, and recovery

Both the server and `Euryphos-Agent` repositories are public. No GitHub token is needed to retrieve either public installer or source. The Linux agent installer now authenticates enrollment using a named local account; the administrator or a reusable `enroller` user supplies a username and password interactively. The password is not written to the agent configuration.

All server installer actions run as root inside the supported Debian 13 systemd CT. The current installer revision is `2026-11-29.13`. Source-build mode downloads the current public server source, builds it locally with Debian's Go toolchain, and keeps the Go toolchain in the CT.

**Initial install:**

```bash
apt-get update && apt-get install -y ca-certificates curl && curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- install
```

On a clean install, the account database is empty. Navigate to the web UI; `/login` redirects to the dedicated `/setup` page while no account exists. The first trusted operator enters an administrator username and password of at least 12 characters. No setup code is generated, stored, or displayed. The server creates the primary administrator in a transaction; the database prevents a second primary administrator, and subsequent setup API requests are rejected. After successful creation, the browser redirects to `/login`; later requests to `/setup` also redirect to `/login`.

**Upgrade an existing server** (preserves the database, users, device credentials, inventory, jobs, audit history, and listener/configuration settings; takes an integrity-checked SQLite backup):

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- upgrade
```

Installer revision 2026-11-29.13 runs the read-only operating-system and resource pre-flight before the first approval, so the operator sees CPU, RAM, disk, and system warnings before deciding whether to proceed. The first maintenance impact review then authorizes dependency installation, source download/build, and release staging; it does not authorize or precede the already-completed pre-flight. After the new release is built and verified, a second approval appears immediately before stopping the active service. Approval authorizes the final SQLite backup, atomic release activation, and restart of only `euryphos.service`. Declining the first prompt cancels before package changes; declining the second leaves the existing service running and the verified release staged. The API and UI are briefly interrupted only during the service restart. Resource findings do not create separate prompts. The installer never reboots the Debian CT or Proxmox host. If Debian sets `/run/reboot-required`, the installer displays the reason and manual `systemctl reboot` command, leaving the reboot to a separately scheduled maintenance window. If backup checks fail, it attempts to restart the previous service. SQLite is embedded; it is not a separate daemon, and schema compatibility changes run as part of Euryphos startup. If the service was inactive before the update, the installer preserves that inactive state.

For approved non-interactive change control, `EURYPHOS_CONFIRM_UPGRADE=1` acknowledges both approval stages. When the service was already inactive, the installer preserves that state and skips the second activation approval because no service interruption is required.

At completion, the installer checks for Debian's `/run/reboot-required` marker. If present, it displays the marker details and a manual `systemctl reboot` command. It does not prompt again or reboot the container automatically. A container reboot interrupts all services in the Debian CT and must be scheduled separately; the Proxmox hypervisor is never rebooted by this installer.

Browser sessions are persisted in SQLite and have an eight-hour lifetime. A normal service restart must not invalidate them. The upgrade path does not clear `admin_sessions`; an unexpected forced sign-in after a routine upgrade should be treated as an authentication/session defect and investigated, not as intended maintenance behavior.

A normal upgrade does not create setup/recovery codes or reset user passwords. The installer also removes retired `EURYPHOS_ADMIN_TOKEN` and `EURYPHOS_ENROLLMENT_TOKEN` entries from `/etc/euryphos/euryphos.env`; account and per-device credentials replace those global secrets.

**Reset the primary administrator password without reinstalling or restarting the service:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- reset-password
```

The installer securely prompts for the new password twice. The Go server updates the Argon2id password verifier in a single SQLite transaction, revokes the primary administrator's existing sessions, and writes an audit event. New/reset passwords require at least 15 characters. It does not stop or restart `euryphos.service`.

**Recover when every administrator account is inaccessible, preserving all data:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- reinstall --preserve-data
```

This is a software reinstall, not a database purge. It preserves the SQLite database and all existing accounts, devices, inventory, job history, and audit history. It does not reset passwords or provide account recovery. To regain access to the primary administrator account, use the installer's `reset-password` action; another administrator can also reset an account's password from **Access**.

**Uninstall while preserving data:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- uninstall
```

This removes the systemd unit and `/opt/euryphos` binaries, but intentionally retains `/etc/euryphos`, `/var/lib/euryphos`, the SQLite database and backups, user accounts, and the `euryphos` service account. A later `install` can reuse this state.

**Full uninstall and data purge:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | bash -s -- uninstall --purge
```

**Clean reinstall, deliberately discarding all prior data and accounts:**

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | EURYPHOS_SOURCE_BUILD=1 bash -s -- reinstall --purge
```

Both purge actions require an interactive terminal and the exact typed phrase `DELETE EURYPHOS DATA`. Purge removes `/etc/euryphos`, `/var/lib/euryphos` (SQLite, WAL files, backups, users, and recovery state), `/opt/euryphos`, the systemd unit, and the `euryphos` service account. Purging is irreversible; do not use it for an ordinary upgrade or password recovery.

The Bash terminal UI checks effective CPU capacity (including cgroup quota when exposed), container RAM (cgroup v2/v1 limit, falling back to visible `/proc/meminfo` when the LXC ceiling is unavailable), and total/free bytes on the filesystem containing `/var/lib/euryphos`. An unavailable cgroup memory limit is an informational note, not a resource warning; the fallback reading is explicitly not presented as a verified CT limit. Disk thresholds use decimal GB to match Proxmox disk allocation units, while displayed capacities remain GiB. Baseline guidance: 2 vCPU, 2 GiB RAM, 10 GB disk with 5 GB free; recommended starting point: 4 vCPU for larger fleets/concurrent work, 4 GiB RAM, 20 GB disk with 10 GB free. Resource findings are displayed before apt or Go build work and do not create resource-specific prompts; an existing-server upgrade has the two maintenance approvals described above. The installer does not modify Proxmox resource settings. These are small-test starting points, not a production capacity guarantee.

The server uses `EURYPHOS_LISTEN=0.0.0.0:8080` for the IPv4-only web UI and `EURYPHOS_API_LISTEN=0.0.0.0:80` for the IPv4-only agent/API listener. Both sockets are opened explicitly with Go's `tcp4` network. The installer verifies `/api/health` on the API listener and `/login` on the UI listener, then prints IPv4 addresses only. The agent's `ServerURL` must be the API base URL, `http://<server-host>` when the API uses port 80. Browser API requests use credentialed CORS restricted to the same hostname and configured UI port. The default `EURYPHOS_COOKIE_SECURE=true` means authenticated browser sessions require HTTPS. Configure a trusted HTTPS reverse proxy before normal use or external exposure; the installer does not configure DNS, TLS, firewall rules, or the proxy.

### Non-data-destructive upgrade contract

1. Download, checksum-verify, build (when source-build mode is selected), and stage the release while the current service remains online.
2. Stop only `euryphos.service` to begin the short application maintenance window. The server handles SIGTERM/SIGINT, gracefully shuts down the UI and API listeners, and closes its SQLite handles.
3. Create the final pre-upgrade SQLite snapshot with `sqlite3 .backup` while the application is stopped; validate it with `PRAGMA integrity_check`. If backup validation fails, restart the previous service and leave the active release unchanged.
4. Complete release staging and verify the new server binary before asking for final service-activation approval. A failed pre-activation check restarts the previous service.
5. Never overwrite the live DB, config file, generated tokens, or agent device credentials as part of binary installation.
6. Install the release into a new immutable version directory, switch `current` using an atomic symlink rename, and reload systemd's unit definitions.
7. Restart only `euryphos.service` when it was active before the update. If it was inactive, preserve that state. A first install starts the new service.
8. On an active service, verify `GET http://127.0.0.1:80/api/health` plus `GET http://127.0.0.1:8080/login` locally (or the configured listener ports).
9. If startup/health fails, stop the new process, restore the prior symlink and service unit, remove stale WAL/SHM sidecars, restore the SQLite backup, and restart the old version.
10. Keep the pre-upgrade backup for manual recovery even after a successful upgrade.
11. Do not reboot the Debian container or Proxmox hypervisor for an application-only change. Prompt before rebooting the Debian container only when the OS reports `/run/reboot-required`; never reboot automatically.

A version's Go schema initializer may only make compatible additive changes automatically. Never use an application upgrade to wipe/reseed populated data. Before shipping any schema change, test it against a copy of a populated prior-version DB and prove devices, credentials, history, groups, jobs, audit, and sessions are preserved.

### Environment configuration

- `EURYPHOS_LISTEN` — browser web UI listen address; default `:8080`.
- `EURYPHOS_API_LISTEN` — agent/API listen address; default `:80`. The installer adds this setting to existing configuration without changing database settings.
- `EURYPHOS_DB_PATH` — SQLite file; installer default `/var/lib/euryphos/euryphos.db`.
- Local account records, password hashes, user roles, and browser sessions are stored in SQLite. No setup/recovery code table or global administrator/enrollment bearer token is used.
- `EURYPHOS_AUTO_MIGRATE` — Go schema initialization/compatibility upgrade toggle; default true.
- `EURYPHOS_ONLINE_GRACE_SECONDS` — server-derived device online grace, default 90, allowed 15–3600 seconds.
- `EURYPHOS_JOB_STALE_SECONDS` — running-job heartbeat visibility grace, default 180, allowed 60–86400 seconds. Overdue is observational only and never causes automatic requeue.
- `EURYPHOS_COOKIE_SECURE` — secure cookie behavior; installed default true.

Never expose unencrypted HTTP directly to untrusted networks. Terminate TLS at a correctly configured trusted proxy. Forwarded client-IP headers must be honored only from explicitly configured trusted proxies.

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

### Immediate next task

1. On a disposable Debian 13 or Ubuntu Linux endpoint, run the public `Euryphos-Agent` installer as root. Supply `http://<server-host>` as the server URL while the API listener uses port 80, then enter a username/password for an active administrator or enrollment-only account when prompted. The credentials are used for the one enrollment request and are not saved in the agent config; only the new endpoint's unique device credential is retained. Approve the pending device in the console and verify heartbeat, all five inventory categories, observation times, normalized server records, and device detail. Then run `inventory.refresh` and one safe service-control action.
2. Test the Linux agent's restart, reboot persistence, upgrade identity preservation, failed-upgrade rollback, repair, preserving uninstall, and purge only in a disposable VM. The installer is new and none of these runtime paths is yet qualified.
3. Repeat the end-to-end server-agent workflow on a disposable Windows VM. There is no Windows installer/service integration yet; use a controlled development launch and record exact OS/commit evidence.
4. Complete the remaining server CT lifecycle qualification: verify user/account and device credential preservation across upgrade, SQLite backup contents and restore, `reset-password` operation against a running service, `reinstall --preserve-data`, data-preserving uninstall/reinstall, failed-upgrade rollback, reboot persistence, and disk-full/backup-failure handling. Test purge only in a disposable CT.
5. Implement the distinct performance telemetry collection/ingestion/storage path and only then add the Performance UI. Keep this separate from 15-minute inventory snapshots and the 30-second heartbeat.
6. Finish signed agent releases and runtime qualification. The agent repository is already public; its Linux installer still needs real endpoint testing, and Windows installer/service support remains unimplemented. Publish the first tagged server release only after deployment qualification.
7. Keep patch discovery and installation deferred until real Linux/Windows collection and job lifecycle behavior is verified.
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

The agent's local JSON configuration remains a protected settings file, not a client database. It will hold server/connector URL and trust configuration, reconnect/backoff settings, local data-retention days, data directory, sample cadence/rollup policy and privacy controls. Local security/privacy restrictions take precedence over server policy; GPS remains locally opt-in and disabled by default.

### Protected local data files

The agent will maintain encrypted flat-file segments for versioned policies, offline commands, durable job state/results, boot events and performance telemetry. The client must be able to keep collecting bounded telemetry and execute explicitly authorized offline-safe tasks while disconnected, then upload queued results after reconnection.

Telemetry tiers are live/current, second-level, minute, hourly, daily and monthly. Metric rollups should preserve sample count, minimum, maximum, average, first and last values (and sum where meaningful). Average-only rollups hide short spikes. Monotonic counters must be converted to rates/deltas where appropriate. Discrete events (boot, shutdown, service change, job execution, policy application) remain timestamped event records and are never averaged. All tiers and local retention must be bounded by local configuration.

### Encryption and certificates

Use authenticated encryption (AES-256-GCM) with unique per-segment data-encryption keys. Wrap each segment key separately for (1) the local agent's protected key, so it can decrypt/aggregate offline files, and (2) a dedicated server data-encryption certificate, so the server can decrypt uploaded files. The corresponding server private key remains on the server or in its managed secret/HSM service and is never distributed to endpoints.

TLS trust is separate: clients validate the server TLS certificate/CA, and each endpoint receives a unique revocable device identity/certificate for mutual TLS. The data-encryption certificate must not be confused with the HTTPS listener certificate. Policies and commands also require server authenticity protection through signed, versioned payloads; transport encryption alone does not protect stored commands against local tampering.

This protects against ordinary local users and offline media theft. It cannot make data absolutely inaccessible to a fully privileged local root/Administrator while the service is running: such an administrator can inspect process memory or keys available to the agent. TPM/OS-backed key storage and least-privilege service execution reduce exposure but do not provide an absolute secrecy guarantee against the host owner.

### Persistent connection and connector tier

The selected leading implementation is **NATS Server as the live endpoint connection and message-routing tier**, rather than a custom Euryphos gRPC gateway farm. NATS Server and its maintained Go client are Apache-2.0 licensed. Confirm and record exact release/component licenses in the dependency inventory when integrating it.

### Deployment and data flow

- Start with one NATS Server process on the same host as the Euryphos master/control plane. This adds no separate physical server; NATS runs as a separately managed service/process.
- Scale out by joining additional NATS servers into a cluster. NATS forms a server routing mesh. Clients that connect to one cluster member learn available members and can reconnect to another member after a connection failure.
- Agents use one logical customer-facing connection service. Prefer TLS-native NATS or secure WebSocket (WSS) on TCP 443 according to customer firewall/proxy requirements. The official Go client supports WebSocket transport. If a customer permits raw outbound TLS but blocks WebSocket, expose native NATS/TLS on 443; if the network requires HTTP-compatible proxying, use WSS and test proxy behavior.
- Each endpoint has a unique revocable NATS identity/credential and tightly scoped permissions to publish/subscribe only to its own device subjects. Use TLS/mTLS and never embed a shared fleet-wide secret.
- The agent maintains a long-lived subscription such as `euryphos.device.<device-id>.command`. Euryphos writes the job and target to durable storage first, then publishes a NATS notification. NATS routes it to the node holding the endpoint connection.
- The same live channel carries command delivery, acknowledgements, results, policy update notifications and telemetry-transfer control messages.

### Durability and recovery boundary

Use **Core NATS** as the live notification/transport plane initially, not as the authoritative job store. Core NATS is intentionally not the durable record of a command. The Euryphos database remains the source of truth for queued jobs, policy versions, acknowledgements and results. If a notification is missed or a NATS node restarts, the agent reconnects and synchronizes to retrieve outstanding work. This avoids tying job durability to transient broker memory or requiring a per-device durable stream/consumer for every endpoint.

Do not use broker delivery as proof that an endpoint received or completed a job. Keep the existing claim/acknowledgement/result state machine and make delivery idempotent. NATS is a wake-up/transport signal; durable server-side state determines what work remains.

### High availability and NICs

A NATS cluster routes between server nodes, and clients can reconnect to other known members when one server disappears. A load balancer may distribute *new* connections, but it cannot move an established TCP/WebSocket session or preserve its live process/socket state after a node crash. On broker failure, agents reconnect with exponential backoff and jitter; commands remain durable and are reconciled after reconnection. This is fast recovery, not zero packet loss or transparent session migration.

For a minimal deployment, one host with NATS and Euryphos together is viable as a starting profile but is a single point of failure. For better availability, use at least two independently reachable NATS nodes or an appropriate cluster topology. If JetStream replication is later used, use the documented odd-sized quorum topology (typically three nodes) rather than a two-node quorum. The current plan does not require JetStream because Euryphos DB is the durable source of truth.

Multiple NIC ports are optional network capacity/redundancy, not a prerequisite for many TCP sessions. Linux bonding/LACP can distribute different client flows across physical links; a single TCP connection normally remains on one member link. NATS connection count is instead constrained by RAM for connection/subscription state, file descriptors, CPU (especially TLS handshakes and reconnect storms), kernel socket/network state, NIC throughput and actual message rates. The NATS sizing guide identifies connections/subscriptions as memory consumers and recommends raising `LimitNOFILE` substantially for large installations (its example hardened service uses 800,000); this is a tuning reference, not a 300,000-connection guarantee.

### Alternatives and licensing

EMQX is not the preferred dependency for Euryphos: since 5.9.0, its BSL 1.1 license requires a commercial license for clustered deployments and restricts third-party hosted/embedded use. Do not assume older Apache-licensed EMQX versions describe current releases. NATS Apache-2.0 is materially better aligned with the no-per-connection/no-cluster-license requirement. Recheck license notices when pinning exact versions.

### Scale qualification

300,000 persistent endpoint connections remains a target, not a tested capacity. Load-test one-node and clustered NATS with representative TLS/WSS sessions, unique device authentication, idle keepalives, command bursts, telemetry throughput, slow consumers, server restarts, node failure, DNS/LB changes and synchronized reconnect storms. Measure RAM per client, total FDs, CPU/TLS, p95/p99 command delivery, message loss/recovery and aggregate network throughput before publishing server sizing.

The master/control plane is a separate availability problem. NATS can remain connected while the master is down, but operators cannot issue new commands until an active master returns. A standby master needs safe database ownership/failover and durable database recovery. Do not run two active Euryphos processes against one SQLite database file over a network share; SQLite remains a single-host database here. Broker HA does not automatically make the master or SQLite state highly available.

## 17. Current implementation status for this scope

- Server configuration table, initial defaults, validated central Go configuration manager and administrator settings API: implemented in the development branch; CI passed for commit `d4e69a77492c7b660eb5cb77845539b043bc32e0`.
- Settings UI: not implemented.
- Configurable retention enforcement and archive-before-purge jobs: requirements documented; not implemented.
- Automated SQLite maintenance scheduler and metrics: requirements documented; not implemented.
- Client encrypted segment format/key wrapping: architecture documented; no implementation committed yet.
- Client metric collection, hierarchical rollups, local retention cleanup and upload: not implemented.
- Device certificate issuance/rotation and dedicated server data-encryption certificate delivery: not implemented.
- Persistent connector tier, broker and connection failover: architecture required; not implemented.
- Linux systemd service: initial implementation exists. Windows service and macOS launchd: not implemented.


---

## 18. Modular deployment roles and scale profiles

### Logical components

Euryphos must be modular enough to deploy its three workload roles together or independently:

1. **Master / control plane:** web console, public API, administrator/device authentication, policy and configuration management, job orchestration, authorization, reporting and administrative workflows.
2. **Database / persistence:** durable devices, inventory, users, sessions, jobs, audit records, policies, telemetry indexes/metadata, server configuration and maintenance state.
3. **Connection / messaging plane:** NATS Server maintains persistent agent connections, subscriptions and live message routing. The NATS role can run on the master host initially and later be moved to its own host or cluster.

These are logical roles and service boundaries. They must not require separate physical machines in a small deployment.

### Supported deployment profiles (target architecture)

**Profile A — All-in-one (default):**
- One VM runs Euryphos Master, embedded SQLite and NATS Server.
- Installer configures all three services locally.
- SQLite database, WAL and SHM files remain on local persistent storage.
- No database server installation, license or separate VM is required.
- Appropriate for smaller deployments whose measured write rate and availability requirements fit a single host.

**Profile B — Split database:**
- Master runs on its own application VM.
- NATS may remain alongside Master or run on independent node(s).
- A customer-provided network database engine runs on a dedicated database VM or managed database service.
- Master connects over a private network using authenticated TLS and a least-privilege database identity.
- Microsoft SQL Server is the leading external-backend candidate, but is not implemented yet. It is installed, operated and licensed by the customer; Euryphos does not bundle or pay for it.
- SQLite remains embedded/local only; it is not the remote database option.

**Profile C — Separated enterprise / HA:**
- Multiple Master application instances behind an application load balancer.
- NATS cluster across independent hosts/failure zones.
- External database service with its own availability, backup, recovery, sizing and monitoring plan.
- All Master instances use the same supported external database and NATS service.
- Requires stateless/shared session behavior, distributed-safe background scheduling, singleton/lease-based task ownership, idempotent event processing, schema coordination and tested leader/failover behavior.
- Do not run multiple active Master instances against one SQLite file or a network-shared SQLite database.

### Database backend boundary

Current source has a useful initial `database/sql` dependency but is SQLite-only in reality: `openDatabase`, schema setup, PRAGMA statements, SQLite-specific DDL, and SQL constructs (including `INSERT OR IGNORE`, `AUTOINCREMENT`, `rowid`, `COLLATE NOCASE`, SQLite time functions and conflict behavior) are embedded in the consolidated server source. Switching only the driver or DSN is not enough.

Before implementing a remote engine:
- Introduce a defined database/repository boundary while preserving clear transaction ownership.
- Separate dialect-specific schema creation/upgrades from application services.
- Replace SQLite-only SQL with portable operations where practical and isolate necessary dialect differences.
- Define backend capability/version checks and safe connection-pool defaults.
- Move bootstrap database driver/DSN/credentials and TLS trust into protected deployment configuration (the service must read these before querying `server_config`).
- Keep runtime-adjustable operational settings in `server_config`; never store the only database connection credentials in that table.
- Add backend-specific integration tests for migrations, transactions, constraints, indexes, concurrency, backup/restore and failure handling.
- The installer must support a local SQLite option without prompting for a remote DB. External mode should validate connectivity/permissions and must never silently create or switch to a local database if the configured external DB is unavailable.

Euryphos remains a free product. External database software is customer-provided; the applicable database license, subscription and infrastructure costs are borne by the customer. Microsoft SQL Server is the current candidate because the product owner has experience with it. Do not bundle SQL Server binaries, credentials or extensions, and do not represent SQL Server Express as sufficient for the highest scale target without benchmarking and checking its edition limits.

### NATS separation

NATS Server is an independently configurable service role. Initial installation can start it on the Master host. Larger deployments can move it to a dedicated host or cluster without requiring endpoint re-enrollment, provided the customer-facing NATS DNS identity and certificate trust remain stable. Master connects to NATS through an authenticated internal endpoint. Agents know only the logical connection service and their device identity; they must not know where the database or Master instances are physically located.

### Configuration boundary

- `server_config` holds customer-adjustable application settings such as retention, maintenance cadence, agent defaults and job limits.
- Bootstrap configuration (database driver/DSN/secret, NATS URLs/credentials, service listen addresses, certificate/key paths and storage paths) must remain in protected deployment files/environment or a secret provider. The application needs these before the database-backed configuration table is accessible.
- The admin UI should eventually expose only safe operational settings. Database credentials, private keys and bootstrap topology are not editable as ordinary settings-table values.

### Current status

- All-in-one Master + SQLite is the only implemented deployment.
- NATS is documented as the selected live connection tier but has not been integrated into executable code yet.
- Remote database support is not implemented. Microsoft SQL Server is a candidate only; no external database backend, installer mode or HA master mode should be advertised as available.
- Multiple active Master instances are not supported with the current SQLite-only code.
- The project needs load tests to publish supported device counts and server sizing for each deployment profile.


---

## 19. Server installer: Basic/Custom topology wizard and private trust

### Installer interaction

The installer can start the on-demand browser-based Setup UI locally on an administrator workstation, separate from the persistent Main Server → Maintenance area and Main Console fleet pages. Setup is used for initial installation and supported Euryphos server-component lifecycle work; it is not an always-running service. For an existing Master, an authorized Maintenance administrator generates a short-lived code; the operator starts Setup locally, connects to the Master over verified SSH and redeems the code. The Master does not launch a process on the workstation. The temporary Setup listener runs only for the selected operation and exits afterward. Code-level target support includes Debian 13 and RHEL/Rocky/AlmaLinux 9/10; Red Hat-family runtime certification remains outstanding. The updater changes Euryphos application components only and never updates the host operating system. The installer prints a local setup URL for access through the Proxmox/local console browser or an SSH tunnel. A desktop app or terminal-only installer wizard is not the intended primary experience. Equivalent explicit CLI automation remains available.

**Basic — all-in-one (default):**
- Master application on the current host.
- SQLite database file on local persistent storage.
- NATS Server on the same host.
- Installer configures local service processes, loopback/private listeners, startup dependencies, service accounts, local certs and health checks.
- A clean installation should not ask the operator to provision or locate an external database or NATS host.

**Custom — distributed placement:**
- Master application host is the machine where the Master installer is run.
- Database placement: local SQLite (supported) or customer-provided external SQL Server (future; reject selection until SQL Server adapter is implemented and qualified).
- NATS placement: same host as Master or a separately provisioned NATS host/cluster.
- For each remote component, prompt for a hostname/FQDN or IP, port, TLS identity and trust configuration. Validate hostname/SAN and certificate chain; test connection and authentication before enabling/restarting Master.
- If the component is installed on a different machine, the installer runs there separately in a role-specific mode. Do not use an implicit SSH remote installer and do not transfer private keys between hosts.
- Include a review screen showing the exact role placement, endpoint URLs, ports, trust CA identity and unsupported/unavailable features before writing configuration.
- Support command-line flags/environment variables for non-interactive automation, with secrets read from protected files/stdin or a secret manager, not echoed or placed in process command lines.

Proposed interface (not yet implemented):
- `install --profile basic`
- `install --profile custom --role master`
- `install --role nats` on each NATS host/cluster member
- Custom Master configuration values: `EURYPHOS_NATS_URLS`, `EURYPHOS_DB_DRIVER`, `EURYPHOS_DB_HOST`, `EURYPHOS_DB_PORT`, `EURYPHOS_DB_NAME`, and protected secret/certificate paths.
- Database engine selection must be constrained to supported implementations. For the current source, only local SQLite is valid. A Custom choice pointing at SQL Server must fail clearly before making changes until an actual SQL Server backend ships.

The current `scripts/install.sh` accepts install/upgrade/reset-password/uninstall/reinstall actions and installs only the current SQLite-based Master. Preserve existing upgrade, backup, rollback and purge safeguards while evolving the lifecycle workflow. Setup must support first installation, reinstall/repair, cluster expansion, component addition/removal, supported topology/configuration changes, and coordinated Euryphos server-component upgrades. A normal upgrade preserves the saved topology and settings unless the operator explicitly selects a reviewed topology change. Each lifecycle operation requires preflight, impact review, backup where state may change, staged activation, health/compatibility verification and rollback.

### Private Euryphos service trust

The user's intent is to allow only authorized Euryphos servers/services to communicate, preventing an intermediary from impersonating or silently intercepting a service.

Implement a private service PKI with these rules:

1. A customer can either import an existing private enterprise CA chain or initialize a dedicated Euryphos service CA.
2. The CA public certificate is installed on the services that must trust it. The CA private signing key is retained on the designated protected trust authority (preferably offline/HSM-backed or under a restricted CA service). It is not copied to every server.
3. Each Master instance and each NATS server/node generates its own private key locally and receives its own signed leaf certificate. A SQL Server host receives a server-authentication certificate configured in SQL Server's certificate store.
4. Certificates contain role/hostname DNS or IP SANs and narrowly scoped EKUs. NATS cluster route certificates need both serverAuth and clientAuth because each node acts as both TLS server and client on cluster links. Master-to-NATS clients use client identity; NATS presents its server identity. Do not reuse the agent device cert or data-encryption cert.
5. Master↔NATS client connections require TLS with client certificate validation (mTLS), plus NATS authentication and subject-level authorization. A certificate trusted by the CA must not automatically receive arbitrary publish/subscribe permissions.
6. NATS↔NATS cluster routes have their own TLS configuration and require mTLS. NATS documentation explicitly distinguishes client TLS, WebSocket TLS, and cluster TLS; enabling one does not secure the others.
7. Master↔SQL Server uses encrypted TLS with validation of the SQL Server certificate chain and hostname/SAN, plus separate least-privilege DB authentication and network ACLs. Do not claim ordinary SQL Server TDS connections support the same client-certificate mutual authentication model as the NATS service links.
8. Public/browser HTTPS certificate, internal service CA, agent/device identity CA, and server data-encryption certificate are distinct roles. They may be chained to customer-approved roots only with deliberately defined EKU/SAN/policy and separation-of-purpose; default to distinct signing intermediates.
9. Enrollment/join flow must never accept arbitrary self-signed peers or disable verification. Preferred remote-node flow: generate private key/CSR on the node, authenticate the join request with a one-time scoped bootstrap authorization or controlled offline CSR transfer, approve the role/hostname on Master, sign the CSR, and return only the leaf certificate + chain. The node private key never leaves that node.
10. Support certificate expiry monitoring, renewal before expiry, overlap during rotation, revocation/disablement, and audit records for node enrollment and trust changes. CA compromise procedures must permit replacement of the CA and rotation of every dependent leaf.

The private CA certificate is the common trust anchor, not a common shared private key/certificate. Sharing one service private key across Master, NATS and DB would make any one host compromise compromise all identities and make per-node revocation impossible.

### Installer ports and topology checks

The installer must display required inbound/outbound connections per selected role. At minimum:
- Agent→NATS customer-facing TLS/WSS endpoint: typically TCP 443 if configured there.
- Master→NATS internal client endpoint: private network, TLS/mTLS.
- NATS↔NATS cluster routes: private network, TLS/mTLS (default route port must be explicitly documented/configured).
- Master→database: private network, TLS certificate verification and DB authentication (SQL Server default instance commonly uses TCP 1433, but the customer may configure another port).
- Administrator→Master web/API: configured HTTPS endpoint or customer-managed trusted reverse proxy.

Do not imply that any protocol becomes HTTP-compatible simply because it listens on TCP 443. NATS native TLS on port 443 may be blocked by HTTP-only proxies. Offer WSS on TCP 443 for environments that permit WebSocket upgrades, and test the customer's proxy/load balancer path. NATS's client, WebSocket and cluster TLS blocks must all be configured independently.

### Current status

- Current installer: all-in-one Master + SQLite only.
- Workstation-driven local browser Setup UI for clean Debian 13 Basic-profile installation and first-admin bootstrap: implemented. The guarded single-node Euryphos application update is also implemented. Existing-deployment repair/reinstall, expansion, arbitrary reconfiguration, node/topology changes and multi-node lifecycle operations remain unavailable.
- Remote NATS install/configuration and Master connection: NATS not yet integrated in Go code or installer.
- External SQL Server backend: not implemented; customer installation remains future option.
- Private service CA, node CSR enrollment, mTLS enforcement, certificate rotation/revocation: architecture specified, not implemented.
- Existing agent HTTP polling remains the only working connection protocol; persistent NATS transport is not implemented.

---



## 20. Setup lifecycle workflow and persistent Main Server Maintenance

### Product boundary

There are three distinct areas. Setup is not just a first-install form, and it is not the ongoing maintenance interface.

1. **Setup UI — deployment lifecycle, invoked on demand.** Used for initial installation, reinstall/repair, deployment expansion, topology/configuration changes, and coordinated upgrades of Euryphos server components. It runs only for the selected operation and exits after completion.
2. **Main Server → Maintenance — persistent operations.** Served continuously by the always-running Main Server. It provides ongoing server administration and issues a secure one-time handoff code when the operator needs to pair a locally started Setup session with this Master.
3. **Main Console — fleet operations.** Device inventory, groups, policies, jobs, endpoint status/performance and fleet audit remain focused on managing the customer's computers.

Do not build a second always-running Setup/Maintenance daemon. Do not put server administration into endpoint pages. Setup is an on-demand workflow; Maintenance is a persistent area of the Main Server.

### Setup UI — deployment lifecycle

Setup must be available for these lifecycle scenarios:

**Initial installation**
- Select Basic or Custom deployment.
- Configure supported role placement for Master, Database and NATS.
- Configure local or remote hosts, FQDN/IP, ports, data paths, listeners and trust configuration.
- Import customer certificates or generate an internal Euryphos service CA and initial role certificates.
- Validate DNS, network reachability, service endpoints, certificate chains, SAN/EKU and version compatibility.
- Create the first primary server administrator only after the initial server configuration is validated.
- Install/start the selected Euryphos-managed components and provide the Main Console and Server → Maintenance addresses.

**Reinstall or repair**
- Reinstall/repair one component or the server stack without automatically erasing its configuration, certificates, database or administrator accounts.
- Detect existing installations, record the current versions and component roles, and present exactly what will be replaced.
- Back up configuration, certificate metadata/material (securely), database and any component state affected by the operation.
- Distinguish application reinstall from clean deployment reset/data purge. Destructive reset requires a separate explicit confirmation and backup warning.
- Preserve user accounts, sessions where compatible, device identities, inventory, jobs, audit and customer settings unless the operator explicitly chooses a supported reset operation.

**Expansion and cluster changes**
- Add or remove supported Master instances, NATS nodes or other Euryphos-managed server components.
- Expand a NATS cluster or change supported node membership and connection routes.
- Change role placement, endpoints, listeners, network settings and service trust relationships.
- Validate cluster membership, unique node identity/certificate, connectivity, authorization, version compatibility, capacity prerequisites and health before committing changes.
- Show which services and agents may experience reconnection or interruption. Do not promise session migration or zero downtime unless the particular topology has been tested to provide it.
- For an unsupported role/topology (for example, external SQL Server before the adapter ships), fail clearly before changing the deployment.

**Configuration changes**
- Allow supported changes to current deployment configuration, including role endpoints, cluster topology, service ports, trusted CA roots and component settings.
- Distinguish application settings that can safely be changed in Main Server → Maintenance from deployment/bootstrap configuration that changes how components connect or trust each other.
- Require a pre-change snapshot, validation, explicit review and rollback path for topology, network, trust-root or persistent storage changes.

**Coordinated server component upgrades**
- Setup is the deployment-level workflow for upgrading Euryphos server components, individually or as a coordinated compatible set. This includes the Master application, NATS integration/broker where Euryphos manages its version, server-side APIs/web assets, database adapter/schema and other Euryphos-managed server components as they are implemented.
- Read the current deployment manifest and component versions; compare them with the selected release's compatibility matrix and upgrade prerequisites.
- Identify dependency ordering, schema changes, certificate/configuration format changes, required backups, expected downtime, rollback limits and agent reconnection impact.
- Stage downloads/packages and verify authenticity/integrity before service interruption.
- Create and verify backups before any irreversible state/schema transition.
- Upgrade components in a defined order, coordinate schema/application compatibility, start/reload only affected services, then run health checks and cross-component TLS/connectivity tests.
- Do not allow unsupported mixed-version combinations. Where a rolling upgrade is supported, state that explicitly; otherwise use a controlled maintenance window and coordinated restart.
- Keep the previous component versions and configuration available for rollback when schema compatibility permits. If a migration is irreversible, disclose the boundary and require a verified recoverable backup before proceeding.
- A failed health check must stop further rollout and invoke the planned rollback/recovery path; never report success based only on a process starting.

Customer-managed external database engine upgrades are controlled by the customer and the database vendor. Setup may detect/report supported engine and schema compatibility and coordinate Euryphos-owned adapter/schema changes only when implemented, but it must not silently upgrade or patch a customer's SQL Server installation. Similarly, any third-party service not installed/managed by Euryphos remains customer-controlled unless an explicit supported management integration is developed.

### Invocation, lifetime and security

- Initial Setup is launched by the installer or explicitly by a host administrator. For an existing Master, an authorized Maintenance administrator issues a short-lived Setup handoff code under **Deployment**; the operator starts Setup on the workstation and redeems the code after verifying the SSH host key.
- The handoff is a scoped pairing mechanism, not remote workstation process launch. Maintenance remains the persistent service; Setup is not a permanent daemon.
- Setup listener should default to loopback-only (proposed 127.0.0.1:8090) and be accessed through the local console or SSH port forwarding. Do not expose an unauthenticated setup listener to the public internet.
- Require host-level authorization for operations that replace binaries, change service topology, modify trust roots, or alter persistent storage. A Main Server session alone must not grant arbitrary operating-system command execution.
- The browser-facing Setup process must not run as root. Use a narrowly scoped privileged helper/installer executor with a strict operation allowlist; validate operation schemas, component IDs, file paths, service names, certificate roles and requested target versions. Never provide arbitrary shell execution.
- Stop and disable the temporary listener after the lifecycle operation succeeds, fails safely or is cancelled. Preserve an auditable operation record in Main Server maintenance history.
- For interrupted/retried operations, persist a durable lifecycle state/journal so the operator can see which steps completed and safely resume or roll back; do not blindly repeat non-idempotent schema migrations or node enrollment.

### Main Server → Maintenance — always running

Ongoing server-side administration belongs in a persistent **Server → Maintenance** area served by the Main Server. It remains available after installation and does not require Setup for routine tasks.

Include:
- **Certificates:** inventory and inspect certificate role, issuer, fingerprint, SAN/EKU, expiry and trust status; upload/replace certificates and chains; generate renewal CSRs; initiate renewal/rotation; validate changes; stage files atomically; reload only the affected service; verify connectivity; and roll back if checks fail. Never display or export private keys. Routine leaf renewal/replacement belongs here; changes to deployment trust architecture or CA roots may trigger a Setup lifecycle workflow.
- **Administrator accounts:** create/disable ongoing administrator and enrollment-only accounts, manage roles and permissions, and reset administrator passwords. First-primary-admin bootstrap creation is handled by Setup only during new installation.
- **Password recovery:** provide authenticated admin-driven resets when an authorized administrator is available. Retain a host-administrator/root break-glass recovery method if the Main Server UI cannot be authenticated or reached. A forgotten password must not require reinstalling or changing the deployment.
- **Server services:** view component health and approved start/stop/restart/reload controls for Euryphos-managed services, with confirmations and audit records.
- **Database operations:** connectivity/health, backups, restore, retention, integrity checks, optimize/checkpoint, maintenance status and safe storage management.
- **Server configuration:** ordinary application-level settings, operational limits and status. Bootstrap connection secrets and private key material remain in protected host configuration/secret storage, not ordinary application settings.
- **Deployment operations:** display the current deployment manifest, nodes, component versions and compatibility/health status. Provide explicit launch actions for Setup when reinstall, repair, expansion, topology changes or coordinated upgrades are needed.
- **Audit:** log administrator account changes, password resets, certificate operations, configuration changes, service operations, backup/restore and lifecycle orchestration.

This is server-management functionality, not device management. It belongs in the persistent Main Server UI under a dedicated Server → Maintenance/Deployment navigation group, separate from Devices, Groups and Jobs.

### Main Console — fleet operations only

The normal fleet area remains responsible for:
- Device inventory, discovery, identity and lifecycle.
- Device groups, targeting, policies and configuration assignment.
- Fleet jobs, approvals, command dispatch, execution results and verification.
- Endpoint heartbeat, online/offline status and performance telemetry.
- Fleet and device audit/reporting.

Do not put server service controls, database maintenance or administrator password reset forms on Devices, Groups or Jobs pages. The fleet UI and Server → Maintenance area may share the authenticated Main Server application, but must use explicit authorization checks and distinct routes/pages.

### Certificate and service-trust workflows

During initial installation or a deployment-level trust change in Setup, the operator chooses either customer-provided PKI or a generated Euryphos internal service CA.

**Import customer PKI:**
- Import the CA/public certificate chain and the role certificate chain.
- Prefer generating each service private key on its destination host and creating a CSR there. Submit the CSR for signing and import the signed leaf certificate plus issuer chain.
- Support PEM certificate/chain and private-key handling as the first format. Additional formats can be added only with secure passphrase handling.
- If an existing private key must be imported, accept it only through a protected upload path, never echo/log/display key bytes, write it with strict ownership/modes, and clear temporary buffers/files. Do not distribute a customer CA private key to service nodes.

**Generate internal Euryphos service CA:**
- Use an offline root CA plus a distinct online issuing intermediate. Create and retain the root private key on an administrator-controlled offline workstation or HSM-backed trust authority; install only the root public certificate on the Master.
- Generate the intermediate private key on the Master and protect it root-only for use by a fixed-purpose host signer; the Main Server process cannot read it.
- Generate each service's private key locally and issue a unique leaf certificate with role-specific EKU, DNS/IP SANs and the deployment/node-bound URI SAN where required.
- Distribute only the CA public certificate and each service's own leaf certificate.
- Never share one leaf certificate/private key between Master, NATS or other services.
- Show root/intermediate and leaf fingerprints, issuers, SANs, EKUs and expiration in the Setup review summary. Warn that every participant must trust the public CA chain; the root private key remains offline.
- Establish expiry monitoring, renewal, rotation, revocation and audit as persistent Server → Maintenance functions.

Separate certificate purposes:
- Public/browser HTTPS certificate.
- Internal service CA and service-role certificates (Master↔NATS, NATS cluster, external database server trust).
- Agent/device identity CA and per-device certificates.
- Server public data-encryption certificate used to wrap agent telemetry file keys.

Master↔NATS connections require mTLS plus NATS authentication and subject-level authorization. NATS cluster routes require their own mTLS configuration. Master↔SQL Server uses TLS with server certificate/hostname validation and separate least-privilege DB authentication; do not assume the normal SQL Server TDS client-authentication model is identical to NATS mTLS. Never bypass certificate verification or trust arbitrary self-signed peers. A certificate issued by the internal CA must not imply unrestricted message permissions.

Initial certificate generation/import and trust topology changes belong in Setup. Routine leaf certificate expiry monitoring and renewal/replacement belong in Server → Maintenance. A CA replacement or trust-root topology migration may require launching a reviewed Setup lifecycle operation.

### Admin bootstrap and account lifecycle

- Workstation Setup creates the first primary administrator only during a new installation, after the Master passes its health check and the users table is empty.
- Bootstrap creation closes permanently after the first successful primary-admin creation. The Main Server has no hosted `/setup` page; its bootstrap API rejects non-loopback callers.
- Setup is not used for routine administrator creation, role changes, enablement or password resets.
- Maintenance → Accounts now exposes authenticated account creation, administrator/enroller role changes, enable/disable and administrator-driven password reset. Maintenance also exposes a self-service password-change screen for a signed-in administrator.
- The primary administrator cannot be disabled or demoted. Active administrator safeguards remain in force. Role/password/disable mutations revoke target sessions, and account creation/role/enable/disable/reset events are audited. Self-service password change requires the current password and a new password of at least 15 characters; it updates the Argon2id verifier, revokes every active session, clears the current browser cookies and writes a success audit event. Incorrect current-password attempts are audited; password-change requests require the signed-in session and CSRF proof.
- The host-root break-glass password-reset path is the installer `reset-password` action, which invokes the server's `reset-primary-password` CLI. It is the supported browser-independent recovery path; it does not stop/restart the server or remove customer data.
- Authenticated self-service password change is implemented at `POST /api/v1/auth/password` and in Maintenance → Change my password. There is no email/SMS/identity-provider reset channel; the login page directs a locked-out primary administrator to the host-root installer `reset-password` action. Do not expose an unauthenticated web reset endpoint.
- Reinstall/upgrade/expansion must preserve existing administrator accounts and credentials unless the operator explicitly selects a separately reviewed destructive reset. Setup must not silently create a second primary administrator.

### Typical Setup lifecycle flow

1. Host administrator invokes Setup from the installer or Server → Maintenance.
2. Setup reads the current deployment manifest and identifies current versions, roles, nodes, endpoints, certificate trust and health.
3. Operator selects the task: install, reinstall/repair, expand, remove/replace a node, reconfigure, upgrade one component, or coordinated upgrade.
4. Setup validates platform support, compatibility, resources, network paths, certificates, database capabilities and prerequisites.
5. Setup presents exact changes, dependencies, backup plan, outage/reconnect impact, rollback limits and unsupported selections.
6. Operator approves the operation; Setup snapshots relevant configuration/state and verifies required backups.
7. Setup stages and applies changes in a controlled order, verifying each stage before proceeding.
8. Setup performs cross-component health/TLS/connectivity/version checks. On failure it stops rollout and executes the defined rollback/recovery plan.
9. Setup writes the final deployment manifest and operation audit, then closes its temporary listener.
10. Main Server → Maintenance displays the updated deployment status and component versions.

### Current implementation status and migration constraints

- The Main Server now has a distinct Maintenance navigation area and landing page. Account administration and the audit-log link are separated from fleet navigation.
- Maintenance → Accounts supports account listing/creation, administrator/enroller role change, enable/disable and admin-driven password reset. Primary-account and active-admin safeguards, session revocation and audit writes are enforced server-side.
- The workstation-driven Setup UI remains an on-demand local application. Its existing-deployment single-node Euryphos application-update workflow and durable journal are implemented. Main Server → Maintenance now issues a five-minute single-use handoff code; the operator starts Setup locally, connects to the Master over host-key-verified SSH, then redeems the code through an SSH direct-tcpip connection to the Master API loopback listener. The handoff is audited and binds the deployment/Master identity. The server does not start a workstation process.
- The root/installer `reset-password` action is the break-glass route for a forgotten primary password or unavailable browser session, and its command is shown on the login page. Self-service password change and administrator-driven resets are implemented for authenticated accounts.
- The Maintenance area now includes SQLite database status, integrity/foreign-key checks, optimize/passive checkpoint, verified manual backups, host-side restore, validated operational settings, a read-only deployment manifest view, filtered Maintenance audit and read-only leaf-certificate and CA trust-hierarchy inventories (merged PRs #9 and #10). Certificate issuance/renewal/replacement/rotation/revocation, CA root/intermediate lifecycle and privileged systemd controls remain outstanding. The secure Maintenance-to-Setup one-time workstation handoff is implemented; automatic process launch on the workstation is intentionally not provided.
- Existing first-admin and password recovery mechanisms must not be removed until replacements are tested and an upgrade-safe transition is available. Prevent administrator lockout.
- Do not leave the workstation Setup process/listener running after a lifecycle operation completes. A subsequent operation requires explicit authorized invocation.
- NATS connection tier and external database support remain unimplemented; Setup must not offer a role or engine as operational until its corresponding runtime integration is implemented and qualified.


---

## 21. Documentation authority and consolidated implementation backlog

The repository documentation has three distinct jobs:

- `README.md`: short public-facing overview, product boundaries, architecture direction and current limitations.
- `docs/PROJECT_HANDOFF.md`: canonical detailed continuation context, source map, architecture decisions, API behavior, current implementation facts and engineering constraints.
- `docs/IMPLEMENTATION_BACKLOG.md`: consolidated outstanding implementation inventory, dependency-oriented sequencing and acceptance criteria. This is not yet the owner's final phased implementation plan.

### Final product boundary: Setup, Maintenance and Main Console

These responsibilities are intentionally separate and this section supersedes any earlier wording in this handoff that conflates them:

1. **Setup — deployment lifecycle, invoked on demand.** Initial install, reinstall/repair, expansion, component placement, topology and deployment configuration changes, trust topology changes, and coordinated upgrades of Euryphos-managed server components. It performs a selected lifecycle operation and exits. It is not a permanent daemon or day-to-day maintenance UI.
2. **Main Server → Maintenance — persistent server operations.** Always available as part of the running Main Server. It handles ongoing server administrator account creation/disablement/role changes, password resets and recovery, certificate inventory and routine leaf renewal/replacement, service health and approved controls, database maintenance/backup/restore, operational settings, audit, deployment status and issuance of an explicit local Setup handoff code. The operator starts Setup on the workstation; the Master does not launch it remotely. Retain a host-administrator break-glass recovery path.
3. **Main Console — fleet operations.** Endpoint inventory, discovery, groups, policies, jobs, device status, performance and fleet reporting. Do not put server administration or server service/database controls in endpoint workflows.

The first primary administrator is created only during initial Setup, after deployment configuration is validated and only while no primary administrator exists. Bootstrap closes after success. Ongoing account administration and password reset/recovery belong in Main Server → Maintenance, not Setup and not fleet pages. Aggregate expiry/trust attention counts from P1.6.4d are implemented in merged PR #11. Proactive email/SMS/webhook notifications and approval-bound renewal/replacement operations remain outstanding. Existing routes and CLI recovery must remain until their replacements have passed fresh-install, upgrade and recovery tests.

### Setup lifecycle scope

Setup is a temporary workflow started by the initial installer or explicitly by an authorized host operator. For an existing Master, Main Server → Maintenance issues a one-time handoff code that pairs a locally started Setup session to that deployment over verified SSH. Setup must support the following as their underlying component integrations become available:

- Basic all-in-one and supported Custom role placement; colocating roles remains valid.
- Initial install, reinstall, repair and replacement of Euryphos-managed components.
- Adding/removing nodes and expanding supported Master/NATS deployments.
- Changing endpoints, role placement, listeners, ports, data paths and deployment trust.
- Coordinated upgrade of Euryphos-managed Master, NATS integration/broker, API/web assets and Euryphos-owned schema/adapter components.
- Compatibility and resource checks, pre-change snapshots/backups, review/approval, staged operations, health checks, durable progress and rollback/recovery.
- Customer PKI import or Euryphos private service CA generation, initial role certificate provisioning and trust topology changes.

A feature/topology must not be selectable until its component runtime, installer, health check, upgrade/rollback contract and tests exist. Remote hosts are separately provisioned through an explicit host-local role installer or approved workflow; Setup must not silently SSH into them or copy private keys. Customer-managed database engine upgrades remain the customer's responsibility.

### Implementation backlog is authoritative for remaining work

See [IMPLEMENTATION_BACKLOG.md](IMPLEMENTATION_BACKLOG.md). It consolidates the outstanding work across:
- Lifecycle contracts, deployment manifest, privilege boundaries and Setup invocation.
- Setup UI and initial administrator bootstrap.
- Persistent Main Server Maintenance and safe transition of existing account/recovery functions.
- PKI, certificate upload/generation, service identity, TLS/mTLS and renewal.
- NATS runtime and agent persistent connectivity.
- SQLite maintenance, retention/archive and backup/restore.
- External SQL Server backend, distributed Master/HA and cluster operations.
- Agent durable local state, endpoint identity, least privilege and platform installers.
- Job safety, patch/software/configuration management and telemetry/performance UI.
- RBAC/MFA/SSO, security review, scale, failover and disaster-recovery qualification.

The suggested sequence in the backlog is dependency-oriented only. The project owner will later create a concrete phase plan with scope, testable deliverables and acceptance gates. Keep each implementation increment small enough to build, test and review independently.

### Milestone-based development and continuation rules

The default work unit for Euryphos is a complete milestone, not a single small task.

- Read this handoff and `docs/IMPLEMENTATION_BACKLOG.md` before starting a milestone. Select the next dependency-ready scope and record its objective, included work, exclusions, dependencies, acceptance criteria, validation matrix and external prerequisites in the backlog.
- Batch related code, tests, CI guards, installer/package changes and documentation into one milestone branch and normally one consolidated pull request. Split work only for a real dependency, safety, ownership or reviewability reason.
- Continue automatically through routine subtasks within that approved scope. Do not ask the owner to approve every file, test or minor implementation decision. Pause for material product-direction choices, credentials/access, live/destructive authorization, unresolved safety ambiguity or an external prerequisite.
- Run focused checks while implementing and the full required CI once against the final PR head. Avoid repeated full CI cycles for isolated edits unless required by a failed check or repository policy.
- At milestone completion, update README (short summary), implementation backlog (status and next scope) and this handoff (technical detail, exact commits/CI evidence and continuation instructions) together.
- Maintain separate evidence states: planned, implemented, unit/integration tests passed, GitHub CI passed, disposable-target qualified, and production-ready. CI is not real-host qualification; do not promote one state into another.
- Prefer one milestone PR with several coherent commits over a stream of tiny PRs. Preserve traceability and rollback; never combine unrelated features merely to reduce PR count.
- Continue to the next unambiguous milestone after closing the current one. Do not wait for another prompt between ordinary milestones unless the next scope requires an owner decision or external access.
- Throughput does not override project constraints: Go-first implementation, SQLite, Debian 13 Proxmox CT as the initial server target, no Docker Compose requirement, no host OS/package upgrades, least privilege, explicit approvals, data preservation and fail-closed recovery.

P1.6.4.5 is implemented and merged in [PR #27](https://github.com/gitarman94/Euryphos/pull/27), commit `9e0b2a93dd34e42efdd9fce3553531427e3900aa`; CI run [#46767560420](https://github.com/gitarman94/Euryphos/actions/runs/46767560420) passed. It adds bounded CRL generation signed by the online issuing intermediate and explicit leaf revocation checks against a supplied current CRL. It does not change existing runtime certificate validation.

P1.6.4.6 implementation in [PR #30](https://github.com/gitarman94/Euryphos/pull/30) adds `internal/pki/protected_crl_linux.go` with a fixed `/etc/euryphos/pki/trust/intermediate.crl.pem` path, strict root ownership/mode validation, bounded no-follow reads, same-directory atomic inode replacement, file and directory fsync, issuer/signature/freshness validation, and monotonic CRL numbers. The root-only `euryphos-pki` operations `ensure-crl`, `inspect-crl`, and `revoke-certificates` create an initial empty CRL, return public metadata, append serials without removing existing revocations, and refresh an expired but signature-valid CRL with a higher number while preserving every revoked entry. Runtime validation remains strict-current; the separate update inspector is only for controlled recovery and never accepts stale identities. `internal/pki/revocation_identity.go` adds `ValidateIdentityCertificateWithCRL`. `configure-nats` and `activate-master-nats` now require a current CRL and reject revoked server or client identities. The Setup SSH helper allowlist includes only these named operations. A missing CRL deliberately blocks NATS configuration/activation; initialize one after CA installation before using those flows. No browser/customer-PKI runtime behavior is changed in PR #30. PR #31 extends `GET /api/v1/maintenance/certificates` with `crl_status` and renders an Internal CA revocation list panel under Main Server → Maintenance → Certificates. Public fields include current/stale/not-initialized/invalid/unavailable status, issuer subject, CRL number, thisUpdate, nextUpdate and revoked count. The API does not return CRL bytes, private keys or sensitive filesystem paths. Tests cover missing CRL, current CRL, corrupt CRL, missing issuer and private-key non-disclosure. Both PRs passed full CI: [#46769305930](https://github.com/gitarman94/Euryphos/actions/runs/46769305930) and [#46769782798](https://github.com/gitarman94/Euryphos/actions/runs/46769782798). P1.6.4.6 browser HTTPS enforcement merged in PR #32 at `505ecb6fab494723ca10d5acee22d3259370526c`; full CI passed in [run #46771105052](https://github.com/gitarman94/Euryphos/actions/runs/46771105052). Issue [#28](https://github.com/gitarman94/Euryphos/issues/28) is closed for code completion; the separate disposable Debian 13/systemd qualification is still open. PR #32 adds and merges browser HTTPS startup enforcement in `cmd/euryphos-server/tls_runtime_linux.go`. After the existing explicit certificate/key/trust/SAN validation succeeds, the loader checks whether the browser leaf issuer is the reserved Euryphos intermediate identity and whether the direct issuer certificate exactly matches the installed intermediate. If it does, a current signature-valid CRL is mandatory and `ValidateIdentityCertificateWithCRL` rejects revoked leaves. Missing issuer chain, missing CRL, stale CRL, invalid signature or revoked leaf fails startup. A customer-PKI chain with a different direct issuer remains on the existing explicit trust/identity path; matching subject text alone is not enough to classify it as Euryphos-issued. Tests cover missing/current/revoked/stale CRLs and customer-PKI compatibility. No arbitrary network CRL fetching or OCSP is added. Disposable Debian 13/systemd qualification remains outstanding. P1.6.4.4g's actual systemd/broker/restart/SSH/reboot failure matrix still requires a disposable Debian 13/systemd target and remains unqualified until run there.

### Documentation and implementation discipline

- Keep this handoff synchronized with actual code, CI and deployment behavior.
- Do not describe planned Setup, Maintenance, PKI, NATS, SQL Server, retention, telemetry or agent functionality as implemented.
- Do not remove transitional administrator bootstrap or password-reset routes until their replacement and upgrade path are tested.
- The Euryphos product is intended to be 100% free. Optional infrastructure/database software may be separately licensed by its vendor/customer; do not introduce Euryphos per-device, per-server, per-connection or feature licensing fees.
- Use the backlog as the source for future phase planning rather than creating another overlapping roadmap document.


---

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

It binds to `127.0.0.1:0`, prints the random local URL, and opens the default browser. Use `--no-browser` to suppress automatic browser launch. The app only accepts loopback peers and requires a random per-run header token for its local API. It does not listen on a network interface and does not require the remote server to host a GUI.

### Initial remote connection

- Operator enters target hostname/IP, SSH port, SSH username and one of password, workstation private-key file or SSH agent authentication.
- SSH usernames accept UPN/down-level AD-style forms such as `user@domain` and `DOMAIN\\user` when the remote sshd/PAM policy is configured to authenticate them.
- GSSAPI/Kerberos and Microsoft Entra/Azure-specific SSH authentication are not integrated in this first build. Do not claim federation support based only on accepting a domain-qualified username.
- On unknown host key, Setup displays its SHA-256 fingerprint and requires the operator to verify it via the remote console or another trusted channel before trusting it. Accepted key is added to the workstation's `~/.ssh/known_hosts`; changed/mismatched existing keys fail closed.
- Inspects `/etc/os-release`, architecture, systemd, apt and root privilege. Current supported target is Debian 13, and the account must be root or have non-interactive sudo to root.
- Measures CPU using the visible cgroup quota where available, memory using the cgroup limit where exposed (otherwise labels it as visible system memory), and total/free capacity on the `/var/lib` filesystem. It surfaces the same CPU, RAM and disk baselines used by the installer; undersized resources warn but do not automatically block a small test deployment.
- Checks TCP 80 (Agent/API) and TCP 8080 (web UI) from the target's listening sockets. Either occupied port blocks Setup before install mutation.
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

The UI currently offers an executable Basic profile only: **Master + embedded SQLite on the connected Debian 13 host**. The Custom selector is disabled, not merely blocked at the final install button, because NATS, remote SQL Server, multiple Master and multi-node installer/rollback paths do not exist yet. Do not describe NATS as installed by Basic.

After the operator approves the reviewed plan, the workstation controller:
1. Transfers the exact installer bytes held by the plan over the authenticated SSH session to a uniquely scoped temporary file.
2. Runs those bytes on the target with `EURYPHOS_SOURCE_BUILD=1` and the reviewed `EURYPHOS_SOURCE_SHA`, as root or with `sudo -n`.
3. Collects remote output and checks `http://127.0.0.1:80/api/health` from the target over SSH after install.
4. Uses the installer's existing local manifest creation path. Master manifest default remains `/var/lib/euryphos/deployment/manifest.json`.

The local controller requires workstation and remote host connectivity to GitHub and Debian package repositories for this source-build workflow. A packaged signed workstation binary and offline artifact bundle are future release work.

### First primary administrator creation

The Main Server-hosted `GET /setup` page and `/assets/setup.js` route have been removed. After the Master health check succeeds, the workstation Setup UI asks for the first primary administrator and posts the JSON request through SSH to the Master localhost endpoint `http://127.0.0.1:80/api/v1/auth/setup`. The request body is streamed to remote `curl` stdin; the password is not placed in the shell command, persisted in the manifest or stored in remote config.

The server-side `POST /api/v1/auth/setup` endpoint now rejects non-loopback source addresses. It still checks that no administrator exists and uses the existing password validation/hash/audit behavior. Login UI for an uninitialized server explains that initial Setup must be run from the workstation.

Ongoing account creation, role/enablement changes and administrator-driven password resets are provided under Main Server → Maintenance → Accounts. The login page directs a locked-out primary administrator to the root installer `reset-password` path; signed-in administrators can change their own passwords in Maintenance. Database maintenance/backup/restore, validated operational settings, read-only deployment status and Maintenance audit filtering are available for the current SQLite Master. Do not confuse first-admin bootstrap with ongoing account administration.

### TLS/certificates and limitations

- No HTTPS Master URL is needed to bootstrap a blank target. SSH encrypts the workstation-to-host connection before Euryphos is present.
- The Main Server now has an opt-in HTTPS listener for the browser console and same-origin browser API. It consumes the provisioned Master browser certificate from protected storage; HTTPS is disabled by default and does not secure the legacy agent/Setup HTTP API.
- Customer certificate import and Euryphos two-tier CA provisioning for the Master browser identity, plus typed internal-service CSR/import/issuance workflows, are implemented. Certificate inventory/expiry monitoring in Maintenance, leaf replacement/rotation/revocation, endpoint mTLS, internal-service/NATS mTLS and agent secure enrollment remain unimplemented.
- Custom topology layout, node addition/removal, remote SQL Server, NATS, multi-Master, Windows remoting and coordinated multi-node upgrades remain unimplemented. The private persistent Setup operation journal is implemented (schema v4); distributed operation records and execution remain gated by later P2/P3 prerequisites.
- Existing-cluster Setup now supports the bounded single-node Debian 13 + embedded SQLite upgrade lifecycle through a separate approved workflow; it still refuses to route an existing deployment through the clean-install path. Unsupported repair, arbitrary reconfiguration, component placement, node/topology changes and multi-node actions remain blocked.
- `scripts/cluster-update.sh` is an interim CLI helper for an already-running single Master. It retrieves the manifest using the Master HTTPS API, so it requires a valid, workstation-trusted HTTPS certificate. It is not the clean-install bootstrap path, and it is not a multi-node updater.

### Current validation and remaining P1.5 gates

The Basic single-node P1.2 installation path remains implemented: measured CPU/RAM/disk, required-port and GitHub facts; isolated APT repository preflight; SHA-256-bound plan/review; one-time approval; execution of the pinned installer bytes; health verification; and first-primary-admin bootstrap. The existing-deployment P1.5 path now adds the saved-review/typed-approval workflow, signed release verification, protected staging, inactive publication, final recovery snapshot/off-host verification, one-shot activation, compensating rollback, terminal receipt journaling, read-only interruption inspection and typed journal-only reconciliation.

Full CI for the activation/reconciliation implementation passed at commit `8ebf2f4362d0a4d48d42008d4cf65e4590cd3a77` ([run 46550629857](https://github.com/gitarman94/Euryphos/actions/runs/46550629857)). It runs `go test ./...`, `go vet ./...`, embedded Bash syntax and approval-order guards, Linux release packaging/provenance checks, server/Setup builds and Windows/macOS Setup cross-compilation.

Remaining gates:
1. **Real signed release:** no production Euryphos tag or GitHub Release exists. Create one only after explicit owner approval, then verify both architecture assets, `SHA256SUMS` and SLSA attestations.
2. **Real Debian 13 qualification:** run on disposable amd64 and arm64 systemd/SQLite hosts. Inject stop/start, link switch, unit replacement, daemon-reload, API/UI health, database restore, SSH loss, Setup termination and disk-full failures. Verify exact original service state and data recovery. CI tests do not replace this drill.
3. **Maintenance-to-Setup pairing:** implemented as a five-minute single-use code, hash-only SQLite storage, loopback-only redemption via the verified SSH channel, deployment identity matching and audit. The operator starts Setup locally; remote arbitrary process execution and reusable credentials remain prohibited.
4. **P1.5.5 multi-node lifecycle:** keep Custom/multi-node, node addition/removal, distributed upgrades, multi-Master, NATS and external SQL Server disabled until P2/P3 service identity/internal mTLS, messaging, database abstraction, component installers, remote authorization, dependency ordering, health and rollback contracts are implemented and qualified.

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

Dependency-gated items are still open: certificate issuance/renewal/replacement/rotation/revocation, CA root/intermediate rotation and recovery, agent/service mTLS, NATS runtime and privileged systemd start/stop/restart (requires a constrained host helper and service allowlist), and unsupported repair/reinstall/reconfigure, node and multi-node lifecycle actions. Read-only leaf and CA hierarchy inventories are implemented in merged PRs #9 and #10. The single-node Euryphos application-update transaction and one-time Maintenance-to-Setup handoff are implemented. Scheduled maintenance/retention/archive belongs to P4. The absence of email/SMS reset remains deliberate: the login page explains the host-root installer reset; no unauthenticated reset endpoint is exposed.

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

When SSH preflight detects an existing Euryphos installation, Setup offers **Inspect existing deployment**. It reads only the fixed path `/var/lib/euryphos/deployment/manifest.json` through the already verified SSH connection; the path and command are constants, not user-controlled shell input. This does not use the Master HTTPS endpoint and does not modify the remote host.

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
- the local Master health endpoint at `http://127.0.0.1:80/api/health`;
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
- The redemption endpoint refuses non-loopback peers. Workstation Setup uses the already-verified SSH connection's direct-tcpip channel to request the Master API at 127.0.0.1:80; it does not make a public API call or execute a remote shell command for the handoff.
- Redemption is atomic, single-use and audited. Setup first reads the deployment manifest over the same SSH connection, then checks that the redeemed deployment and Master node IDs match. Setup retains only paired deployment metadata and the SSH fingerprint; it never stores the handoff code.
- The operator starts Setup locally. The Main Server does not remotely launch a workstation process, browser-to-local arbitrary process execution is not exposed, and no SSH password/private key is carried in the handoff.
- Tests cover hash-only persistence, public/LAN rejection, expiry, replay rejection, audit records and local code-format validation.

### Remaining P1.5 work

The source implementation is in place for the supported single-node activation and reconciliation path, but P1.5 is **not production-qualified or fully closed**:

- **Product update/recovery drill:** no disposable Debian 13 systemd/SQLite target has completed an end-to-end Euryphos application update with destructive failure injection. Test service stop/start, release link, systemd unit/daemon reload, API/UI health, SQLite integrity/restore, SSH loss, Setup termination, disk-full and restart inspection/reconciliation. Verify exact Euryphos database/binary recovery and original service state. Do not update Debian or host packages in this drill.
- **Published Euryphos artifact check (later release task, not a coding gate):** the release workflow packages the Euryphos application, `SHA256SUMS` and provenance attestations. No public version has been published yet. Test the installer against a published Euryphos build when the product is ready for a normal release; this is not an operating-system update.
- **P2 service identity and TLS:** implement certificate lifecycle, HTTPS and verified internal service trust; leave TLS/mTLS-dependent topology unavailable until runtime and rollback checks pass.
- **P1.5.5 multi-node lifecycle:** node add/remove, distributed upgrades, Custom topology, multi-Master, NATS and external SQL Server remain disabled until P2/P3 service trust/internal mTLS, messaging, external database, component installer, remote authorization, dependency ordering, health and rollback prerequisites are delivered and qualified.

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
