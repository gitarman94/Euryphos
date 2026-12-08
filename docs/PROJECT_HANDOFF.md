# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-08  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

This is the compact engineering handoff. The [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) is the active task list; GitHub PRs/commits are implementation history. Keep completed PR narratives and CI logs out of project docs.

## Current state

- P0.3 PRs are merged: Server #109/#111 and Agent #49/#52. The documentation cleanup is also merged in Server #115 and Agent #53.
- Server open issues: [#22](https://github.com/gitarman94/Euryphos/issues/22), [#53](https://github.com/gitarman94/Euryphos/issues/53), [#54](https://github.com/gitarman94/Euryphos/issues/54), [#96](https://github.com/gitarman94/Euryphos/issues/96), [#107](https://github.com/gitarman94/Euryphos/issues/107), [#108](https://github.com/gitarman94/Euryphos/issues/108). #95 and #106 are closed.
- P0.4 Instructions slice is on Server main: numbered revisions, explicit dispatch linked to existing Jobs, target provenance, audit history and a console workspace. Go validation/supply-chain/package run [#4682](https://github.com/gitarman94/Euryphos/actions/runs/48176392925) and live NATS integration [#193](https://github.com/gitarman94/Euryphos/actions/runs/48176393043) passed. Tasks, an Action catalog, Policies, Deployments and Results remain open; Jobs are still the execution substrate.
- Agent issues #47 (staged certificate renewal) and #48 (indeterminate interrupted outcomes) are implemented on main, CI-verified and closed. The later proof-of-possession identity cutover/rollback/revocation is a separate milestone.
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
- **Server readiness:** GET /api/health reports process/SQLite liveness and includes ready=false while required NATS messaging is disabled; GET /api/ready returns HTTP 503 until SQLite and the connected NATS mTLS client are healthy. Initial Setup separately verifies the activation journal, service enable/active state and messaging=nats-mtls before first-admin creation.
- **TLS identity:** TLS 1.3, hybrid P-384 + ML-KEM-1024 on qualified NATS paths, standard PKIX/DNS SAN verification plus exact provisioned SPIFFE URI verification, and `InsecureSkipVerify=false`. DEC-088 supersedes the earlier DEC-085 no-DNS exception.
- **Enrollment:** reusable shared bootstrap credential is extractable and bootstrap-only. Server allocates a new device UUID; Agent generates its private key locally; Server issues a unique certificate; no second administrator approval follows valid bootstrap.
- **Authorization:** broker derives Agent identity from its verified device certificate. Each Agent may access only its own authorized subjects and work. No cross-device access.
- **Instruction expiry:** Server signs claim-bound absolute expiry with a protected ML-DSA-87 instruction signer. Agent receives trust only over Server-CA-verified device mTLS, stores trust and exact signed claim material in encrypted SQLite, verifies before first durable acceptance, and re-verifies accepted claims after restart. Delivery TTL is disabled unless a positive `jobs.delivery_ttl_seconds` is explicitly configured.
- **Accepted-before-expiry semantics:** durable acceptance before the deadline remains valid after it. Wake-up/receipt is not durable acceptance. Unaccepted late delivery must not start. Agent time is not trusted as a signed Server timestamp.
- **PKI:** private keys stay on their destination host. Offline root private key never resides on the Master. Server process cannot read CA/signer private seeds. Key replacement is staged; cutover requires proof-of-possession, health verification and rollback. Revocation/CRL runtime must fail closed.
- **Agent state:** encrypted local SQLite for durable in-flight execution, accepted claims, results/progress, signer trust and cancellation tombstones. Do not silently replay work whose outcome is unknown.

## P0.3 — current implementation and remaining acceptance

**Implemented on current main:** claim-bound durable acceptance (Server #97 / Agent #40); protected ML-DSA-87 signer custody, root-only initialization and audited trust registry (Server #98–#101); canonical signing and Agent trust synchronization/verification (Server #102–#103 / Agent #41–#43); signed-expiry enforcement (Server #104); device-mTLS capability advertisement (Agent #44); and Setup signer lifecycle through the scoped Maintenance→Setup handoff (Server #111). Private seeds remain only in protected Server PKI storage.

**P0.3.1 / Server #95 — COMPLETE and closed.** Server #109 and Agent #49 provide deterministic just-before/at/after expiry tests using injected clocks. The paired pinned-NATS test exercises the actual Agent and Server through lost receipt, restart and replay paths; required Server and Agent workflows passed.

**P0.3.2 / Server #96 — remaining acceptance**
- Server #118 exercises Setup registration/activation/rotation/revocation with the actual Agent process and device-mTLS claim path. Server #120 restarts the Agent after revocation and proves the stale claim is still rejected before durable acceptance. Agent #52 covers tombstone persistence; Server #116 covers trust-endpoint filtering. Required Go, live integration and supply-chain workflows passed.
- Qualify Setup signer initialization, retries and interrupted/restart recovery on the reference Debian 13 Proxmox CT.
- **Owner decision required:** maximum offline signer-trust age and fail-closed behavior. Do not invent a default. Offline Agents retain their last authenticated snapshot until reconnect.
- Signer seeds remain only in protected Server PKI storage. Delivery TTL remains disabled unless a positive duration is explicitly configured.

P0.3 remains open until Debian 13 Setup qualification and the offline-trust policy decision pass.

## Current implementation boundaries

- Agent commits [dc1ae10](https://github.com/gitarman94/Euryphos-Agent/commit/dc1ae10db6fae00c6b2b35b82b1d82b30988ec9b) and [da9480](https://github.com/gitarman94/Euryphos-Agent/commit/da948020d831bab2690c2027febdaa6a6067b0b9) switch the Linux installer to NATS-only bootstrap and reload broker settings on repair. Server Setup now exposes the PKI panel after fresh install and blocks first-admin creation until a live inspection confirms enabled/active Master mTLS messaging with no pending activation journal. #22/#53 remain open for Debian 13 Setup/install qualification and recovery evidence.
- Normal Agent WSS event/result/progress/lease paths are implemented. Claim acquisition, start acknowledgement, ordinary presence heartbeat and inventory synchronization still use transitional HTTPS; migrate them in P3.1.1e.
- WSS listener is loopback-only. Public broker FQDN/DNS SAN, external ingress and Setup routing are not qualified.
- NATS Core plus SQL outbox is used for current work/result messaging. Do not claim JetStream business consumers or Object Store package delivery are implemented.
- Server staged renewal API and DEC-003 policy are implemented: endpoint leaf lifetime defaults to 365 days and `pki.endpoint_certificate_renewal_window_days` defaults to a customer-configurable 90 days. Both are runtime-bound settings exposed by the generic Settings API/UI; the handler reads them for issuance and eligibility, with default-window, customer-override, expired-certificate, mTLS-only and idempotent-retry tests. Agent #47's current-main staged client is implemented and CI-verified: it creates a separate protected identity, uses active-device mTLS, obeys Server eligibility, validates the new chain and all prior-identity metadata, and recovers idempotently without replacing the active identity.
- CRL runtime code is implemented across Server and Agent: protected monotonic Server storage, audited Setup refresh/revocation, browser/device/NATS TLS checks, and public CRL distribution over device mTLS. Agent persists verified updates and reconnects NATS after a newer CRL. #107 remains open for owner-approved freshness/established-session propagation policy and Debian 13 qualification.
- Shared `resolveDeviceTargets` handles direct IDs and static/dynamic groups for generic jobs and Instruction dispatch, with deduplication and immutable per-device snapshots. Each device retains direct/group inclusion provenance; job detail API and console show it, and device merge preserves it. P0.4 Instructions now add revision and dispatch history on top. #54 remains open for first-class Question and Policy use plus per-operation history semantics.
- Agent #48 is implemented and CI-verified: deadline expiry or restart during the persisted `executing` phase reports `indeterminate` with stable error `agent_interrupted_outcome_unknown`; restart during earlier `starting` remains a confirmed pre-execution failure. Server HTTP/NATS results persist and audit this status and aggregate the job as completed-with-errors. The Agent preserves the result through retries and never automatically replays an uncertain action.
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

1. P0.3.2 Debian 13 Setup qualification and owner offline-trust-age decision (#96); live Setup rotation/revocation and Agent restart tests passed (#118/#120).
2. Reference Debian 13 Setup qualification for signer registration, activation/rotation, revocation, retry and restart (#22/#96).
3. Obtain the owner decision for maximum offline signer-trust age and fail-closed behavior (#96).
4. Implement proof-of-possession activation/cutover, rollback and revocation for the already-staged endpoint identity; staged renewal and Server eligibility policy are complete.
5. Continue P3.1.1e check-in/policy synchronization and the remaining Agent-to-NATS migrations.
6. Server #54 common device/group target resolver.
7. P0.4 first-class Instructions/Questions/Actions/Tasks/Policies/Deployments/Results.
8. P3.1.1e NATS-first check-in/policy sync and XML Agent configuration.
9. P3.1.1f measured scale/failure testing; then P9 regression maturity and product tuning.

#107 CRL code is implemented; close it only after the CRL freshness/established-session policy and Debian 13 qualification pass.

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
