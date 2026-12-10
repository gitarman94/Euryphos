# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-10  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

This is the compact engineering handoff. The [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) is the active task list; GitHub PRs/commits are implementation history. Keep completed PR narratives and CI logs out of project docs.

## Current state

- P0.3.1/#95 TTL acceptance and retry/replay coverage is complete. The separate ML-DSA delivery-expiry signer/key system was removed by owner decision; no offline signer-trust policy or signer lifecycle qualification remains. Debian 13 device identity, instruction code-signing trust, Server TTL/acceptance, install and NATS activation qualification remain under #22/#53.
- Server open issues: [#22](https://github.com/gitarman94/Euryphos/issues/22), [#53](https://github.com/gitarman94/Euryphos/issues/53), [#107](https://github.com/gitarman94/Euryphos/issues/107), [#108](https://github.com/gitarman94/Euryphos/issues/108), [#137](https://github.com/gitarman94/Euryphos/issues/137). P7.4 issue #54 was closed as completed after PR #156 merged. #95, #96 and #106 are also closed; #96 was closed as not planned.
- P0.4 first-class foundations on Server main: Instructions have numbered revisions, explicit dispatch, target provenance, audit history and a Console workspace; Actions have an immutable catalog and fail-closed executor/platform eligibility; PR #139 adds immutable Question/Policy/Task revisions and planned Question/Task/Action Deployments; PR #141 adds non-enforcing Policy assignment plans; PR #142 adds bounded inventory Question evaluation/dispatch and immutable answers (schema v31); PR #144 adds Task run execution and Task Deployment activation (schema v32); PR #145 adds immutable Task Action payloads, initially `service.control` (`service_name`, `operation`) (schema v33); PR #146 adds parameter-free read-only Action Deployment activation for `inventory.refresh` and `patch.scan` (schema v34); PR #147 adds inventory Question Deployment activation (schema v35). Merged PR #153 adds a revision-pinned Policy assignment lifecycle (schema v36): plans become idempotent audited assignments, each assignment copies the plan's frozen target/provenance snapshot, and withdrawal is an audited one-way transition. Server PR #155 and Agent PR #63 add a versioned NATS Policy snapshot contract: the Server returns only the requesting approved device's active assignment/revision snapshot; the Agent validates message/device correlation and digest, then stores the opaque data in its encrypted SQLite journal. It syncs during routine cycles after cancellation and persisted-job recovery and retains its last good snapshot on errors. This is data synchronization only: no Policy definition is evaluated, enforced, converted to Jobs or allowed to change device permissions/presence. Group changes affect future plans only and do not silently rewrite active assignment targets; immediate policy-update wake notifications and information-request sync remain open. Merged PR #154 adds administrator-only read-only Deployment recovery inspection for Task/Action/Question executions: offline queued work waits for existing NATS outbox delivery; safe indeterminate targets link to the existing exact-claim/stopped-confirmation retry route; Force Cancel conflicts and unsafe/failed/expired outcomes are surfaced for manual review. It does not re-resolve targets or automatically replay work; no schema change. Question activation uses the Deployment's frozen target/provenance snapshot and the existing Question dispatch/answer path, with an immutable Deployment-to-dispatch link and idempotent activation. Task, Action and Question plans share the activation route. **Merged PR #148 adds administrator-controlled Deployment-level Force Cancel** for Task, Action and Question runs; it reuses the existing Force Cancel transaction/outbox path, is idempotent, preserves immutable Deployment plans and waits for authenticated Agent `stopped` results. **Merged PR #149 adds broker-outage Force Cancel replay qualification** (`a8e7cbd349968920487163acf5d54fe2c26dfc22`): the pinned-NATS integration proves pending control outbox delivery survives broker outage and is replayed after broker restart and Agent reconnection. **Merged PR #150 adds administrator-authorized retry for an indeterminate Job target** (`3c6c252df2b3c1262c0317b7aad45688adeba401`): it requires the exact previous claim ID, a reason and explicit confirmation that the previous execution stopped; uses the existing safe action allowlist; refuses targets with Force Cancel records; creates a device-scoped NATS notification; and allows a Task to reopen only the exact interrupted step. Successful peer targets and previously completed Task steps are not replayed. The retry authorization is recorded in audit history and lets the Agent retire the old claim journal. **Merged PR #151 adds versioned NATS device-presence check-in** (`032094277174d39a5fd4797fa6dec95fc5f4c2fe`), paired with Agent PR #59 (`bdcfaeac9af729c706b2d8ab4faba84482f4e77a`) and readiness fix PR #60 (`1d673d32daec582d7f287fc72008d82200abc38d`). Routine device heartbeat uses the authenticated per-device NATS results subject and correlated ACK; the Agent waits for its certificate-authenticated NATS session before routine cycles and has no HTTPS device-heartbeat fallback. The live pinned-NATS test verifies SQLite presence timestamps update while the HTTPS heartbeat route is absent. PR #151 passed Go tests/vet, Linux packaging, installer/platform guards, Server/PKI/Setup builds and cross-compilation, supply-chain SBOM/license/vulnerability scans, and final live Server/Agent integration. Schema remains unchanged. Claim acquisition, acceptance/start acknowledgement, inventory upload and selected cancellation/tombstone/PKI control endpoints still use transitional HTTPS and remain follow-on migration work; WSS remains loopback-only pending Setup/DNS/ingress qualification. Merged PR #156 (squash commit `191bd7852e15dac1afa1d272b714f7a91a20248e`) completes P7.4: it codifies frozen active Policy assignment membership (group changes affect future plans; change assigned targets through audited withdrawal and a new plan), extends plan-level recovery to every original Deployment target and merged identity, and adds operation-level authorization plus device merge/removal regressions. Final PR CI passed Go validation, packaging/builds/cross-builds, supply-chain scans and pinned-NATS integration. It does not evaluate Policy definitions or automatically replay work. Broader Question evaluators and Console query workspace, recovery actions beyond safe per-target retry, owner-deferred Policy language/evaluation/execution semantics, immediate Policy-update notifications, package/signing delivery, custom Action authoring and approval enforcement remain separate P0.4 work.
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

- **Installer/Setup:** Linux enrollment uses NATS-only bootstrap. First-admin creation is gated on enabled/active Master mTLS and no pending activation journal. Debian 13 qualification remains open (#22/#53). The #22 pre-start systemd harness uses per-unit `BindPaths` fixtures so valid recovery, no-journal startup and malformed/insecure-journal fail-closed cases do not modify the host `/etc/euryphos` directory or restart `euryphos.service`. Linux Master NATS ownership validation now uses `unix.Lstat` directly; the previous `os.FileInfo.Sys()` to `*unix.Stat_t` assertion rejected valid root-owned files. CI runs the isolated systemd semantics on its disposable runner; the explicit non-Debian mode is not Debian 13 host evidence. Full broker activation, rollback, Setup/SSH interruption and reboot qualification still require a disposable Debian 13 CT.
- **Transport:** versioned NATS notification, result/progress/job-heartbeat/Force Cancel and device-presence request/reply paths are implemented. Routine device presence is NATS-only and fails closed before the cycle loop if the certificate-authenticated session is unavailable. Claim acquisition, acceptance/start acknowledgement, inventory upload and selected control/PKI endpoints still use transitional HTTPS; migrate them in P3.1.1e.
- **Ingress:** Agent WSS is loopback-only. Public FQDN/DNS SAN, external ingress and Setup routing are not qualified.
- **Messaging:** NATS Core plus SQL outbox carries current work/results. Do not claim JetStream business consumers or Object Store package delivery.
- **Endpoint certificates:** staged renewal and proof-of-possession activation are implemented. The Server persists a 30-minute previous-identity rollback overlap; the Linux Agent backs up protected key/certificate files, switches only after activation, verifies NATS with the replacement identity and finalizes only after NATS is ready. Merged PR #128 adds the paired-Master retired-certificate inventory, Setup typed approval, root-only exact-rotation verification and signed-CRL mutation, with interrupted-operation reconciliation. Windows DPAPI rotation and disposable-host qualification remain.
- **CRL:** protected root-owned storage, Agent distribution and Server/Agent validation are implemented. #128 adds operator-controlled revocation of finalized retired endpoint certificates. The Server NATS authorization callout validates each TLS-verified Agent certificate against the installed direct issuer/current CRL before granting device-scoped permissions; pinned-NATS Server+Agent integration rejects CRL-revoked Agents on new sessions. PR #129 adds fail-closed callback tests. Merged PR #130 makes the Master NATS client validate its own certificate and the broker leaf against the current protected CRL on every new TLS handshake/reconnect. Merged PR #135 adds the distinct client-only `nats-auth` role. **Merged PR #136 closes the broker/runtime Master gap:** the callback responder now uses a dedicated `EURYPHOS_AUTH` account, separate mTLS identity/connection and protected XKey; callback requests/responses are encrypted; only the responder is in `auth_callout.auth_users`; the operational Master passes through the callback and is validated against the exact active protected identity, direct issuer and current CRL; device authorization remains UUID-scoped and CRL-aware. Server readiness requires both Master and responder connections, callback/bootstrap subscriptions and protected signing/encryption keys. Full Go tests/vet, real pinned NATS 2.15.3 integration, Linux packaging, security/configuration guards, builds/cross-builds and supply-chain CI passed in [run #5188](https://github.com/gitarman94/Euryphos/actions/runs/48351670553). **Remaining #107 gates:** owner decisions on stale-CRL freshness and already-established-session behavior, full Server/Agent TLS/NATS client-auth consumer inventory, and disposable Debian 13/systemd CRL replacement/distribution/restart/reboot/recovery qualification.
- **Targeting:** shared direct/group resolution and immutable provenance are implemented for generic Jobs and planned Question/Task/Action Deployments (merged PR #139). Each planned Deployment pins an exact object revision, resolves direct and group targets once, deduplicates devices, and persists immutable target rows, all inclusion sources and group-name snapshots. Membership changes apply to future plans only. Server PR #153 adds a revision-pinned active Policy assignment record and audited one-way withdrawal; Server PR #155 plus Agent PR #63 synchronize the device-specific assigned revision set over NATS into the Agent's encrypted journal. Sync does not evaluate or enforce Policies. Assignment targets stay frozen; merged PR #156 defines membership-change behavior: active targets never change automatically, and a target change requires withdrawal plus a newly resolved plan. Policy evaluation/runtime remains owner-deferred. AD/LDAP and Linux-compatible directory attributes are implemented by Server PR #152 and Agent PR #62.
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
2. **P0.4 follow-on (P7.4 / #54 completed):** inventory Question dispatch/Deployment activation, Task execution/activation, Task `service.control` payloads, read-only Action Deployment activation (`inventory.refresh`, `patch.scan`), Deployment-level Force Cancel, broker-outage Force Cancel replay, administrator retry of known-stopped indeterminate targets, and the PR #156 P7.4 membership/recovery/authorization increment are merged (PRs #142, #144, #145, #146, #147, #148, #149, #150 and #156). Server PR #153 adds immutable Policy assignment/withdrawal; Server PR #155 and Agent PR #63 add revision-pinned NATS Policy snapshot sync. P7.4's frozen membership contract and plan-level recovery across original/canonical identities are now complete. Next broaden typed Question evaluators and the Console query/authoring/results workspace; define owner-approved Policy language/evaluation/execution semantics and immediate assignment-change notifications; extend recovery only through explicit, operation-safe actions. Only add other Action Deployment payload/approval contracts when their exact parameters and safety policy are approved.
3. **Endpoint identity:** qualify the merged Setup typed-approval retired-endpoint revocation workflow, including CRL replacement, Agent distribution, restart/reboot and recovery on disposable Debian 13. Pinned-NATS integration covers broker rejection of a CRL-revoked Agent on a new session; PR #130 covers the Master client's CRL checks on TLS handshakes. Broker-side enforcement for a copied static Master auth-callout identity is still unresolved under #107. Keep CA private-key access outside the Server application.
4. **#107:** obtain the CRL freshness/established-session policy decision and complete Debian 13 qualification.
5. **P3.1.1e / P9:** migrate claim acquisition, acceptance/start acknowledgement, inventory upload and remaining control endpoints to versioned NATS contracts; extend the existing check-in contract to information requests and immediate Policy-update wake notifications; maintain the cross-repository regression inventory.

P7.4's shared resolver is implemented for generic Jobs and planned Question/Task/Action Deployments. PR #141 adds Policy assignment-plan target snapshots; Server PR #153 adds the revision-pinned active assignment and one-way withdrawal lifecycle, while Server PR #155 and Agent PR #63 add per-device NATS snapshot synchronization and encrypted Agent caching. Assignment target snapshots remain immutable and group changes affect future plans only. Active assignment membership semantics are defined by the frozen target snapshot: group changes affect future plans only, and current targets change through withdrawal plus a new plan (merged PR #156; issue #54 closed). Policy language/evaluation and immediate update notifications remain open/owner-deferred as separate follow-on work. AD/LDAP and Linux-compatible directory-derived group facts are implemented by Server PR #152 and Agent PR #62.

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


---

## Incremental development and GitHub checkpointing

**Effective 2026-12-09: GitHub is the durable work record.** Code or implementation status must not exist only in a conversation or temporary working environment.

For each issue or coherent workstream:

1. Start from the latest `main` and create a dedicated branch. Use names such as `fix/issue-123-short-description`, `feature/issue-123-short-description` or `chore/short-description`.
2. Commit and push each coherent implementation increment to that branch. Do not wait until the full issue is complete; checkpoint before changing workstreams or ending a session.
3. Keep tests and relevant documentation with the increment. Never report code as retained until its commit is present on GitHub.
4. Update the GitHub issue after each checkpoint with the commit SHA/link, delivered scope, validation performed and result, known gaps/blockers, and the exact next step.
5. Open or update a draft PR once a coherent increment can be reviewed. Keep incomplete work in the draft PR/branch; do not merge it merely to preserve it.
6. When Server and Agent both change, use separate branches and PRs in their respective repositories, with reciprocal links and a shared issue/progress record.
7. Do not delete or overwrite an unfinished checkpoint branch. Avoid rewriting pushed history. If work is superseded, record why and where its replacement lives.
8. Complete the acceptance criteria and required validation before merging. After the merge is verified on `main`, close the completed issue and delete the temporary work branch. Retain unresolved branches and issues until completion or an explicit decision to abandon them.

A useful checkpoint is independently resumable: it identifies what changed, what is tested, what remains, what must not be assumed, and the next concrete action. `main` remains the integration baseline; branches and draft PRs preserve work in progress.

## Initial FOSS component assessment

This is a first-pass review of the Server and Agent source trees on 2026-12-09, not approval to replace components. Preserve Euryphos's Go-first implementation, NATS device-control path, SQLite persistence and security boundaries unless a measured prototype proves a safer/simpler alternative.

| Area | Candidate | Fit and disposition |
|---|---|---|
| Host metrics and basic inventory | [gopsutil](https://github.com/shirou/gopsutil) (BSD-3-Clause) | **Good pilot candidate.** It is a Go library with cross-platform CPU, memory, disk, host, process and network APIs. It may reduce platform-specific code for common metrics. It does not replace all Euryphos facts: BIOS, SMBIOS identity, chassis, directory/OU, DHCP lease detail and other vendor/OS-specific facts still require native sources or separate validation. Compare field coverage and errors before replacing collectors. |
| Rich cross-platform instrumentation | [osquery](https://github.com/osquery/osquery) (Apache-2.0 OR GPL-2.0-only) | **Strongest inventory candidate.** It exposes OS data through SQL tables on Windows, macOS and Linux, including processes, hardware, kernel and network information. It could eliminate or reduce a meaningful portion of custom collection code. It is a separate runtime/daemon with packaging, service, resource, update and extension considerations, so treat it as an optional measured pilot—not an automatic dependency or a replacement for Euryphos identity and transport. |
| Full fleet-management platform | [Fleet](https://github.com/fleetdm/fleet) | **Reference product, not an embedded component.** Fleet's free version is MIT-licensed and its broader project is open-core; it is built on osquery. It already covers substantial device inventory and query management, but adopting it as the control plane would duplicate or replace the Euryphos Console, API, device identity, authorization, NATS workflows and data model. Do not bolt it onto Euryphos as a second management server. |
| Internal certificate authority | [Smallstep step-ca](https://smallstep.com/docs/step-ca/) | **Not a drop-in for the current PKI/revocation design.** Its own documentation describes passive revocation as the normal model and its CRL support as experimental/limited. Euryphos requires protected CRL lifecycle/distribution and fail-closed validation at each relevant TLS boundary. A future issuer-only evaluation is possible, but it must not weaken runtime revocation enforcement or the required certificate identity/purpose checks. |
| Remote execution/configuration management | [Salt](https://docs.saltproject.io/salt/user-guide/en/latest/topics/overview.html) | **Poor fit.** Salt is a Python-based master/minion remote-execution and configuration-management system with its own communications model. Replacing Euryphos's Agent/NATS workflows with it would conflict with the Go-first and outbound-only per-device NATS architecture rather than simplify one isolated component. |

NATS, SQLite and the existing Go libraries for NATS credentials/messaging and age encryption are already mature FOSS building blocks. They are not candidates for replacement merely to reduce line count. Euryphos-specific authorization, audit semantics, durable work acceptance, exact rollback/recovery and device identity remain application requirements; a generic deployment or fleet tool does not provide an equivalent drop-in implementation.

**First evaluation:** issue [#137](https://github.com/gitarman94/Euryphos/issues/137) compares gopsutil and osquery against the existing Agent inventory contract. No runtime dependency or collector replacement is approved until field parity, resource/package cost, error semantics, supported-platform behavior and license obligations are measured. Keep native fallback behavior during any prototype.

