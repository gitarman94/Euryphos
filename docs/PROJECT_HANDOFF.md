# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-08  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

This is the compact engineering handoff. The [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) is the active task list. GitHub PRs/commits are the implementation history. Do not copy merged PR narratives or full CI logs back into these docs.

## Current state

- No open PRs in either repository.
- Server open issues: [#22](https://github.com/gitarman94/Euryphos/issues/22), [#53](https://github.com/gitarman94/Euryphos/issues/53), [#54](https://github.com/gitarman94/Euryphos/issues/54), [#95](https://github.com/gitarman94/Euryphos/issues/95), [#96](https://github.com/gitarman94/Euryphos/issues/96), [#106](https://github.com/gitarman94/Euryphos/issues/106), [#107](https://github.com/gitarman94/Euryphos/issues/107), [#108](https://github.com/gitarman94/Euryphos/issues/108).
- Agent open issues: [#47](https://github.com/gitarman94/Euryphos-Agent/issues/47), [#48](https://github.com/gitarman94/Euryphos-Agent/issues/48).
- Both repositories are Go-first. Server uses SQLite for the supported single-host profile. Deployment target is a Debian 13 Proxmox CT; do not add Docker Compose or PostgreSQL.
- Separate Server and privileged Agent projects. No inbound Agent listener, Agent-to-Agent messaging or arbitrary relay/proxy.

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
- **TLS identity:** TLS 1.3, hybrid P-384 + ML-KEM-1024 on qualified NATS paths, standard PKIX/DNS SAN verification plus exact provisioned SPIFFE URI verification, and `InsecureSkipVerify=false`. DEC-088 supersedes the earlier DEC-085 no-DNS exception.
- **Enrollment:** reusable shared bootstrap credential is extractable and bootstrap-only. Server allocates a new device UUID; Agent generates its private key locally; Server issues a unique certificate; no second administrator approval follows valid bootstrap.
- **Authorization:** broker derives Agent identity from its verified device certificate. Each Agent may access only its own authorized subjects and work. No cross-device access.
- **Instruction expiry:** Server signs claim-bound absolute expiry with a protected ML-DSA-87 instruction signer. Agent receives trust only over Server-CA-verified device mTLS, stores trust and exact signed claim material in encrypted SQLite, verifies before first durable acceptance, and re-verifies accepted claims after restart. Delivery TTL is disabled unless a positive `jobs.delivery_ttl_seconds` is explicitly configured.
- **Accepted-before-expiry semantics:** durable acceptance before the deadline remains valid after it. Wake-up/receipt is not durable acceptance. Unaccepted late delivery must not start. Agent time is not trusted as a signed Server timestamp.
- **PKI:** private keys stay on their destination host. Offline root private key never resides on the Master. Server process cannot read CA/signer private seeds. Key replacement is staged; cutover requires proof-of-possession, health verification and rollback. Revocation/CRL runtime must fail closed.
- **Agent state:** encrypted local SQLite for durable in-flight execution, accepted claims, results/progress, signer trust and cancellation tombstones. Do not silently replay work whose outcome is unknown.

## P0.3 — current implementation and remaining acceptance

**Implemented on current main**
- Server PR #109 adds an injectable test clock to claim creation/expiry retirement and durable acceptance; tests prove before-expiry acceptance and exact-at/after-expiry rejection, including that a stale Agent-supplied `accepted_at` cannot override Server time. Agent PR #49 adds the matching exact-boundary verifier tests and preserves post-expiry signature-only verification for previously accepted work. Both passed required CI and are merged.
- Server #97 + Agent #40: claim-bound, idempotent durable acceptance and encrypted Agent persistence.
- Server #98–#103: protected signer key storage/initialization, audited trust registry, device-mTLS key distribution, canonical manifest signing and runtime active-key signing.
- Agent #41–#43: encrypted trust sync/tombstones, canonical signature verification, signed claim verification and exact claim envelope persistence/restart behavior.
- Agent #44: capability is advertised only over device mTLS.
- Server #104: signed absolute expiry is attached to claims and independently checked at durable acceptance; expired/revoked outcomes are audited.
- Force Cancel implementation and durable Agent claim acceptance are merged. Remaining cancellation work is race/restart/offline/Windows qualification, not initial implementation.

**P0.3.1 / Server #95 — paired expiry qualification**
1. **Completed:** deterministic just-before, exact-at and just-after expiry tests using injected clocks (no sleeps) are merged on Server #109 and Agent #49.
2. Test wake-up/receipt without acceptance, late acceptance rejection, and acceptance committed before expiry followed by lost ACK, Agent restart and delivery after deadline.
3. Test duplicate/stale broker notifications, signer rotation/revocation before acceptance, and audit/target/job aggregate outcomes.
4. Keep Agent/Server/ pinned-NATS tests paired. Unit tests do not replace a real Agent + Server + pinned-broker scenario.

**P0.3.2 / Server #96 — signer lifecycle and Setup**
1. Expose root-only `ensure-instruction-signing-key --key-id` through the existing allowlisted Setup SSH helper.
2. Use the existing short-lived Maintenance-to-Setup handoff and verified SSH host binding. Do not create a broad new credential.
3. Register/activate/revoke only public key material through a narrowly scoped, audited Setup capability bound to the same deployment/admin handoff. Private seed stays in root-only PKI storage.
4. Qualify pending → active → retiring overlap → revoked, lost response/retry, Server restart and Agent trust refresh/restart.
5. **Owner decision required:** maximum offline signer-trust age and fail-closed behavior. Do not invent a default or silently expire connected-independent Agents.
6. TTL remains disabled by default unless a positive duration is explicitly configured. Delivery TTL default/duration remains an owner policy choice.

**P0.3 is not complete** until paired expiry/recovery tests and Setup signer lifecycle are implemented and qualified. Maximum offline trust age remains a blocker until explicitly decided by the owner.

## Current implementation boundaries

- Restricted NATS bootstrap protocol and Agent CLI are implemented/live-tested, but standard Linux installer still uses transitional HTTPS bootstrap. Server issue #53 tracks changing installer/package defaults to NATS and removing fallback.
- Normal Agent WSS event/result/progress/lease paths are implemented. Claim acquisition, start acknowledgement, ordinary presence heartbeat and inventory synchronization still use transitional HTTPS; migrate them in P3.1.1e.
- WSS listener is loopback-only. Public broker FQDN/DNS SAN, external ingress and Setup routing are not qualified.
- NATS Core plus SQL outbox is used for current work/result messaging. Do not claim JetStream business consumers or Object Store package delivery are implemented.
- Server staged renewal API exists, but #106 must align its fixed handler window with DEC-003's customer-configurable 90-day default/365-day leaf default. Agent #47 depends on that fix; staging must not replace the active identity.
- CRL generation/validation primitive is complete; protected distribution/runtime enforcement is #107.
- Common targeting across policies, Questions and Actions/Tasks is #54.
- Agent interrupted execution currently uses a failed outcome with an unknown-result error. Agent #48 tracks explicit `indeterminate` status after confirming the Server contract.
- Windows native process-tree CI passes; complete Server–Agent–broker Windows workflow remains to be qualified. macOS is deferred.
- Disposable Debian 13/systemd/Proxmox install, upgrade, restart, recovery and backup/restore evidence is still required.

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

1. P0.3.1 paired expiry boundary/restart/replay/revocation qualification (#95).
2. P0.3.2 Setup signer initialization/registration/activation/revocation and owner decision for offline trust age (#96).
3. P1.6.4.4 / #22 actual Debian 13 NATS activation/recovery qualification.
4. Server #106, then Agent #47 staged certificate renewal; preserve the active identity until explicit PoP cutover.
5. Agent #48 indeterminate outcomes after Server contract validation.
6. Server #107 CRL runtime lifecycle.
7. Server #54 common device/group target resolver.
8. P0.4 first-class Instructions/Questions/Actions/Tasks/Policies/Deployments/Results.
9. P3.1.1e NATS-first check-in/policy sync and XML Agent configuration.
10. P3.1.1f measured scale/failure testing; then P9 regression maturity and product tuning.

Regression coverage starts with every change. Tune only measured bottlenecks. The >1M endpoint goal is not a current performance claim.

## Decisions and unresolved constraints

The [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) is authoritative for owner-approved requirements, decision IDs, deferred scope and implementation status. This handoff does not duplicate that register.

Keep these choices open until the owner decides:
- Maximum offline signer-trust age and fail-closed behavior; P0.3 blocker [#96](https://github.com/gitarman94/Euryphos/issues/96).
- Delivery TTL default and duration; currently disabled unless explicitly configured.
- Shared bootstrap credential scope, rotation/overlap and quotas (DEC-071).
- Policy language/runtime, trigger behavior, execution context, conflict/precedence and rollback.
- Administrator directory/federation, MFA and granular RBAC mapping.
- GPS default and remote-policy precedence.
- Formal assurance target, numeric performance/availability SLOs and supported remote topology.

Do not infer approval from implementation, proposed text or an assistant recommendation. Continue work that does not depend on an open decision; do not invent defaults.
