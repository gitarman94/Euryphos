# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-08  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

This is the compact engineering handoff. The [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) is the active task list; GitHub PRs/commits are implementation history. Keep completed PR narratives and CI logs out of project docs.

## Current state

- P0.3 implementation PRs and documentation cleanup are merged. Remaining P0.3 gates: certificate-bounded Agent trust/update behavior and Debian 13 Setup qualification (#22/#53/#96). The offline-trust policy is owner-approved; there is no separate snapshot-age timer.
- Server open issues: [#22](https://github.com/gitarman94/Euryphos/issues/22), [#53](https://github.com/gitarman94/Euryphos/issues/53), [#54](https://github.com/gitarman94/Euryphos/issues/54), [#96](https://github.com/gitarman94/Euryphos/issues/96), [#107](https://github.com/gitarman94/Euryphos/issues/107), [#108](https://github.com/gitarman94/Euryphos/issues/108). #95 and #106 are closed.
- P0.4 Instructions are on Server main: numbered revisions, explicit dispatch, target provenance, audit history and a Console workspace. Actions, Tasks, Policies, Deployments and Results remain open; Jobs remain the transitional execution substrate.
- Agent #47 staged renewal and #48 indeterminate interrupted outcomes are implemented on main and CI-verified. Proof-of-possession cutover/rollback/revocation remains separate work.
- Both repositories are Go-first. Server uses SQLite for the supported single-host profile. Deployment target is a Debian 13 Proxmox CT; no required Docker Compose or PostgreSQL.
- Server and privileged Agent remain separate projects. No inbound Agent listener, Agent-to-Agent messaging or arbitrary relay/proxy.

## Product direction and boundaries

Euryphos is a self-hosted endpoint/fleet management platform for broad device visibility, information gathering, persistent desired-state policies, controlled system actions and auditable outcomes.

- **Main Console:** fleet inventory/history, groups, Questions, Actions, Tasks, Policies, Deployments and Results.
- **Maintenance:** Server accounts/recovery, PKI, health, settings, SQLite operations, backups, audit and Setup handoff.
- **Setup:** install, repair, configure, upgrade and recover the Server deployment and managed components.
- Every enrolled device exists in the fleet independently of group membership. Groups are optional target collections, not an authorization boundary.
- Installed-software inventory is in scope. OS patch management is in scope where implemented. General application install/uninstall and software distribution are out of scope; Euryphos is not an SCCM replacement.
- Distinct first-class Questions, Actions, Tasks, persistent Policies, Deployments and Results are the target object model. Generic `jobs/job_targets` is a transitional execution substrate.
- Current supported deployment profile is Master + local SQLite + optional local NATS. Although component separation is an architectural objective, remote SQL/NATS, clustering, HA and other topology choices stay disabled until Setup supports their full trust, installation, health, upgrade, rollback and recovery lifecycle.
- The scale objective is to grow beyond one million endpoints without arbitrary hard-coded fleet ceilings. This is an objective, not a present capacity claim.

## Architecture and security invariants

- **Agent transport:** persistent outbound NATS over WSS/TLS on TCP 443. Agents do not poll the Master as the final design and never accept inbound Server connections. NATS is the message switch; SQL and encrypted Agent SQLite hold durable state.
- **Server readiness:** GET /api/health reports process/SQLite liveness and includes ready=false while required NATS messaging is disabled; GET /api/ready returns HTTP 503 until SQLite and the connected NATS mTLS client are healthy. Initial Setup separately verifies the activation journal, service enable/active state and messaging=nats-mtls before first-admin creation.
- **TLS identity:** TLS 1.3, hybrid P-384 + ML-KEM-1024 on qualified NATS paths, standard PKIX/DNS SAN verification plus exact provisioned SPIFFE URI verification, and `InsecureSkipVerify=false`. DEC-088 supersedes the earlier DEC-085 no-DNS exception.
- **Enrollment:** reusable shared bootstrap credential is extractable and bootstrap-only. Server allocates a new device UUID; Agent generates its private key locally; Server issues a unique certificate; no second administrator approval follows valid bootstrap.
- **Authorization:** broker derives Agent identity from its verified device certificate. Each Agent may access only its own authorized subjects and work. No cross-device access.
- **Instruction expiry:** Server signs claim-bound absolute expiry with a protected ML-DSA-87 instruction signer. Agent receives trust only over Server-CA-verified device mTLS, stores trust and exact signed claim material in encrypted SQLite, verifies before first durable acceptance, and re-verifies accepted claims after restart. Delivery TTL is disabled unless a positive `jobs.delivery_ttl_seconds` is explicitly configured.
- **Accepted-before-expiry semantics:** durable acceptance before the deadline remains valid after it. Wake-up/receipt is not durable acceptance. Unaccepted late delivery must not start. Agent time is not trusted as a signed Server timestamp.
- **PKI:** private keys stay on their destination host. Offline root private key never resides on the Master. Server process cannot read CA/signer private seeds. Key replacement is staged; cutover requires proof-of-possession, health verification and rollback. Revocation/CRL runtime must fail closed.
- **Agent state:** encrypted local SQLite for durable in-flight execution, accepted claims, results/progress, signer trust and cancellation tombstones. Do not silently replay work whose outcome is unknown.

## P0.3 — current implementation and remaining acceptance

**Implemented:** claim-bound durable acceptance; protected ML-DSA-87 signer custody and trust registry; signed-expiry enforcement; Agent mTLS trust sync, encrypted persistence and claim verification; and Setup registration, activation, rotation and revocation. Signer private seeds remain in protected Server PKI storage. Delivery TTL stays disabled unless explicitly configured.

**P0.3.1 / #95 — complete.** Deterministic expiry-boundary and pinned-NATS lost-receipt/restart/replay coverage are merged.

**P0.3.2 / #96 — remaining acceptance:**
- Implement certificate-bounded trust: validate each certificate's NotBefore/NotAfter; do not apply a separate cached-snapshot age. A cached certificate remains usable offline only through its own NotAfter.
- Add new certificates to the trust set and distribute them promptly to connected Agents without waiting for older certificates to expire. Existing certificates remain trusted until their own expiry or explicit revocation; revocation overrides validity when an authenticated update arrives.
- Qualify signer initialization, registration, activation/rotation, revocation, retries and interrupted/restart recovery on the Debian 13 Proxmox reference host.

The P0.3 ML-DSA signer is the Server's internal claim-expiry signer. The multi-certificate, per-developer content-signing trust store is a separate product capability tracked under P0.4. Live tests using the actual Agent process already cover Setup rotation/revocation and restart-before-stale-claim delivery. P0.3 closes after certificate-bounded trust behavior and host qualification pass.

## Current implementation boundaries

- **Installer/Setup:** Linux enrollment uses NATS-only bootstrap. First-admin creation is gated on enabled/active Master mTLS and no pending activation journal. Debian 13 qualification remains open (#22/#53).
- **Transport:** WSS event/result/progress/lease paths are implemented. Claim acquisition, start acknowledgement, ordinary presence and inventory still use transitional HTTPS; migrate them in P3.1.1e.
- **Ingress:** Agent WSS is loopback-only. Public FQDN/DNS SAN, external ingress and Setup routing are not qualified.
- **Messaging:** NATS Core plus SQL outbox carries current work/results. Do not claim JetStream business consumers or Object Store package delivery.
- **Endpoint certificates:** staged renewal is implemented; leaf lifetime defaults to 365 days and the configurable renewal window defaults to 90 days. Proof-of-possession cutover/rollback/revocation is separate work.
- **CRL:** protected runtime storage, distribution and TLS enforcement are implemented across Server and Agent. #107 remains open for freshness/established-session policy and Debian 13 qualification.
- **Targeting:** shared direct/group resolution and immutable provenance are implemented for generic Jobs. First-class Question/Policy targeting and per-operation history remain (#54/P0.4).
- **Agent recovery:** interrupted execution reports indeterminate; uncertain work is never automatically replayed.
- **Platforms/operations:** native Windows process-tree CI passes, but full Windows Server–Agent–broker qualification remains. macOS is deferred. Disposable Debian 13 install, upgrade, restart, recovery and backup/restore evidence remains required.

## Repository source map

**Server**
- `cmd/euryphos-server/main.go`: routes, Server startup and core process.
- `cmd/euryphos-server/jobs.go` / job handlers: transitional job/claim execution API.
- `cmd/euryphos-server/job_acceptance.go`: durable claim acceptance.
- `cmd/euryphos-server/job_delivery_expiry.go`: expiry/capability/expiry retirement helpers.
- `cmd/euryphos-server/instruction_signing_keys.go`: signer registry, activation, revocation and device-mTLS trust response.
- `cmd/euryphos-pki/instruction_signer.go`: root-only ML-DSA-87 key initialization helper.
- `cmd/euryphos-setup/pki_workflow.go`: verified-SSH PKI and NATS Setup operations.
- `cmd/euryphos-server/nats*.go`, `internal/nats*`: NATS runtime, auth-callout, outbox/inbox and client/server config.
- `docs/IMPLEMENTATION_BACKLOG.md`: authoritative active backlog.

**Agent**
- `cmd/euryphos-agent/main.go`: service, cycle, claim execution and runtime startup.
- `cmd/euryphos-agent/job_delivery_expiry.go`: signed claim verification and pending acceptance re-verification.
- `cmd/euryphos-agent/instruction_signing_trust.go` (where present): trust snapshot synchronization and encrypted persistence.
- `internal/agentstate`: encrypted local journal/database.
- `internal/signing`: canonical manifest/signature verification.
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

1. **P0.3.2 / #96:** implement certificate-bounded trust validity/update behavior (no independent snapshot-age timer), then qualify signer initialization, registration, activation/rotation, revocation, retries and interrupted/restart recovery on the Debian 13 Proxmox CT.
2. **#22 / #53:** complete the separate Debian 13 Master NATS activation, Linux NATS-only installer/package and recovery qualification.
3. **P0.4:** continue the first-class object model from Instructions to Actions, Tasks, Policies, Deployments and Results; keep Jobs as the execution substrate until replacement semantics are tested.
4. **Endpoint identity:** implement proof-of-possession activation/cutover, overlap, rollback and old-certificate revocation for the staged renewal identity.
5. **#107:** obtain the CRL freshness/established-session policy decision and complete Debian 13 qualification.
6. **P3.1.1e / P9:** migrate remaining Agent operations to versioned NATS check-in/policy-sync contracts and maintain the cross-repository regression inventory.

P7.4's shared resolver is implemented for generic Jobs; first-class operation integration remains under P0.4/#54.

## Decisions and unresolved constraints

The [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) is authoritative for owner-approved requirements, decision IDs, deferred scope and implementation status. This handoff does not duplicate that register.

Keep these choices open until the owner decides:
- Signing-certificate trust lifetime and coexistence policy are decided: each certificate is trusted only through its own NotAfter (and within NotBefore/NotAfter), new uploads are additive and distributed promptly, multiple certificates may coexist, and explicit revocation overrides validity on authenticated update. Implementation remains tracked in [#96](https://github.com/gitarman94/Euryphos/issues/96) and P0.4.
- Delivery TTL default and duration; currently disabled unless explicitly configured.
- Shared bootstrap credential scope, rotation/overlap and quotas (DEC-071).
- Policy language/runtime, trigger behavior, execution context, conflict/precedence and rollback.
- Administrator directory/federation, MFA and granular RBAC mapping.
- GPS default and remote-policy precedence.
- Formal assurance target, numeric performance/availability SLOs and supported remote topology.

Do not infer approval from implementation, proposed text or an assistant recommendation. Continue work that does not depend on an open decision; do not invent defaults.
