# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-09  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

This is the compact engineering handoff. The [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) is the active task list; GitHub PRs/commits are implementation history. Keep completed PR narratives and CI logs out of project docs.

## Current state

- P0.3.1/#95 TTL acceptance and retry/replay coverage is complete. The separate ML-DSA delivery-expiry signer/key system was removed by owner decision; no offline signer-trust policy or signer lifecycle qualification remains. Debian 13 device identity, instruction code-signing trust, Server TTL/acceptance, install and NATS activation qualification remain under #22/#53.
- Server open issues: [#22](https://github.com/gitarman94/Euryphos/issues/22), [#53](https://github.com/gitarman94/Euryphos/issues/53), [#54](https://github.com/gitarman94/Euryphos/issues/54), [#107](https://github.com/gitarman94/Euryphos/issues/107), [#108](https://github.com/gitarman94/Euryphos/issues/108), [#137](https://github.com/gitarman94/Euryphos/issues/137). #95, #96 and #106 are closed; #96 was closed as not planned.
- P0.4 first-class foundations on Server main: Instructions have numbered revisions, explicit dispatch, target provenance, audit history and a Console workspace; Actions have an immutable catalog and fail-closed executor/platform eligibility; PR #139 adds immutable Question/Policy/Task revisions and planned Question/Task/Action Deployments with revision-pinned direct/group target snapshots; PR #141 adds non-enforcing Policy assignment plans; merged PR #142 adds a bounded `kind=inventory` Question evaluator and dispatch APIs. It pins an exact Question revision, resolves direct/group targets, queues the existing `inventory.refresh` Job per target, and snapshots only allow-listed inventory fields when that target's Job succeeds. Failed/expired/cancelled targets produce no answer. This does not create a parallel Agent protocol or bypass Job delivery expiry, acceptance, progress, cancellation or result handling. Schema v31 is additive. Questions with arbitrary command/shell/SQL definitions remain non-executable. Jobs remain the execution substrate, and per-device results are still transitional Job records rather than a separate durable Results lifecycle. **Merged PR #144 (squash commit `f4324bd054bb871d4f79e6d0cdcb955ea0c880c6`; 2026-12-09) adds the first Task run/execution lifecycle:** additive schema v32, per-device ordered step progression via existing Jobs/NATS outbox, Task activation and run list/detail APIs; Question steps use the bounded inventory evaluator; Action steps use their pinned revisions and fail closed where implementation/platform eligibility or payload requirements are not met. The stored `stop_on_error` / `continue_on_failure` mode applies independently per device. Expiry, confirmed Force Cancel and administrator `mark_indeterminate` update Task state in the same Job transaction. The PR explicitly rejects `service.control` because the Task step schema currently has no payload field. PR validation passed on implementation head `61073c1a43d6b0bf236b25a2082f9cb19d17af0a` (Go tests/vet, platform/installer checks, Linux packaging, builds/cross-compilation, SBOM/license/vulnerability scan, and live NATS mTLS enrollment). Post-merge main validation on `f4324bd054bb871d4f79e6d0cdcb955ea0c880c6` is in progress; production qualification remains separate. Broader Question evaluators and Console query workspace, additional Deployment lifecycle/cancellation/retry, active Policy evaluation/withdrawal, dynamic Policy reconciliation, package/signing delivery, custom Action authoring and approval enforcement remain open.
- Agent #47 staged renewal and #48 indeterminate interrupted outcomes are implemented on main and CI-verified. Paired Server/Agent certificate-rotation activation, 30-minute rollback overlap, atomic rollback/finalize, protected Linux Agent key backup and NATS reauthentication are merged and CI-verified. Server exposes finalized previous endpoint identities through an admin-only read-only retirement inventory (`GET /api/v1/maintenance/retired-device-certificates`). Merged PR #128 delivers Setup's scoped inventory capability, typed approval and root-only signed-CRL revocation/reconciliation for exact finalized retired identities. The Server application does not access CA private-key write paths.
- Both repositories are Go-first. Server uses SQLite for the supported single-host profile. Deployment target is a Debian 13 Proxmox CT; no required Docker Compose or PostgreSQL.
- Server and privileged Agent remain separate projects. No inbound Agent listener, Agent-to-Agent messaging or arbitrary relay/proxy.
- Code cleanup: removed the separate delivery-expiry signer; merged six Setup inspection handlers into their matching operation files; consolidated redundant PKI tests and platform stubs. Production Go functions now have brief purpose comments; security tests and audit behavior remain.

## Product direction and boundaries

Euryphos is a self-hosted endpoint/fleet management platform for broad device visibility, information gathering, persistent desired-state policies, controlled system actions and auditable outcomes.

- **Main Console:** fleet inventory/history, groups, Questions, Actions, Tasks, Policies, Deployments and Results.
- **Maintenance:** Server accounts/recovery, PKI, health, settings, SQLite operations, backups, audit and Setup handoff.
- **Setup:** install, repair, configure, upgrade and recover the Server deployment and managed components.
- Every enrolled device exists in the fleet independently of group membership. Groups are optional target collections, not an authorization boundary.
- Installed-software inventory is in scope. OS patch management is in scope where implemented. General application install/uninstall and software distribution are out of scope; Euryphos is not an SCCM replacement.
- Distinct first-class Questions, Actions, Tasks, persistent Policies, Deployments and Results are the target object model. Generic `jobs/job_targets` is a transitional execution substrate.
- Current supported deployment profile is Master + local SQLite + co-located NATS. Controlled broker/Master-mTLS activation is required before a deployment is Ready. Although component separation is an architectural objective, remote SQL/NATS, clustering, HA and other topology choices stay disabled until Setup supports their full trust, installation, health, upgrade, rollback and recovery lifecycle.
- The scale objective is to grow beyond one million endpoints without arbitrary hard-coded fleet ceilings. This is an objective, not a present capacity claim.

## Architecture and security invariants

- **Agent transport:** persistent outbound NATS over WSS/TLS on TCP 443. Agents do not poll the Master as the final design and never accept inbound Server connections. NATS is the message switch; SQL and encrypted Agent SQLite hold durable state.
- **Server readiness:** GET /api/health reports process/SQLite liveness and includes ready=false while required NATS messaging is disabled or degraded; GET /api/ready returns HTTP 503 until SQLite, the operational Master NATS connection, the separate auth-responder mTLS connection, callback/bootstrap subscriptions and protected callout keys are healthy. Initial Setup separately verifies the activation journal, service enable/active state and messaging=nats-mtls before first-admin creation.
- **TLS identity:** TLS 1.3, hybrid P-384 + ML-KEM-1024 on qualified NATS paths, standard PKIX/DNS SAN verification plus exact provisioned SPIFFE URI verification, and `InsecureSkipVerify=false`. DEC-088 supersedes the earlier DEC-085 no-DNS exception.
- **Enrollment:** reusable shared bootstrap credential is extractable and bootstrap-only. Server allocates a new device UUID; Agent generates its private key locally; Server issues a unique certificate; no second administrator approval follows valid bootstrap.
- **Authorization:** broker derives Agent identity from its verified device certificate. Each Agent may access only its own authorized subjects and work. No cross-device access.
- **Instruction TTL:** Optional `jobs.delivery_ttl_seconds` sets a Server-owned deadline persisted with each claim. The Server uses its own clock to reject first acceptance after expiry. The Agent persists the received job and acceptance receipt before requesting acceptance; an exact `410 delivery_expired` response retires the unaccepted local claim. An acceptance already recorded before expiry remains valid and idempotent after the deadline. No separate expiry signature, key or trust snapshot is used.
- **Accepted-before-expiry semantics:** durable acceptance before the deadline remains valid after it. Wake-up/receipt is not durable acceptance. Unaccepted late delivery must not start. Agent time is not trusted as a signed Server timestamp.
- **PKI:** private keys stay on their destination host. Offline root private key never resides on the Master. Server process cannot read CA/signer private seeds. Key replacement is staged; cutover requires proof-of-possession, health verification and rollback. Revocation/CRL runtime must fail closed.
- **Agent state:** encrypted local SQLite for durable in-flight execution, accepted claims, results/progress, claim retirement and cancellation tombstones. Do not silently replay work whose outcome is unknown.

## P0.3 — TTL and durable acceptance

**Implemented:** plain Server-owned instruction TTL, persisted claim deadlines, Server-clock acceptance enforcement, encrypted Agent claim persistence and idempotent acceptance retry. Unaccepted claims expire; a previously recorded acceptance remains valid after expiry.

**P0.3.1 / #95 — complete.** Deterministic TTL-boundary and pinned-NATS lost-receipt/restart/replay coverage is merged.

**P0.3.2 / #96 — removed by owner decision.** The separate ML-DSA-87 delivery-expiry signer, key registry, protected key custody, Setup lifecycle, Agent trust endpoint/journal and signed-expiry envelope have been removed. No substitute signer or third trust system is required. Server #96 is being closed as no longer planned.

The two remaining cryptographic trust systems are the device certificate for Agent↔Server identity and the instruction code-signing certificates managed through the product certificate workflow. Instruction code-signing certificates remain a separate P0.4 requirement.

## Current implementation boundaries

- **Installer/Setup:** Linux enrollment uses NATS-only bootstrap. First-admin creation is gated on enabled/active Master mTLS and no pending activation journal. Debian 13 qualification remains open (#22/#53).
- **Transport:** WSS event/result/progress/lease paths are implemented. Claim acquisition, start acknowledgement, ordinary presence and inventory still use transitional HTTPS; migrate them in P3.1.1e.
- **Ingress:** Agent WSS is loopback-only. Public FQDN/DNS SAN, external ingress and Setup routing are not qualified.
- **Messaging:** NATS Core plus SQL outbox carries current work/results. Do not claim JetStream business consumers or Object Store package delivery.
- **Endpoint certificates:** staged renewal and proof-of-possession activation are implemented. The Server persists a 30-minute previous-identity rollback overlap; the Linux Agent backs up protected key/certificate files, switches only after activation, verifies NATS with the replacement identity and finalizes only after NATS is ready. Merged PR #128 adds the paired-Master retired-certificate inventory, Setup typed approval, root-only exact-rotation verification and signed-CRL mutation, with interrupted-operation reconciliation. Windows DPAPI rotation and disposable-host qualification remain.
- **CRL:** protected root-owned storage, Agent distribution and Server/Agent validation are implemented. #128 adds operator-controlled revocation of finalized retired endpoint certificates. The Server NATS authorization callout validates each TLS-verified Agent certificate against the installed direct issuer/current CRL before granting device-scoped permissions; pinned-NATS Server+Agent integration rejects CRL-revoked Agents on new sessions. PR #129 adds fail-closed callback tests. Merged PR #130 makes the Master NATS client validate its own certificate and the broker leaf against the current protected CRL on every new TLS handshake/reconnect. Merged PR #135 adds the distinct client-only `nats-auth` role. **Merged PR #136 closes the broker/runtime Master gap:** the callback responder now uses a dedicated `EURYPHOS_AUTH` account, separate mTLS identity/connection and protected XKey; callback requests/responses are encrypted; only the responder is in `auth_callout.auth_users`; the operational Master passes through the callback and is validated against the exact active protected identity, direct issuer and current CRL; device authorization remains UUID-scoped and CRL-aware. Server readiness requires both Master and responder connections, callback/bootstrap subscriptions and protected signing/encryption keys. Full Go tests/vet, real pinned NATS 2.15.3 integration, Linux packaging, security/configuration guards, builds/cross-builds and supply-chain CI passed in [run #5188](https://github.com/gitarman94/Euryphos/actions/runs/48351670553). **Remaining #107 gates:** owner decisions on stale-CRL freshness and already-established-session behavior, full Server/Agent TLS/NATS client-auth consumer inventory, and disposable Debian 13/systemd CRL replacement/distribution/restart/reboot/recovery qualification.
- **Targeting:** shared direct/group resolution and immutable provenance are implemented for generic Jobs and planned Question/Task/Action Deployments (merged PR #139). Each planned Deployment pins an exact object revision, resolves direct and group targets once, deduplicates devices, and persists immutable target rows, all inclusion sources and group-name snapshots. Membership changes apply to future plans only. Plans remain `planned` and do not enqueue work; generic Jobs remain the execution substrate. Persistent Policy assignments/reconciliation and AD/LDAP plus Linux-compatible directory attributes remain open under #54.
- **Execution results:** the Jobs detail API and Console expose paginated per-device structured results, hostnames, status counts and errors from existing `job_targets` rows. A separate first-class Results lifecycle, longer-term result history and retention controls remain P0.4 work.
- **Agent recovery:** interrupted execution reports indeterminate; uncertain work is never automatically replayed.
- **Platforms/operations:** native Windows process-tree CI passes, but full Windows Server–Agent–broker qualification remains. macOS is deferred. Disposable Debian 13 install, upgrade, restart, recovery and backup/restore evidence remains required.

## Repository source map

**Server**
- `cmd/euryphos-server/main.go`: routes, Server startup and core process.
- `cmd/euryphos-server/jobs.go` / job handlers: transitional job/claim execution API.
- `cmd/euryphos-server/job_acceptance.go`: durable claim acceptance.
- `cmd/euryphos-server/job_delivery_expiry.go`: plain TTL expiry/recovery helpers.
- `cmd/euryphos-setup/pki_workflow.go`: verified-SSH PKI and NATS Setup operations.
- `cmd/euryphos-server/nats*.go`, `internal/nats*`: NATS runtime, auth-callout, outbox/inbox and client/server config.
- `docs/IMPLEMENTATION_BACKLOG.md`: authoritative active backlog.

**Agent**
- `cmd/euryphos-agent/main.go`: service, cycle, claim execution and runtime startup.
- `internal/agentstate`: encrypted local journal/database.
- `internal/nats*`: WSS client/runtime and device-scoped messaging.

Check the current tree before relying on a path; the list above is a navigation aid, not an exhaustive inventory.

## Validation policy

Keep these evidence levels distinct:
1. Unit/SQLite/API tests.
2. CI Go test/vet/build, shell/static checks, package checks and cross-builds.
3. Live pinned-NATS integration using actual Server/Agent processes.
4. Disposable Debian 13/systemd/Proxmox host qualification.
5. Supported Windows target qualification.
6. Reproducible load/failure testing and product tuning.

Passing a lower level does not imply a higher one. Each regression fix must add a test that would fail on the old behavior. Expiry/renewal boundary tests use an injected clock. Never weaken authorization, signature, TLS or FOSS gates to get green CI.

## Immediate work order

1. **#22 / #53:** complete Debian 13 Master NATS activation, Linux NATS-only installer/package and recovery qualification.
2. **P0.4 / #54:** inventory Question dispatch and the first Task execution/Deployment activation lifecycle are merged (PRs #142 and #144). Next broaden typed read-only Question evaluators and the Console query/authoring/results workspace; define a typed Task Action payload contract (including `service.control` parameters); and complete Deployment cancellation/retry/restore semantics without weakening expiry, acceptance, audit, progress or result guarantees. Active Policy evaluation/withdrawal and dynamic-group reconciliation remain open.
3. **Endpoint identity:** qualify the merged Setup typed-approval retired-endpoint revocation workflow, including CRL replacement, Agent distribution, restart/reboot and recovery on disposable Debian 13. Pinned-NATS integration covers broker rejection of a CRL-revoked Agent on a new session; PR #130 covers the Master client's CRL checks on TLS handshakes. Broker-side enforcement for a copied static Master auth-callout identity is still unresolved under #107. Keep CA private-key access outside the Server application.
4. **#107:** obtain the CRL freshness/established-session policy decision and complete Debian 13 qualification.
5. **P3.1.1e / P9:** migrate remaining Agent operations to versioned NATS check-in/policy-sync contracts and maintain the cross-repository regression inventory.

P7.4's shared resolver is implemented for generic Jobs and planned Question/Task/Action Deployments. PR #141 adds Policy assignment-plan target snapshots but does not activate policies or define active-membership reconciliation. AD/LDAP and Linux-compatible directory-derived group facts remain open under #54.

## Decisions and unresolved constraints

The [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) is authoritative for owner-approved requirements, decision IDs, deferred scope and implementation status. This handoff does not duplicate that register.

Keep these choices open until the owner decides:
- Instruction code-signing certificates are an owner-approved P0.4 policy: each certificate is trusted only within its NotBefore/NotAfter interval; uploads are additive and distributed promptly; multiple developer certificates may coexist; explicit revocation overrides validity after an authenticated update.
- Delivery TTL default and duration; the implementation uses optional `jobs.delivery_ttl_seconds` and enforces it with the Server clock.
- Shared bootstrap credential scope, rotation/overlap and quotas (DEC-071).
- Policy language/runtime, trigger behavior, execution context, conflict/precedence and rollback.
- Administrator directory/federation, MFA and granular RBAC mapping.
- GPS default and remote-policy precedence.
- Formal assurance target, numeric performance/availability SLOs and supported remote topology.

Do not infer approval from implementation, proposed text or an assistant recommendation. Continue work that does not depend on an open decision; do not invent defaults.
