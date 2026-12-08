# Euryphos — Implementation Backlog

**Purpose:** Consolidated inventory of work required to deliver Euryphos. This backlog is both the long-range work inventory and the source of truth for selecting the next dependency-ready milestone. Execution follows the milestone operating model below.

**Status date:** 2026-12-08
**Server repository:** `gitarman94/Euryphos`
**Agent repository:** `gitarman94/Euryphos-Agent`

## Quick read

| Area | Current status |
|---|---|
| **Product** | Early development; not production-ready |
| **Core foundations** | Fleet inventory, groups, typed jobs, audit, local SQLite and PKI foundations |
| **HTTPS** | Mandatory HTTPS-only ingress and first-run TLS are committed to `main`; all Server CI checks passed in run [47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868). Debian 13 clean-install/upgrade and recovery qualification remain |
| **Agent messaging** | Restricted NATS bootstrap, device certificates/WSS, per-device ACLs, outbox/inbox notifications, results/progress/lease heartbeats, durable acceptance, signed expiry and Force Cancel are implemented and tested. The Linux installer still defaults to HTTPS bootstrap [#53]; ordinary presence, inventory, claim and start remain HTTPS; check-in/policy sync, final XML config, public WSS routing, paired P0.3 NATS/restart/replay qualification and Force Cancel host qualification remain |
| **Device identity** | Reusable shared package bootstrap is owner-approved for enrollment; Server-issued per-device certificates and configurable automatic renewal are required. Credential scope, rotation and abuse controls remain open |
| **Agent synchronization** | XML-configured logical check-in reconciles requests, policy revisions, certificate status, device facts and queued results. New policies, information requests and urgent commands are pushed immediately; staggering and rollout pacing are part of the design |
| **Policy engine** | Owner-approved requirement: server-authored code policies can target individual devices or optional groups and enforce desired state through periodic/event-triggered evaluation; runtime and signing are open |
| **Administrator access** | Fine-grained per-capability RBAC for individuals and groups is required; Active Directory compatibility is required; exact integration is open |
| **Setup** | Must manage certificates, services, settings, upgrades and reboots across the Server stack; topology/orchestration is open |
| **Agent privilege and data** | Linux root / Windows SYSTEM service without user prompts; collected/exchanged Agent data stored in encrypted local database file(s) |
| **Endpoint platforms** | Windows 10+, Windows Server 2016+, Debian/Arch/Fedora families and derivatives; macOS deferred |
| **Scale** | Small co-located deployments through more than one million endpoints; measurable capacity and latency targets still require testing |
| **Deployment topology** | Master, SQL and NATS are independent components and may be co-located or separated in any supported combination; optional external SNI-aware L4 load balancing uses NATS TLS passthrough. Current Setup still supports Master + local SQLite + optional local NATS only |
| **Next major engineering outcome** | Finish remaining paired P0.3 NATS/restart/replay and Setup signer qualification (#95/#96), NATS bootstrap installer wiring (#53), configurable certificate renewal (#106 / Agent #47), Debian 13/systemd qualification (#22), interrupted-job outcome semantics (Agent #48), CRL runtime lifecycle (#107) and common group targeting (#54). Then P0.4 first-class Instructions/Tasks/Actions/Policies, P3.1.1e check-in/policy sync and P3.1.1f scale/failure qualification, begin regression inventory and readiness work under [P9.0 / issue #108](https://github.com/gitarman94/Euryphos/issues/108) now; product tuning follows once repeatable regression baselines and platform qualification exist. |

**How to use this backlog:** the short checkpoint below shows the current state. The P-sections hold the detailed work, acceptance criteria and dependencies. Use the [Project Handoff](PROJECT_HANDOFF.md) for source-level facts and history; use the [Lifecycle Reference](PROJECT_HANDOFF.md#consolidated-system-lifecycle-reference) for diagrams.

**Backlog authority:** the quick read, current execution checkpoint, P0/P1/P3/P5 sections and current open GitHub issues below define active work. Dated implementation/PR snapshots later in this file are retained as historical evidence; old phrases such as "CI pending", "not implemented" or "draft branch" are not current status unless repeated in an active section and verified against main.

## Current execution checkpoint — 2026-12-08

- **Durable claim acceptance — IMPLEMENTED and merged:** Server PR [#97](https://github.com/gitarman94/Euryphos/pull/97) is merged as `741ad647a3cdc0b639d59ae404db0feba59d4fe2`; Agent PR [#40](https://github.com/gitarman94/Euryphos-Agent/pull/40) is merged as `9f850db096fab9768f1beafd9fd8df3c18ff1ba7`. The Agent persists the exact job payload, stable acceptance ID and receipt time in encrypted SQLite before calling the Server. The Server stores the claim-bound acceptance ID, Agent-reported time and distinct Server-recorded time, audits the first acceptance, retries idempotently, rejects stale/conflicting receipts and excludes accepted targets from receive-lease recovery.
- **Acceptance validation passed:** Server PR Go/vet/build/supply-chain [#48057980142](https://github.com/gitarman94/Euryphos/actions/runs/48057980142) and pinned-NATS [#48057980346](https://github.com/gitarman94/Euryphos/actions/runs/48057980346) passed; Agent PR Go tests/vet/platform builds/native Windows process test/supply-chain [#48058904790](https://github.com/gitarman94/Euryphos-Agent/actions/runs/48058904790) passed.
- **Protected instruction signer seed storage — IMPLEMENTED and merged:** Server PR [#98](https://github.com/gitarman94/Euryphos/pull/98) merged as `3326a47c0d6d546c31e69730c5d76f4ae2aa9182`. It adds a separate `services/master-instruction-signing` directory (`root:euryphos`, `0750`) and immutable ML-DSA-87 private-seed files (`root:euryphos`, `0640`), validates key IDs and parameter sets, reads with no-follow/owner/mode/size checks, and refuses overwrite. The separate root-only key initializer is merged in PR #99; trusted-key registry/distribution is in #100.
- **Root-only instruction signer initialization — IMPLEMENTED and merged:** Server PR [#99](https://github.com/gitarman94/Euryphos/pull/99) merged as `1b4acd25d02a5fa4962174232d07a19f5377df17`. The `euryphos-pki ensure-instruction-signing-key --key-id <id>` helper creates the ML-DSA-87 key once, stores it through the protected slot, and returns only key ID, public key and SHA-256 fingerprint; retries return the same public identity. Go tests/vet, Linux packaging, Server/PKI helper/Setup builds and supply-chain checks passed [#48065047108](https://github.com/gitarman94/Euryphos/actions/runs/48065047108). Setup automation for registration/activation remains open.
- **Server signer trust registry and mTLS distribution — IMPLEMENTED and merged:** Server PR [#100](https://github.com/gitarman94/Euryphos/pull/100) merged as `98cfa66f240a48845281ef4a41806779c01b252b`. SQLite schema v21 holds validated ML-DSA-87 public keys and fingerprints; admins register pending keys, activate/rotate with an active-to-retiring overlap, and revoke keys with audit records. Devices receive active/retiring keys only through the certificate-authenticated mTLS listener. Go validation/supply-chain passed [#48066833631](https://github.com/gitarman94/Euryphos/actions/runs/48066833631); pinned-NATS integration passed [#48066895401](https://github.com/gitarman94/Euryphos/actions/runs/48066895401).
- **Agent signer trust synchronization — IMPLEMENTED and merged:** Agent PR [#41](https://github.com/gitarman94/Euryphos-Agent/pull/41) merged as `0d0b5b6f8c421b19b0a6d522dd09297fb55bb72f`. It retrieves active/retiring public keys only over independently trusted Server-CA/device-mTLS, validates the full response, persists the snapshot in encrypted SQLite and tombstones removed IDs/fingerprints. Agent signature verification primitive is merged in PR #42, and Agent PR #43 now wires manifest verification/persistence into the claim and durable-acceptance lifecycle. Go/vet, Windows and supply-chain passed [#48068433053](https://github.com/gitarman94/Euryphos-Agent/actions/runs/48068433053).
- **Canonical expiry manifest and Agent verifier — IMPLEMENTED and merged:** Server PR [#102](https://github.com/gitarman94/Euryphos/pull/102) merged as `cf4a4262389baa6a6b9b7b5c979f837efcf98d0c`, defining fixed v1 canonical bytes for device/job/claim/UTC expiry and the purpose-bound ML-DSA-87 signing helper. Agent PR [#42](https://github.com/gitarman94/Euryphos-Agent/pull/42) merged as `a5c68587aa4211d45f55170f4fb7b1f4ff69819b`, adding strict canonical parsing and verification against local active/retiring trust, exact expected identifiers, signature purpose, key fingerprint and expiry boundary. Server Go/supply-chain passed [#48071605251](https://github.com/gitarman94/Euryphos/actions/runs/48071605251); Agent Go/Windows/supply-chain passed [#48071757661](https://github.com/gitarman94/Euryphos-Agent/actions/runs/48071757661). Agent PR #43 now invokes this verifier in the claim/accept/restart path and persists the signed envelope with the pending claim.
- **Master protected-key runtime signing — IMPLEMENTED and merged:** Server PR [#103](https://github.com/gitarman94/Euryphos/pull/103) merged as `028b61eff54ba9565924d04c304b1cf86894edf3`. The Master selects only the active registry key, reads the matching seed from protected PKI storage, confirms its derived public key and fingerprint match the registry, and signs the canonical manifest without caching the key. Go and supply-chain passed [#48072568534](https://github.com/gitarman94/Euryphos/actions/runs/48072568534). Server PR #104 now adds the signed expiry to the claim response and persists the expiry/signer identity against the delivery target.
- **P0.3 signed delivery expiry — IMPLEMENTED; paired qualification remains:** Server PR #104 creates/signs the claim-bound absolute expiry, persists expiry and signer identity with the target, rejects late/revoked durable acceptance, audits expired outcomes and updates job aggregates. Agent PR #43 verifies the canonical manifest before first acceptance, persists exact signed bytes/trust material in encrypted SQLite and re-verifies on restart; Agent PR #44 advertises capability only over device mTLS. Delivery TTL is opt-in through jobs.delivery_ttl_seconds and disabled unless a positive value is explicitly configured. Keep #95/#96 open for real paired boundary/restart/replay/stale-notification/revocation tests, Setup signer lifecycle and owner decision on maximum offline trust age.
- **Force Cancel qualification:** Linux active-process end-to-end cancellation and native Windows process-tree tests are green. The local process-runner late-natural-exit race tests are merged in Agent PR #38. End-to-end Force Cancel natural-completion races, Agent restart/offline-reconnect and full Windows Server–Agent–broker qualification remain.
- **Next dependency order:** (1) complete paired P0.3 expiry boundary, Agent/Server restart, lost-ack, duplicate/stale NATS notification and signer rotation/revocation qualification [#95/#96]; (2) integrate signer initialization/registration/activation into Setup and resolve maximum offline trust age with the owner; (3) reconcile the Server staged-renewal handler with DEC-003 defaults/configurability [#106], then implement Agent staged identity renewal [Agent #47]; (4) confirm Server support then implement explicit indeterminate interrupted-job results [Agent #48]; (5) run the disposable Debian 13/systemd activation, HTTPS install/upgrade and recovery/failure-injection matrices [#22]; (6) implement CRL protected storage/distribution/runtime enforcement [#107]; (7) common group targeting [#54]; (8) P0.4 first-class Instructions/Tasks/Actions/Policies; (9) P3.1.1e logical policy/check-in synchronization; (10) P3.1.1f scale/failure qualification.
- **Model boundary:** durable acceptance and Force Cancel still operate on transitional `jobs/job_targets`. They do not complete P0.4's first-class Instructions model or make the current build production-ready.

- **Server PR #76 merged to main** at `86fbf7d0`; **Server PR #77** (auth-callout/device authorization) is included in that merge. The pinned NATS 2.15.3 integration test covers certificate-less WSS bootstrap authentication, the Master auth-callout, the private request/reply path, and device subject authorization. WSS remains loopback-only.
- **Server PR #79 merged to main** at `c179efc6`. P3.1.1a's Server-side enrollment handler is now implemented: bounded/versioned request, broker-signed per-session IP and reply-inbox binding, single-use capability, replay/cross-session denial, failure throttling/audit, and atomic SQLite device-plus-audit creation shared with HTTPS enrollment.
- **Agent PR #24 merged to main** at `dfad8909`. The Agent private reply permission is exactly `<session-prefix>.*.*`, matching NATS Go 1.48 request-mux subscriptions without general `_INBOX.>` access.
- **Agent PR #25 merged to main** ([PR #25](https://github.com/gitarman94/Euryphos-Agent/pull/25), merge commit `85dac20d`): adds explicitly selected `--enroll-once --nats-bootstrap` enrollment using the verified WSS client, dedicated broker CA and exact broker SPIFFE allowlist. HTTPS remains the default; regular heartbeat, inventory and job polling remain HTTP.
- **P3.1.1a Server and Agent code paths are implemented.** Server handler is on main (PR #79); the Agent opt-in caller is on main (Agent PR #25). Both validation and FOSS supply-chain jobs passed on the Agent PR head.
- **P3.1.1a live qualification — PASSED and merged (2026-12-07):** Server PR #81 merged to `main` as `9d08213b294308c646de0949e011a6227a36e577`. It launches the actual Agent executable against the Server auth-callout and enrollment handler using pinned NATS Server 2.15.3. Agent PR #27 (`87d186d24b82ecf53ec0834622bb6ad7910c94db`) corrected the NATS Go 1.48 two-token request-mux reply suffix validation.
- **P3.1.1b CSR/certificate exchange — PASSED and merged (2026-12-07):** Agent PR #28 (`fb21294e475b3918064b998923d583727bdb205c`) and Server PR #82 (`037fad3ffd15f7f96a46918d5e226526db50f693`) add the second restricted NATS request/reply: local UUID-bound CSR, per-device token verification, idempotent Server issuance, protected local certificate storage and NATS-attributed audit. The full Agent-binary integration passed with pinned NATS Server 2.15.3.
- **P3.1.1c certificate authentication and per-device ACL qualification — PASSED and merged (2026-12-07):** Agent PR #29 merged as `b27d9eec10ad507af19d419f82552c855b3a1f54`; Server PR #83 merged as `d081b5f1215395381525ff0cc385c8dd7fe941e3`. The actual Agent binary, using only its saved device certificate and local private key, authenticated over WSS/mTLS; published and subscribed on its own device subjects; was denied publish/subscribe access to another device; was allowed its own random request inbox and denied a separate session's inbox; and was denied new sessions with expired, database-revoked or CRL-revoked identity. The final live-broker run used pinned NATS Server 2.15.3 and the merged Agent `main` commit. Go validation and FOSS supply-chain checks passed in both repos.
- **P3.1.1c persistent certificate-authenticated session — PASSED and merged (2026-12-07):** Agent PR #30 merged as `2ec46b5f62bdd8705ee0c8479322407af06bb603`; Server PR #84 merged as `6867e359a183370c3e26599c2a4e4cd353ee450d`. With explicit broker environment settings, the normal Agent service starts a long-lived device-certificate-authenticated NATS WSS connection, exposes readiness, retries startup with bounded backoff, uses NATS reconnect for transient loss, and drains/closes on SIGINT/SIGTERM. The real Agent binary passed against pinned NATS Server 2.15.3: initial session, observed disconnect, full broker restart, authenticated reconnect and clean shutdown. The Server auth-callout refreshes its expected broker NKey from the currently connected TLS-verified Master NATS connection; the authorizer protects that pin with an RW mutex and tests reject stale/invalid keys. Agent Go/FOSS and Server Go/FOSS checks passed.
- **P3.1.1c qualification boundary:** the persistent connection remains opt-in through the current `EURYPHOS_AGENT_NATS_*` environment settings; this is not the final XML Agent configuration contract, public WSS listener provisioning, external broker/DNS provisioning or production/fleet-scale qualification. Work notifications, terminal job results and running-job lease heartbeats now use Core NATS, with HTTPS fallback for the running lease. Ordinary device-presence heartbeat, inventory synchronization, claim acquisition and start acknowledgement remain HTTPS.
- **P3.1.1d Core NATS work-notification outbox/inbox — PASSED and merged (2026-12-07):** Server PR #85 merged as `f7199f92e37e0ebcd9e8f0a61a3931529e67e740`; Agent PR #31 merged as `b5449596d75f8b572fd68251e64302af1b228c70`; Agent regression-test PR #32 merged as `ed4878188a2f35a0847bdf75957f05baed6638e0`. Job creation inserts a versioned per-device `work_available` notification in the same SQLite transaction as the job/targets. The Master dispatches from the SQL outbox with bounded retry/backoff and records only exact matching `work_received` application receipts. The Agent validates its own subject, atomically persists the message in encrypted SQLite by stable message ID before acknowledging, and wakes its existing claim loop. Duplicate delivery after broker restart reuses the same ID and does not create a second inbox entry. The paired live-broker test on pinned NATS Server 2.15.3, Go validation and FOSS checks passed.
- **P3.1.1d terminal job-result delivery — PASSED and merged (2026-12-07):** Server PR #86 merged as `128d8974e43686d9934832e862dc21ba31a19e24`; Agent PR #33 merged as `bdf57f9d33042d40d1516702aa58998a6b25b54d`. The Agent persists a stable NATS result message ID inside its encrypted pending-job record before transmission. When its persistent device-certificate session is ready, it sends a strict versioned terminal result on its own `.results` subject using bounded request/reply. The Server routes the result through the existing `jobResult` handler, retaining SQL claim-ID validation, audit logging, status transitions and duplicate-terminal idempotency; a correlated positive acknowledgement is sent only after SQL commit. The Agent clears the pending result only after a matching positive acknowledgement or successful HTTPS fallback. Timeout, disconnect, malformed/mismatched acknowledgement or rejection preserves the pending record and falls back to HTTPS. The paired live-broker test on pinned NATS Server 2.15.3 verifies SQL commit and duplicate terminal-result acknowledgement; Go validation and FOSS/SBOM checks passed in both repositories.
- **P3.1.1d running-job lease heartbeat — PASSED and merged (2026-12-07):** Server PR [#87](https://github.com/gitarman94/Euryphos/pull/87) merged to `main` as `72d31766f04e31781b50daacdb137a323df7869c`; Agent PR [#34](https://github.com/gitarman94/Euryphos-Agent/pull/34) merged as `fdc4f20798eac088189fce90ca328f7d4d44e45f`. The Server stores a monotonic sequence per `job_targets` claim and refreshes the lease only while the target remains running and the claim ID matches; duplicate/lower sequences are acknowledged without refreshing, while stale claims and terminal targets are rejected. The Agent persists the sequence in its encrypted pending-job journal before sending, validates the correlated acknowledgement and retains HTTPS fallback. SQLite/codec/journal regression coverage, the Server pinned NATS 2.15.3 live-broker acceptance/replay/stale/terminal tests, Server Go/vet/packaging/FOSS gates, and Agent Go/vet/platform cross-build/FOSS gates all passed. This completes the running-lease heartbeat transport slice; execution-progress events and full claim/outbox restart reconciliation remain in P3.1.1d.
- **P3.1.1d execution-progress delivery — PASSED and merged (2026-12-07):** Server PR [#88](https://github.com/gitarman94/Euryphos/pull/88) merged to `main` as `81ae895cdbe9604d848907c5f1b2720f7be9c088`; Agent PR [#35](https://github.com/gitarman94/Euryphos-Agent/pull/35) merged as `2603db989f3fbfc5ce072c855b03839ec20a65c0`. Strict claim-bound progress messages use the existing device-authenticated `.results` subject with monotonic per-claim sequences and correlated acknowledgements. The Server persists each accepted event in SQLite, suppresses duplicate/out-of-order events, rejects stale claims, terminal targets and reused message IDs, and exposes the latest 200 to the job-detail API/Console. The Agent journals each event and sequence in encrypted SQLite before delivery, retries the queue in order, retires only after a matching NATS acknowledgement or successful HTTPS fallback, and flushes progress before terminal results. Server Go/vet, packaging, FOSS/SBOM and pinned NATS Server 2.15.3 integration passed; Agent Go/vet, Linux/Windows/macOS cross-build and FOSS/SBOM passed. Post-merge `main` CI runs are in progress. **Retention note:** the API is limited to 200 returned events, but the underlying event table is not yet pruned; bounded retention is a next-phase task.
- **P3.1.1d restart/replay and retention hardening — PASSED and merged (2026-12-08):** Server PR #89 and Agent PR #36 are merged. Server retains the latest 200 progress events per job transactionally, preserves monotonic claim cursors after pruning, prevents receipt/publish races from regressing acknowledged rows, reuses stable outbox identity, and rejects delayed results from superseded claims. Agent encrypted-journal tests prove reporting-phase progress is replayed before terminal results and interrupted executing work is reported as unknown without re-execution. **Agent lost-receipt process restart — PASSED:** Server PR [#92](https://github.com/gitarman94/Euryphos/pull/92), pinned NATS Server 2.15.3 run [#67](https://github.com/gitarman94/Euryphos/actions/runs/47949552258) and Go/vet/package/FOSS run [#4294](https://github.com/gitarman94/Euryphos/actions/runs/47949552249). The test drops the receipt, confirms actual Agent inbox persistence, restarts the actual Agent with the same encrypted journal, and verifies same-ID re-ack without duplicate inbox rows. **Master NATS runtime/outbox restart — PASSED:** Server PR [#93](https://github.com/gitarman94/Euryphos/pull/93) merged as `83605814c7e40be5d7cc72f81da3bae3a71c6f5c`; PR Go/vet/release packaging/FOSS/SBOM passed in [run #4307](https://github.com/gitarman94/Euryphos/actions/runs/47951170414), independent push validation in [#4306](https://github.com/gitarman94/Euryphos/actions/runs/47951163647), and pinned NATS Server 2.15.3 cross-repo integration in [#71](https://github.com/gitarman94/Euryphos/actions/runs/47951170431). PR #93 reconstructs the Master NATS auth/receipt/outbox runtime against the same SQLite DB and broker identity inside the integration process; it does not restart the complete production Master executable/host. The test verifies stable message ID/subject/payload replay and eventual receipt acknowledgement.
- **P3.1.1d current boundary:** work notifications, terminal-result delivery, running-lease heartbeats, execution progress, bounded retention, delayed-result safeguards, Agent restart after lost receipt and Master NATS runtime/outbox reconstruction are merged and pinned-broker-qualified. Force Cancel implementation is also merged on Server and Agent; remaining work is natural-completion race, restart/offline-reconnect and full Windows cross-repository qualification. Claim acquisition/start acknowledgement, ordinary device-presence heartbeat and inventory synchronization remain HTTPS. The standard installer still uses HTTPS bootstrap; switch it to the implemented/tested NATS bootstrap path [issue #53]. Public WSS DNS/ingress, final XML Agent configuration, disposable Debian 13 qualification and fleet-scale testing remain. Core NATS plus SQL outbox is the business-message transport; do not imply JetStream business consumers are implemented.
- **Next implementation — finish the transport and qualification gaps:** switch installer bootstrap to NATS [#53]; move claim/start/presence/inventory operations to NATS under P3.1.1e; complete signed-expiry and Force Cancel paired tests [#95/#96]; finish public WSS, XML configuration and target qualification. A queued request, publish or broker ACK is not proof of termination; only verified per-device outcomes count.
- **Still outstanding:** NATS installer default and remaining HTTPS-to-NATS migration; P3.1.1e logical check-in/policy sync/event delivery; P3.1.1f load/failure qualification; final XML Agent configuration; public WSS ingress; Debian 13/Proxmox and Windows endpoint qualification; P0.4 first-class product objects.
- Existing Server SQLite enrollment, device-certificate issuance, current-CRL verification and Agent local key/CSR/certificate storage are reusable. Do not recreate these foundations.
- The final XML Agent configuration schema and migration from JSON remain explicit product work. Current NATS bootstrap and normal NATS runtime are still selected/configured through transitional CLI/environment/JSON settings; package/XML configuration must become the supported shared contract.
- P0.1 source/spec audit continues as a parallel, small-slice workstream. Heartbeat/inventory cadence, bootstrap credential rotation/quota policy, external WSS/DNS-SAN provisioning, remote broker/SQL placement, clustering and Debian 13 / Proxmox CT qualification remain open or unqualified.


## P0 — Continuous source/spec audit and safe corrections (parallel workstream)

**Purpose:** Reconcile the Server and Agent repositories with current owner-approved requirements one subsystem at a time. Preserve sound tested foundations and correct specific mismatches with focused regression tests.

This is not a full-rewrite authorization and is no longer a hard gate in front of dependency-ready feature work. Keep the audit moving in small slices (one subsystem or boundary per change); do not block the NATS enrollment dependency chain on an exhaustive inventory of unrelated UI, installer or worker code.

### P0.1 — Full source and specification audit
**Status: IN PROGRESS.** Initial repository/source map and major requirement mismatches are identified; the file-level audit and dependency/test matrix are not yet complete.
- Inventory every source package, executable, API route, database table/index, background worker, NATS integration, UI view, installer, test, build workflow and documentation file in both repositories.
- Cross-check each against the Owner Decision Register, Owner Working Agreement, Product Manual, this backlog and the latest owner discussions.
- Produce a file-level matrix: aligned/preserve, modify, replace, remove, missing, security concern, test gap, documentation mismatch.
- Record dependencies and migration/compatibility risks before changing persistent data or public contracts.

### P0.2 — Correct existing architecture and boundaries

**Implemented:** HTTPS-only Server ingress; protected Master/NATS service identity and activation/recovery; restricted NATS enrollment; UUID-bound device certificates; outbound device-mTLS WSS with strict PKIX/DNS + SPIFFE verification and per-device ACLs; SQL outbox, encrypted Agent inbox, durable results/progress/leases/acceptance, signed expiry and Force Cancel.

**Remaining**
1. Make NATS bootstrap the standard Linux installer/package default; pass broker FQDN, public trust and bootstrap configuration, with no HTTPS fallback [#53].
2. Migrate claim acquisition, start acknowledgement, ordinary presence and inventory from HTTPS to versioned NATS flows with durable, idempotent retry/recovery [P3.1.1e].
3. Keep WSS loopback-only until Setup provisions public DNS/SAN, trust, listener exposure and external routing.
4. Qualify service ownership, activation/recovery, WSS/mTLS, auth-callout and ACLs on disposable Debian 13/systemd [#22].
5. Keep supported topology at Master + local SQLite + optional local NATS. Remote SQL/broker, HA and cluster choices stay disabled until their install, trust, health, upgrade, rollback and recovery lifecycle is complete.
6. Preserve outbound-only Agent access, per-device identity/subjects, strict certificate verification and no Agent-to-Agent, inbound listener or relay/proxy behavior.

Transport or privilege changes require negative-path and restart/replay regression coverage; use live pinned-NATS and disposable-host evidence where appropriate.

### P0.3 — Correct instruction lifecycle before expanding execution

**Implemented:** Server signs claim-bound absolute expiry, persists signer/expiry state, enforces expiry and signer status at durable acceptance, audits expiration and aggregates outcomes (Server #104). Agent verifies against independently synchronized trust, stores the signed claim and signer material in encrypted SQLite, and safely recovers across restart (Agent #41–#44). Durable acceptance is claim-bound, encrypted, idempotent and prevents accepted work from being requeued (Server #97; Agent #40). TTL remains disabled unless a positive `jobs.delivery_ttl_seconds` is explicitly configured.

**Deterministic boundary tests complete:** Server #109 and Agent #49 prove immediately-before acceptance and at/after rejection using injected clocks, with no sleeps. Already accepted work remains valid after expiry. Required Server Go validation, pinned-NATS integration and Agent Go validation passed.

**Still required before P0.3 closes**
- [Server #95](https://github.com/gitarman94/Euryphos/issues/95): paired actual Agent + Server + pinned-NATS tests for lost acceptance ACK, Agent/Server restart, accepted-before-expiry retry after deadline, unaccepted late delivery, duplicate/stale notifications and correct audit/target/job state.
- [Server #96](https://github.com/gitarman94/Euryphos/issues/96): wire root-only signer initialization plus public-key registration/activation/rotation/revocation into Setup using the existing single-use Maintenance-to-Setup handoff and verified SSH binding. Keep private seeds on the protected host; audit each state change. Test lifecycle retry, restart and Agent trust refresh/revocation.
- **Owner decision required:** maximum offline signer-trust age and its fail-closed behavior. Do not invent a value or silently disable offline Agents.
- Keep delivery TTL separate from execution timeout and result retention; its default remains disabled until the owner approves a value.
- Force Cancel implementation is merged. Natural-completion races, restart/offline-reconnect and full Windows Server–Agent–broker qualification remain separate acceptance work.

P0.3 is not complete until #95/#96 qualification and Setup signer lifecycle pass and the offline-trust policy is explicitly decided. See [Agent #48](https://github.com/gitarman94/Euryphos-Agent/issues/48) for interrupted-job outcome semantics.

### P0.4 — Rework existing data model and operator interface
- Current Server schema centers on transitional generic `jobs/job_targets/job_alerts` rather than the complete first-class Questions, Actions, Tasks, Policies, Deployments and Results model with shared revisions. Signed delivery expiry and Force Cancel are implemented against the transitional job-target model; preserve those protections when moving to first-class objects rather than rebuilding or dropping them.
- Preserve device inventory, group membership, authentication, audit, PKI and job-claim foundations where they satisfy requirements; identify gaps and conflicting legacy semantics.
- Current Console source embeds a large UI in one source constant and the current operator workflow is Jobs-centric. Restructure the product areas around Policies, Deployments, Results and Instructions, with device-level policy/instruction history.
- Agent PendingJob execution state has been moved from JSON configuration into an AES-256-GCM encrypted local SQLite journal with crash-safe migration/recovery. Separate claim-retirement tombstones are persisted and reconciled before ordinary work; these are not Force-cancel tombstones. Force Cancel controls, encrypted tombstones, reconciliation and cancellation behavior are merged on both repositories; cancellation-before-claim and Linux active-process-tree end-to-end coverage have passed, native Windows Agent process-tree CI has passed, and local Linux/Windows natural-exit race tests are merged. Full Server–Agent natural-completion races, offline/reconnect, Agent-restart and full Windows cross-repository qualification remain open. P0.4 still requires first-class Instructions/Tasks/Actions/Policies, revisioning, durable policy/result data and operator workflows.
- Current Server schema initialization includes in-code schema version records (through version 16). Respect the owner preference to avoid a separate migration SQL file, but assess safe compatibility/data preservation before simplifying or removing existing schema upgrade logic.

### P0.5 — Correct PKI and certificate lifecycle defaults

**Completed:** endpoint certificate defaults were separated from internal-service certificates. Device leaf lifetime defaults to 365 days and the renewal eligibility window defaults to 90 days; both are customer-configurable through `pki.endpoint_certificate_lifetime_days` and `pki.endpoint_certificate_renewal_window_days`. The generic internal-service leaf default remains 90 days. The base defaults and configuration are implemented and CI-tested.

**Remaining work**
- **Server staged-renewal policy mismatch:** the staged renewal handler currently uses a hard-coded 30-day eligibility window, which conflicts with DEC-003's configurable 90-day default. Correct it to use the Server setting and validate default/configured shorter/longer windows and expiry boundaries. See [Server #106](https://github.com/gitarman94/Euryphos/issues/106).
- **Agent staged renewal:** generate a second private key/CSR locally; store staged key/CSR/certificate in protected sibling files; submit only through device mTLS; validate the returned chain, rotation ID, fingerprint, serial, issuer and previous active identity; make retries/recovery idempotent; preserve the active certificate and key. See [Agent #47](https://github.com/gitarman94/Euryphos-Agent/issues/47).
- **Activation is separate:** proof-of-possession, overlap, atomic cutover, rollback and only-then old identity revocation remain a later milestone. Staging must never silently replace or revoke the active identity.
- **Revocation lifecycle:** the CRL generation/validation primitive is complete (Server #26 closed), but protected CRL storage/distribution, runtime enforcement, freshness behavior and recovery are tracked in [Server #107](https://github.com/gitarman94/Euryphos/issues/107).
- **Qualification:** test invalid/mismatched keys, partial staged files, disk/fsync failures, restart, expired identity, old/new certificate overlap and rollback on disposable Debian 13/systemd. Windows native protected key storage and mTLS support require their own platform work.

Keep endpoint, browser HTTPS and internal-service certificate profiles separate. Do not apply endpoint renewal defaults to service certificates.

### P0.6 — Correct enrollment, authorization, grouping and transport security

**Implemented foundations**
- NATS restricted shared-credential bootstrap protocol and Agent CLI; UUID-bound device certificate issuance; device-certificate WSS identity and per-device ACLs. The standard Linux installer still defaults to transitional HTTPS enrollment; finish default NATS installer/package wiring under [issue #53](https://github.com/gitarman94/Euryphos/issues/53).
- Mandatory HTTPS-only browser, administrator API and Setup ingress is implemented on main.
- Static and dynamic local groups exist, with correlated membership reconciliation and blank/null rule-value protections. Group membership remains optional and is not an authorization boundary.
- General application install/uninstall actions are rejected; installed-software inventory and OS patch management remain separate.

**Remaining**
- Complete the common optional target selector for direct devices and static/dynamic groups across persistent Policies, information Questions and Tasks/Actions. Snapshot resolved targets and preserve history; membership never grants RBAC or cross-device authority [issue #54].
- Implement granular per-capability RBAC for operators and groups, with Active Directory compatibility and Linux directory-attribute equivalents. Keep user/group authorization separate from device identity and targeting.
- Add directory-derived group membership where approved (AD/LDAP and Linux-compatible sources); define source freshness, deletion and failure semantics before adding more connectors.
- Finish the NATS-first installer and routine Agent-operation migration. Keep HTTPS-only browser/Setup ingress intact; remove transitional device HTTP paths only after NATS replacements and recovery tests pass.
- Keep delivery-expiry signing/acceptance, signer trust, per-device permissions and TLS verification fail-closed. Standard PKIX/DNS SAN plus exact SPIFFE URI verification is required; `InsecureSkipVerify=false`.
- Complete the external Agent WSS FQDN/listener/ingress and remote topology lifecycle only when Setup can provision certificates, firewall/listener settings, health checks, upgrades, rollback and recovery together. Do not expose unfinished placement choices.

**Acceptance:** test direct/group target resolution, overlapping/empty groups, membership changes, group source loss, RBAC denial, cross-device denial, fresh enrollment through the supported installer and NATS disconnect/restart recovery.

### P0.7 — Documentation and sequencing (IN PROGRESS)
- Remove repeated merged-PR narratives, duplicate status tables and superseded correction queues.
- Keep this backlog authoritative for active work, the handoff concise, and owner decisions/requirements separate from implementation status.
- Preserve unique architecture, security, recovery, platform and owner-decision details; do not delete unresolved requirements when shortening history.
- Keep diagrams only where they clarify current flows; verify them against current contracts.
- Order development by dependency and test evidence, not by the date an item was first recorded.

### P0.8 — FOSS SBOM and software supply-chain gates — BASELINE COMPLETE

**Implemented on both repositories' main branches:** pinned Syft generates SPDX and CycloneDX SBOMs; Grant enforces the explicit FOSS license policy; govulncheck scans Go dependencies; release/CI artifacts retain reports. Tool downloads and versions are pinned/verified and unknown or disallowed license findings fail the gate. The Agent and Server workflows run these checks as required CI jobs.

**Maintenance and release follow-up:** review dependency/tool updates regularly, keep transitive-license evidence current, review vulnerability findings, and verify signed provenance against actual tagged release artifacts. Grype remains conditional on owner-approved/commercially compatible vulnerability feeds. Do not install scanner tools on managed endpoints or transmit private customer inventory to third-party scanners.

This baseline is complete; routine maintenance belongs in P8 release qualification, not as an unstarted P0 implementation task.

## Owner-confirmed product requirements — 2026-12-03

These requirements define the intended product; they do not describe capabilities already implemented. The detailed decision register and unresolved questions remain in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md).

- **Fleet-wide management:** Euryphos is an overarching corporate endpoint-management platform for low-latency querying, insight, issue remediation and controlled fleet-wide changes. It must be able to retrieve broad OS-specific facts, not only a fixed short inventory list.
- **Device records and optional groups:** every successfully enrolled device is a connected fleet record in its own right. Groups are optional collections—static or rule-based—that make it easier to target policies, information queries/questions and tasks/actions. A device can also be targeted directly. Group membership does not determine connection state or grant permissions; RBAC and per-device authorization remain separate.
- **Continuous policy enforcement:** administrators author and maintain code-based policies on the Server, target individual devices or optional device groups, and deliver them to Agents. Policies persist in encrypted Agent database file(s), evaluate periodically and on relevant system events, and continually enforce desired state. Runtime/language, signing, publishing rights, resource limits, offline rules and conflict handling remain open.
- **Privileged Agent:** Linux service runs as root and Windows service as SYSTEM, without interactive user prompts. It must perform the authorized management work with very low system and user-visible impact.
- **Administrator authorization:** every management capability/sub-capability has its own RBAC permission, assignable to individuals and groups. Active Directory compatibility is required; exact directory/federation integration remains open.
- **Setup stack operations:** Setup manages server-to-server certificates, service lifecycle, shared settings, coordinated version updates and server reboots across the Euryphos Server stack. Topology, HA, rolling order and partial-failure recovery remain open.
- **Inventory boundaries:** the devices table holds core current system/hardware/OS/network identity facts. Installed software and performance data are separate data domains. The detailed field list already captured in the handoff must become explicit collection and freshness criteria.
- **Endpoint platforms:** Windows 10 and later, Windows Server 2016 and later, and Debian-, Arch- and Fedora-family Linux distributions and derivatives. macOS is deferred. Exact release and architecture qualification is still required.
- **Scale:** support a small home-lab deployment of roughly a dozen endpoints with Master, database and NATS co-located, while designing for organizations with more than one million endpoints. “Unlimited instantly” is an ambition for responsiveness and avoiding arbitrary fixed caps, not an infinite-capacity or zero-latency guarantee.
- **Data handling:** Agent-collected and Agent-exchanged data must be stored locally in encrypted database file(s). Server retention, encryption/key management, backup, export and deletion policy remain open.
- **Device certificates:** installation provisions public trust material; after authorized bootstrap, Server issues a unique device certificate associated with the endpoint serial number. Subsequent Agent communications use that identity. Certificate lifetime and renewal window are configurable on the Server; Agent checks daily and on a new Server connection. Initial bootstrap proof and serial/VM collision handling remain open.
- **Agent configuration and check-in:** installation supplies an XML configuration file containing the Server/broker address, check-in interval and other runtime variables. The XML schema and migration from current JSON implementation remain open. Logical check-in uses NATS, not HTTP polling. The client XML also needs a configurable stagger window and startup/reconnect jitter so a large fleet does not synchronize its traffic.
- **Check-in synchronization:** handle Server information requests, policy deltas, certificate-renewal eligibility, default device facts and queued results. Send core device facts on check-in and relevant changes. Persist data locally and deliver it when connected. New policies, admin requests and urgent commands are pushed immediately over NATS; check-in is reconciliation. New/changed policy revisions are downloaded, validated, stored/activated in local encrypted SQLite and executed immediately. When nothing changed, Agent loops its existing local policy set and evaluates it. Whether that loop executes every policy or only trigger-eligible policies remains open.
- **Policy triggers and context:** policies have service-start and/or system-event triggers, may skip service-start execution, and can run as the Agent service identity or logged-in user. Exact context selection and event catalogue remain open.
- **Local storage:** encrypted local SQLite holds Agent execution state. The current PendingJob journal uses AES-256-GCM; Unix key files are owner-only and Windows key material uses DPAPI. Extending this protection and schema to policy, result and collected/exchanged data remains open.

**Important:** the backlog still contains implementation and qualification work for much of this scope. Owner approval of a requirement must never be reported as implementation, test completion or production qualification.

- **Component-independent deployment (DEC-087):** Master, SQL database and NATS are independently deployable roles. Any supported combination of co-location and separation is valid; all three may run together, each may run separately, or two may share a host while the third is remote. The deployment environment determines placement. This is one product architecture, not separate small/enterprise editions. The current embedded SQLite implementation remains local-only; remote SQL requires a supported client/server backend and is not yet implemented. An external SNI-aware L4 load balancer is optional and can distribute new Agent TLS connections across a NATS pool using TLS passthrough.

## Authority and product workflow

Decision labels and approval rules are defined in [PROJECT_HANDOFF.md#consolidated-owner-working-agreement](PROJECT_HANDOFF.md#consolidated-owner-working-agreement). The owner decision register is maintained once in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md).

The operator workflow is install, secure, connect, manage and maintain. Keep internal infrastructure choices out of normal Setup screens unless they require a customer decision. Operator errors must state the failure, resulting system state and corrective action. Security-sensitive operations require authorization, audit and a tested recovery path.

Current workflow requirements:
- Setup installs, repairs and upgrades the supported server deployment.
- HTTP-based browser, administrator API and Setup endpoints must use HTTPS from first launch; DEC-052 prohibits port 80 and plaintext HTTP fallback. Agent management traffic uses NATS over WSS/TLS on TCP 443 under DEC-085; private Server-to-broker and broker-cluster links use native NATS/TLS.
- **Approved target (DEC-053, transport refined by DEC-085):** Agents initiate persistent outbound NATS over WSS/TLS on TCP 443 and enroll through an authenticated, restricted NATS bootstrap flow. No second manual approval after valid authorized enrollment. Current HTTP enrollment/polling is transitional implementation.
- The Console manages fleet inventory, groups and implemented actions.
- Maintenance manages accounts, certificates, server settings, health, audit and database operations.

**P1.6.5.1:** Mandatory HTTPS-only administrator/API/Setup ingress and first-launch TLS are implemented on `main`. All five Setup HTTPS conversions are present. All Server CI checks passed in [run 47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868). The former PR #51 was closed as superseded because its branch had diverged 239 commits; its source changes were transplanted into main without its stale docs. Debian 13 qualification, routine certificate replacement and end-to-end device mTLS remain separate work.

## Milestone operating model

**Milestone rule:** one small, independently verifiable outcome per PR. Include the required code, focused tests and documentation together; separate real-host qualification from CI. Avoid both oversized PRs and trivial file-by-file fragmentation.

1. **One primary outcome per milestone.** Deliver one behavior, one platform-specific gate, or one tightly bounded operational result. Do not combine multiple operating systems, install plus upgrade plus restore, or code implementation plus unrelated live-host qualification.
2. **Keep necessary work together.** Include production code, focused success/failure tests, required CI/static guards, and documentation needed for the same outcome. Do not create separate PRs for individual test files or documentation edits that belong with the implementation.
3. **Use one focused branch and PR per milestone.** A PR may touch several files when required, but must remain reviewable as one coherent change. Split when a separate platform, lifecycle phase, external prerequisite, failure boundary or operator approval is involved. Avoid unrelated refactoring.
4. **Separate implementation from qualification.** CI and reproducible automated tests validate code. Disposable-host qualification validates actual OS/service behavior. Track these separately; do not hold completed CI work open because a separately gated VM is unavailable.
5. **Keep external prerequisites out of the critical path where possible.** Record missing VM access, release approval, credentials or console access explicitly. Continue dependency-ready code/tests that do not require the missing prerequisite; do not substitute mocks for real-host evidence or claim qualification.
6. **Validate at the PR boundary.** Run focused checks while developing, then the required complete CI workflow on the final PR head. Fix failures before merging. Do not rerun expensive suites for unrelated documentation-only edits unless the workflow requires it.
7. **Close with evidence and move on.** Update this backlog and the Project Handoff with the result, merge commit, CI links, remaining gates and next small milestone. Keep README updates concise. Once a milestone passes its acceptance criteria and is merged, select the next dependency-ready milestone without waiting for another instruction.
8. **Report maturity accurately.** Keep implemented, tests passed, CI passed, disposable-target qualified and production-ready as separate states. Never infer one state from another.
9. **Preserve project constraints.** Go-first implementation, SQLite direction, Debian 13 reference deployment, separate agent repository, no required Docker Compose, no broad host OS/package upgrades, no unapproved live/destructive changes, and explicit rollback/recovery remain mandatory.

Split a milestone when its acceptance criteria require a different OS image, lifecycle operation, approval, or external environment. Do not split a coherent implementation merely to reduce its file count. Select the next milestone by dependency and risk, not by the largest unchecked section.

## Implemented baseline — concise reference

Server and Agent main branches already contain the following foundations; do not recreate them:
- HTTPS-only Server UI/API/Setup ingress; PKI identities, protected key storage and staged certificate operations.
- Hardened NATS service, restricted bootstrap, outbound device-certificate WSS, per-device ACLs and pinned-broker tests.
- Fleet inventory/history, static/dynamic groups, administrator/session safeguards, audit and Maintenance.
- SQL outbox, encrypted Agent inbox/journal, durable acceptance, signed delivery expiry, results/progress/leases and Force Cancel.
- Linux packaging and patch-management foundations; Windows/Linux Agent inventory and service foundations.
- FOSS SBOM/license/vulnerability gates in both CI pipelines.

**Not qualified for production:** disposable Debian 13/Proxmox install/upgrade/recovery, public WSS ingress, complete Windows end-to-end service/transport workflow, all supported distribution/release combinations and measured fleet capacity. See P0–P9 and the live issue queue.

## Product boundaries

| Experience | Responsibility | Lifetime |
| --- | --- | --- |
| **Setup** | Install, reinstall/repair, expand, reconfigure and upgrade the Euryphos Server deployment and its managed components. | Invoked on demand for a lifecycle operation; exits afterward. |
| **Main Server → Maintenance** | Ongoing server administration: accounts/recovery, certificates, service health/controls, database operations, backups, settings, audit and launching Setup. | Persistent part of the always-running Main Server. |
| **Main Console** | Endpoint/fleet inventory, groups, device facts/history, policy assignments, information questions, instructions/actions, results, status, performance and reporting. | Persistent part of the Main Server. |

Setup handles deployment operations; Maintenance handles ongoing server administration; Main Console handles fleet operations.

**In scope:** broad endpoint inventory and history; optional static/dynamic groups; individual or group targeting; information gathering; controlled OS/service/configuration actions; OS patch inventory and patching where implemented; server-authored persistent policies; per-device instruction execution; audited per-device outcomes; secure enrollment, identity and recovery; self-hosted deployment and operations.

**Out of scope unless separately approved:** general application/software distribution and removal (Euryphos is not an SCCM replacement); Agent-to-Agent communication; endpoint inbound management listeners; arbitrary remote shell/relay/proxy; required group membership for enrollment; separate product editions for small/large customers; automatic certificate cutover without proof-of-possession; claims of million-device capacity or formal compliance without evidence.

## Current implementation boundaries

- **Server:** Go + local SQLite in the supported single-host profile; HTTPS Console/API/Setup; inventory/history, groups, jobs, audit, PKI and Maintenance foundations.
- **Agent:** separate Go service; Windows/Linux inventory foundations, initial system actions, Linux apt/dnf/pacman patching, encrypted SQLite journal and device identity.
- **Transport:** NATS WSS is implemented for enrollment, work notifications, results, progress and leases. Standard installer bootstrap plus claim/start/presence/inventory still use transitional HTTPS.
- **Security:** strict DNS/PKIX + SPIFFE on qualified NATS paths; protected ML-DSA-87 signer lifecycle foundation and signed expiry. Setup activation/trust freshness, paired P0.3 qualification and CRL runtime remain.
- **Deployment:** Master + local SQLite + optional local NATS only. Public WSS, remote placements and HA remain disabled pending full Setup lifecycle.
- **Product model:** generic jobs are transitional. First-class Questions, Actions, Tasks, Policies, Deployments and Results plus common targeting remain.
- **Qualification:** CI is not disposable-host, full platform or scale evidence. Follow P9 for gates.


## P1 — Separate Setup, Maintenance and fleet management

### P1.2 Additional topology and deployment-profile support
- Current executable profile: one Master with embedded SQLite and optional local NATS. Dedicated remote SQL/NATS placement is not yet supported; do not advertise it as selectable in Setup.
- Keep Custom and all unimplemented component-placement choices disabled. Enable a choice only after its installer, runtime integration, certificate/trust handling, health checks, update path and rollback behavior are implemented and tested together.
- With local NATS runtime already implemented, add dedicated remote broker placement and a supported external database backend only after their identities, trust, installers, health checks and recovery paths exist.
- Complete multi-node validation for DNS, package-repository and inter-node connectivity, resource capacity, certificate trust and component/version compatibility before any host is mutated.
- Do not silently SSH to remote hosts, copy their private keys or provision them without a separately approved remote-host workflow.
- Acceptance: every selectable deployment profile and component placement has an end-to-end installation, verification and rollback test; unsupported combinations remain disabled or are rejected before mutation.

### P1.4 Main Server → Maintenance

**Implemented for the supported Master + local SQLite profile:** account lifecycle and password recovery; last-administrator protection; session revocation and audit; database health/integrity/optimization; consistent backups and guarded restore with rollback; live device-presence/stale-job settings; read-only deployment manifest; filtered audit; and a short-lived, verified-SSH Setup handoff.

**Still open:** full certificate/CRL lifecycle; constrained host service controls with authorization/rollback; scheduled database maintenance, retention and archive/offload; automated restore drills; stronger tamper-evident/off-host audit. Do not expose privileged service controls until their helper, allowlist, permission checks, audit and rollback are implemented.

**Acceptance:** every Maintenance API is admin-authorized/CSRF-protected as appropriate; backups and restores preserve integrity and a recovery copy; host recovery remains available without an unauthenticated browser reset; Setup actions require the single-use handoff and verified SSH host key.

### P1.5 Manifest-driven reconfiguration and update orchestration

**Implemented:** Master-owned deployment manifest; verified-SSH read-only discovery and target preflight; Setup's durable operation journal; signed release/provenance verification; explicit approval and typed activation; guarded upgrade/rollback/reconciliation; protected SQLite recovery snapshots; off-host backup verification and manual retention controls. Setup rejects unsupported topologies before mutation.

**Remaining:** disposable Debian 13 product-update/rollback/backup-restore/reboot/uninstall drill; publish and consume one approved tagged release; complete RHEL-family/SELinux host qualification; add multi-node/remote component orchestration only after each role has a tested installer, identity, health, upgrade, rollback and recovery contract. Remote SQL/NATS placement, Custom topology and multi-node mutation remain disabled.

**Guardrails:** no OS package upgrade or host reboot as part of an Euryphos app update; use OpenSSH with verified host keys; keep private credentials out of manifests/journals; unsupported platforms/topologies fail before mutation.

## P2 — Certificate and service trust infrastructure

The P1.6 implementation sequence advances this platform-independent PKI/TLS workstream. Certificate purposes and validation rules must not depend on Debian paths, APT packages or a particular service manager.

### P1.6.1 Purpose-bound X.509 identity validation (implemented foundation)

- `cmd/euryphos-server/certificate_identity.go` defines distinct purposes for browser HTTPS, internal service server identity, internal service client identity and endpoint/device identity. Telemetry encryption is explicitly not treated as a TLS identity.
- Validation requires a certificate/private-key pair and an explicit trusted CA bundle. It verifies the chain at a supplied validation time, checks validity dates, rejects CA certificates as leaf identities, requires exactly the purpose-specific EKU, requires an exact DNS/IP SAN for server identities or exact URI SAN for service/device identities, and rejects weak or unsupported private-key algorithms (RSA below 3072 bits and ECDSA below 256 bits).
- PEM input and chain sizes are bounded; malformed blocks, non-CA trust roots/intermediates, mismatched keys, untrusted chains, ambiguous EKU and telemetry-encryption-as-TLS use are rejected.
- Regression tests cover valid browser/service/device identities, wrong EKU/SAN, untrusted roots, expired certificates, mismatched keys, malformed trust bundles, trailing PEM data and weak keys.
- This increment is validation groundwork only: no CA or leaf certificate is generated, no private key is persisted, no certificate is uploaded, no listener is switched to HTTPS, and no mTLS path is enabled yet.

### P1.6.2–P1.6.4 — CA custody, Setup issuance and runtime trust

**Implemented:** customer PKI import without receiving customer CA private keys; Euryphos two-tier offline-root/online-intermediate model; host-generated service private keys; protected role-separated key storage; purpose-bound X.509 validation; Setup CSR/issue/import workflows; staged Master HTTPS rotation and rollback; NATS server/client identities; protected NATS config, controlled service activation/recovery, Master mTLS probe and dedicated Agent mTLS/WSS identity paths.

**Required trust boundaries:** private keys remain on their destination host; the offline root never resides on the Master; the unprivileged Server process cannot read CA signing keys; service identities use separate purposes/SAN/EKU and service groups; existing identity material is never overwritten on mismatch; replacement remains staged until explicit approval and health-checked activation.

**Qualification:** disposable Debian 13 filesystem ownership/mode, SELinux/RHEL host enforcement, interrupted key/certificate writes, root/intermediate backup recovery, certificate replacement/rollback and actual listener handshake. Endpoint staged renewal and runtime CRL distribution/enforcement are tracked separately in #106/#47 and #107.

## P1.7 — Cross-distribution Linux server deployment

**Implemented:** OS detection and fail-closed support gating; Debian 13 APT path; RHEL/Rocky/AlmaLinux DNF/RPM packaging; signed artifact/provenance verification; SELinux policy packaging and process domains.

**Remaining:** qualify one disposable Debian 13 reference host (install, upgrade/rollback, backup/restore, reboot/recovery, uninstall); qualify RHEL 9 enforcing SELinux install/runtime/upgrade/recovery; then run separate clean-install gates for RHEL 10, Rocky 9/10 and AlmaLinux 9/10. Record exact image, architecture, policy version and AVC evidence. Never use permissive mode or broad host OS updates to make a test pass.

**Release gate:** no distribution is production-supported until its actual clean-install, service, upgrade, rollback, restore, reboot and uninstall tests pass.

## P3 — Modular server deployment and persistent messaging

### P3.1 Internal NATS messaging and broker placement
- **Implemented:** NATS Server v2.15.3 packaging/service, protected role-separated configuration, Master mTLS client, authorized health-probe round trip, Setup activation/recovery transactions and narrow subject ACL.
- NATS is the persistent Agent message switch and an independently scalable broker tier. Small deployment may co-locate Master, local SQLite and NATS; larger deployments separate broker nodes/clusters from the Master.
- **Remaining:** implement Agent-facing WSS/TLS listener on TCP 443, DEC-088 TLS 1.3/PQC profile, standard DNS SAN + exact SPIFFE verification, per-device mTLS/revocation, restricted bootstrap, per-device subjects, Master publishers/subscribers, external broker advertisement, NATS gateways/optional leaf nodes, health monitoring, reconnect/replay and qualification.
- Keep SQLite or the selected supported SQL backend as the durable source of truth for business state. Broker messages must not be treated as proof that an operation was received or completed.
- **OWNER-APPROVED TARGET (DEC-053, Agent edge transport refined by DEC-085):** Agents connect outbound to NATS over WSS/TLS on TCP 443 using unique revocable device identities and strict per-device subject permissions. The Master publishes commands/jobs/policies and consumes Agent events/results through NATS. Private Server-to-broker and broker-cluster links use native NATS/TLS. No polling or inbound endpoint connections.
- JetStream is the selected durable messaging layer for instructions, acknowledgements and results, with Object Store for chunked packages. Do not assume that one durable consumer per Agent is the correct topology; shard and benchmark stream/consumer design before implementation.
- Acceptance: every approved internal message has an identity/authorization contract, bounded delivery/retry behavior, observable failure state and deterministic restart/recovery. Dedicated broker placement passes install, trust, health, restart, upgrade, rollback and network-failure qualification before Setup advertises it.

### P3.1.1 — Agent bootstrap, device certificates, NATS push and check-in

**Implemented:** restricted NATS enrollment/auth-callout; Server-assigned UUID and device certificate issuance; outbound device-mTLS WSS; per-device subject ACLs; SQL outbox/Core NATS wake-ups; encrypted Agent inbox/deduplication; correlated results, progress and running leases; durable acceptance; signed expiry; Force Cancel. Actual Agent/Server paths have pinned NATS 2.15.3 integration coverage.

**Remaining transport gaps:** standard Linux installer still defaults to HTTPS bootstrap [#53]. Claim acquisition, start acknowledgement, ordinary presence and inventory also remain HTTPS. The WSS listener is loopback-only pending Setup-managed public FQDN/DNS SAN, trust and external ingress. Do not add an inbound Agent listener or native NATS exposure to endpoint networks.

**P3.1.1e — logical check-in, policy sync and event delivery**
1. Define versioned NATS contracts for check-in reconciliation, information requests, policy revisions, renewal eligibility, device-fact changes and queued state/results.
2. Push urgent requests and changed policies immediately; scheduled check-in reconciles state. Use stable IDs, encrypted local persistence, idempotent acknowledgements and restart replay.
3. Verify policy signature, target, schema and resource limits before atomic activation. Policy language/runtime and execution context remain owner decisions.
4. Finalize XML Agent configuration and safe migration from JSON: broker/trust, bootstrap, intervals/jitter, privacy controls and credential handling.
5. Bound downloads, retries, concurrency and queue pressure; pace non-urgent fleet rollouts.

**P3.1.1f — scale and failure qualification**
- Measure session count, reconnect waves, event/result throughput, inventory ingestion, queue pressure, resource use and p50/p95/p99 latency.
- Inject Agent, Master, NATS and SQLite restart/loss, duplicate/stale events, lost acknowledgements, offline Agents and slow subscribers.
- Test representative fleet sizes and report recovery time and measured capacity. The >1M objective is not a current capacity claim.

**Topology:** current supported setup remains Master + local SQLite + optional local NATS. Remote SQL, remote brokers, cluster/gateway/leaf topology and HA require full Setup trust, health, upgrade, rollback and recovery.

### P3.2 Database abstraction and external backend
- Keep SQLite as the zero-setup all-in-one default.
- Introduce a deliberate dialect-aware data-access/schema layer; the current SQLite-specific schema/query implementation cannot be switched to another driver by changing a DSN.
- No external SQL vendor/backend has been selected. Evaluate candidate backends only after an explicit owner decision; define supported versions, Go driver, licensing/provenance, dialect/schema strategy, query semantics, transaction behavior, locking and backup/restore before implementation.
- Customer installs, secures, operates and licenses its database engine; Euryphos provides connection/configuration and schema operations only.
- Keep DB endpoint, credentials and TLS trust in protected bootstrap configuration/secret storage.
- Add integration tests against actual supported SQL Server versions and ensure SQLite remains covered.
- Acceptance: the same application workflows pass the backend conformance suite against SQLite and the supported external backend; unsupported engines are rejected before deployment mutation.

### P3.3 Distributed Master and high availability
- Define shared state/session requirements, leader/lease ownership for scheduler and maintenance tasks, distributed locks, idempotency and split-brain prevention.
- Support multiple Master instances only with an external shared database and tested coordination.
- Define NATS cluster membership, routing, client reconnect, load-balancer behavior and failure domains.
- Add deployment health and recovery procedures; distinguish broker availability from Master/database availability.
- Acceptance: documented and tested failure scenarios demonstrate which operations continue, pause or recover; no zero-downtime claim without evidence.

## P4 — Durable data, retention and database operations

### P4.1 Automated database maintenance
- Implement a bounded background scheduler that consumes validated settings from the central configuration service.
- SQLite: PRAGMA optimize, WAL/checkpoint monitoring, quick_check, scheduled integrity_check, foreign-key checks, cleanup batches, and conditional VACUUM/space reclamation.
- Record last-run time, duration, result, rows/pages affected, errors and database size/write-contention metrics.
- Ensure only one maintenance owner executes each task; distributed deployments require lease/lock ownership.
- Acceptance: tasks survive restart, do not block normal fleet work, are auditable and can be disabled/configured safely.

### P4.2 Historical retention and archive/offload
- Implement configurable retention (default 90 days) for historical/event data only.
- Preserve current device identities, current inventory/state, active accounts, groups, policies, open alerts and queued/running/retryable jobs.
- Add optional customer-configured archive/offload jobs with manifest/checksum and post-write verification; never purge archived records before verification.
- Without archive configured, purge expired eligible history in bounded indexed batches.
- Add preview/estimate, audit and recovery handling.
- Acceptance: tests prove a disconnected device and its current state are retained beyond 90 days while eligible historical rows are purged correctly.

### P4.3 Backup and restore
- Implement consistent SQLite backup and verified restore, including WAL handling and configuration/certificate metadata references.
- Define external database backup integration as customer-operated or explicitly supported integration; do not imply Euryphos can safely back up every remote engine generically.
- Provide backup schedule, retention, destination, encryption, status and restore testing in Maintenance.
- Acceptance: documented restore drills recover a known test deployment and validate schema, device identities, admin access, jobs and audit records.

## P5 — Endpoint agent reliability, security and capabilities

### P5.1 Agent identity, shared bootstrap and certificate lifecycle

**Approved:** installation uses the same package/XML path for manual, Configuration Manager and non-domain deployment. A reusable, extractable bootstrap credential creates a new Server-assigned UUID and is never a normal Agent credential. The Agent creates its private key locally and receives a certificate bound to the UUID. Hardware serial is an attribute, not the cryptographic identity. Normal traffic uses an individual device certificate and per-device NATS permissions; no inbound listener, Agent-to-Agent access or relay/proxy.

**Implemented:** restricted NATS bootstrap CLI, UUID-bound CSR/certificate issuance, protected local identity, device-mTLS WSS and live per-device ACL tests. The standard installer still uses HTTPS bootstrap [Server #53]. Dedicated device mTLS API support is a separate transitional channel.

**Remaining:** NATS installer default/no fallback (#53); configurable renewal window alignment (#106); Agent staged replacement key/CSR/certificate and retry-safe persistence (#47); later proof-of-possession cutover/overlap/rollback/revocation; protected CRL runtime (#107); Windows native key protection/mTLS and platform-specific qualification. Never replace the active identity during staging; macOS is deferred.

### P5.2 Encrypted local SQLite state
- Implement the owner-required local encrypted SQLite database file(s) for Agent policy tables/state and persisted data collected from or exchanged with the Server.
- Persist received policy revisions, policy evaluation state, information requests, command/task output, inventory changes, acknowledgements, pending transmissions and results that must survive disconnects/restarts.
- Provide queryable local tables for eventual policy code to read. Do not select or implement the policy language/runtime in this milestone; the owner explicitly deferred that decision.
- Keep the install-provisioned XML configuration file separate from the encrypted operational data database. The exact XML schema and migration from current JSON settings remain open.
- Choose and validate encryption, integrity, OS key protection, atomic/crash-safe writes, database migration, key rotation/recovery, backup/restore and local access controls. Do not assume flat-file segments or server-public-key wrapping; those were prior proposals, not approved requirements.
- Document the trust boundary: encryption at rest does not prevent a privileged root/SYSTEM administrator from inspecting a running service or process-accessible keys.
- Acceptance: crash/reboot recovery, corruption handling, upgrade migration, key rotation and bounded disk use are tested on required Linux and Windows platforms.

### P5.3 Privileged Agent services and platform lifecycle
- Preserve the owner-required Linux root and Windows SYSTEM service identities; do not reduce the Agent to an unprivileged service as the product model.
- Harden the privileged service, IPC, installers, configuration, encrypted database/key access, release validation and update/rollback paths without removing required endpoint access.
- Implement and qualify the Windows 10+ and Windows Server 2016+ native service lifecycle and installer/updater.
- Qualify Linux service/install/update behavior across Debian, Arch and Fedora families and their derivatives, including relevant Ubuntu/Mint, CachyOS, Nobara and Bazzite/Atomic variants.
- Keep macOS deferred until the owner reopens that platform scope.
- Acceptance: platform support matrix is backed by automated and real-machine install, silent deployment, boot, restart, update, repair, rollback, uninstall and recovery tests.

### P5.4 Broad inventory, check-in and policy enforcement
- Expand collection beyond the current inventory categories to broad OS-specific facts, including the required core device detail fields; keep installed software and performance information outside the core devices row.
- Implement the owner-defined default device-information payload on logical check-in and report relevant core-field changes without waiting for the next scheduled check-in.
- Implement logical NATS check-in for outstanding Server information requests, policy revision synchronization, certificate-renewal status, default device facts, acknowledgements and queued results.
- Implement immediate NATS notifications for newly assigned/changed policies, administrator information requests and urgent commands; scheduled check-in remains reconciliation, not the gate for new work.
- Implement version comparison against local encrypted SQLite. When a policy is new/changed, download and validate it, store/activate the revision transactionally, and execute the newly accepted policy immediately. When no revision changed, loop the existing local policy set for evaluation.
- Preserve the owner-defined triggers: each policy has service-start, system-event or both; allow the explicit skip-on-service-start behavior. The remaining decision is whether the unchanged-policy loop executes every policy on every check-in or only policies whose trigger conditions are due.
- Implement system-level event monitoring and efficient policy scheduling. Define initial Windows/Linux event sources, filtering, debouncing, deduplication and bounded resource use.
- Support execution under the privileged Agent service identity or logged-in user as appropriate; exact per-policy selector, no-user/multiple-session behavior and security boundary remain open.
- Keep policy language/runtime deferred. Define message/storage/trigger/execution contracts without selecting a coding language or runtime until the owner approves it.
- Persist policies, local evaluation state, collected/requested information, action output and pending results in encrypted local SQLite. Deliver results through NATS when connected; preserve and retry them after disconnect/restart without duplicate application.
- Acceptance: cross-repository tests prove immediate policy notification, changed-policy download and activation, first execution, unchanged-policy evaluation, event/service-start triggers, desired-state re-enforcement, durable local results and reconnect delivery without duplicate application.

## P6 — Performance telemetry and fleet experience

### P6.1 Telemetry pipeline
- Add timestamped CPU utilization, memory/swap, load/pressure, disk I/O and network throughput metrics where supported.
- Handle counter deltas, resets, suspend/resume, missing permissions and interface/disk identity changes.
- Batch ingestion separately from heartbeat/inventory; bound payloads and sampling.
- Store time-series data with indexed retention and multi-tier rollups (live/current, second, minute, hour, day, month as justified).
- Preserve count/min/max/avg/first/last/sum where meaningful; do not hide spikes with averages alone.
- Acceptance: sampling overhead, storage growth, ingestion load and data correctness are measured on representative Linux and Windows systems.

### P6.2 Performance and fleet UI
- Add fleet performance overview, device time-series charts, stale/unsupported/error states and bounded filters.
- Complete comprehensive device details and searchable fleet inventory.
- Add policy drift, patch compliance, software deployment status and fleet reporting when underlying data is real.
- Acceptance: all charts and status claims derive from actual timestamped backend data and remain responsive at tested fleet sizes.

## P7 — Job safety, patching and configuration management

### P7.1 Job lifecycle contract
- Complete delivery/claim/lease/acknowledgement/result/verification semantics.
- Define action-specific idempotency and retry classification; never blindly retry uncertain side effects.
- Support cancellation, bounded concurrency, rate limits, maintenance windows, staged rings and approvals.
- Recover safely after server/agent restart, disconnect, late result and ambiguous completion.
- Acceptance: failure-injection tests cover duplicate delivery, stale claim, agent crash, server restart, reconnect and uncertain side effects.

### P7.2 Patch lifecycle
- Discover available updates from native package/update mechanisms.
- Normalize update identity, severity, reboot requirement, supersedence and applicability.
- Support approval, maintenance windows, staged rollout, concurrency caps, pause/stop, verification and rollback where native platform supports it.
- Acceptance: end-to-end Linux and Windows patch workflows with truthful per-device outcomes and recovery evidence.

### P7.3 Software and configuration lifecycle
- Implement software install/update/remove from approved sources and package manifests.
- Implement Server-authored code-based policies targeted directly to devices or to optional device groups; deliver policy revisions to the Agent's encrypted local SQLite store over NATS.
- Each policy must support service-start trigger, system-event trigger, or both; support an explicit skip-on-service-start setting; continuously evaluate/enforce desired state.
- Add a Windows/Linux system-event monitoring and policy scheduling contract. Event catalogue, throttling, debouncing and resource ceilings require design.
- Support policy/action execution as the privileged Agent service identity or logged-in user where selected. The per-policy selector and multiple/no-session behavior remain open.
- **Deferred by owner:** do not select or implement a policy language/runtime yet. Keep the language and code execution model as an explicit design decision for a later phase.
- Include policy signing/trust, author/publisher RBAC, versioning, activation/rollback, conflicts, offline authorization, audit, execution limits and verification.
- Include preflight, package signature validation, source allowlists, rollback limits and audit.
- Acceptance: repeat application is safe/idempotent where possible and reports partial/failed state accurately.

### P7.4 Common group targeting for policies, information questions and tasks/actions

**Tracked implementation:** [Euryphos issue #54 — common optional group targeting](https://github.com/gitarman94/Euryphos/issues/54).

- Treat each successfully enrolled device as a connected fleet record, whether or not it belongs to a group.
- Keep groups optional. A group is a named collection of devices used to make target selection easier; it is not an enrollment state, device status or permission boundary.
- Allow an operator to target an individual device or a group when creating a policy assignment, an information query/question or a task/action.
- Reuse one target-resolution model across these operation types. Support the existing static membership and rule-based membership concepts, with device attributes that can be sourced from Windows directory/AD data and Linux-compatible equivalents.
- Resolve group membership to a distinct device target set for each operation and retain the selection context needed to explain which devices were targeted and why. Preserve the existing immutable job target snapshot behavior.
- Enforce RBAC and per-device authorization independently of group membership. Membership selects devices; it does not grant an administrator permission or expand an Agent's device identity.
- Acceptance: an enrolled device is visible and directly manageable without group membership; group membership changes do not change connection/presence state; policies, information requests and tasks/actions resolve the expected unique device set; cross-device authorization remains denied.

## P8 — Enterprise security and release qualification

- Implement fine-grained RBAC and authorization tests; add MFA and SSO only with a defined identity architecture.
- Review session management, CSRF, API authentication, enrollment, secrets, certificate handling, uploads, privilege boundaries and audit integrity.
- Add dependency and release provenance checks, FOSS SBOM generation and license/Go-vulnerability gates (Syft, Grant, govulncheck), SPDX/CycloneDX artifacts, signed artifacts and supported upgrade paths. Add Grype only after its enabled vulnerability-feed licenses are approved for commercial use.
- Conduct threat modeling and independent security review before production claims.
- Load test incrementally (for example 10k, 50k, 100k, 300k, 500k and 1M+ simulated connected Agents where test infrastructure permits) and measure memory/client, file descriptors, TLS/WSS CPU and overhead, throughput, reconnect storms, p95/p99 dispatch latency, SQLite and Server write/worker contention, JetStream storage/consumer load and failover.
- Validate backups, restores, certificate rotation, CA loss, broker loss, Master loss, DB loss and disaster recovery.
- Acceptance: documented security, reliability, scale and recovery gates pass on the exact supported release topology.

## P9 — Regression testing and product tuning readiness

**Start now; do not wait for feature completion.** Track requirements, source, tests, workflows and qualification evidence in [Server issue #108](https://github.com/gitarman94/Euryphos).

- Classify coverage as unit, SQLite/API, UI, actual Server+Agent+pinned-NATS, platform/package, disposable-host or load/failure. State the evidence level; a mock or CI build is not host qualification.
- Every fix adds a test that fails on old behavior. Feature tests include rejection/authorization, duplicate/retry, restart/recovery and boundaries. Use injected clocks, not sleeps.
- Core regression workflow: install/admin bootstrap; enrollment/identity/revocation; inventory/history/groups/targeting; Questions/Actions/Tasks/Policies; patching; results/audit/RBAC; expiry/replay/cancellation; restart, backup/restore and upgrade/rollback.
- Qualify the Server on Debian 13/Proxmox CT; qualify each Windows/Linux distribution release and architecture separately. macOS remains deferred.
- Before tuning, establish repeatable small, medium and larger topology baselines. Measure CPU, memory, SQLite, network, NATS/queue behavior, throughput and p50/p95/p99. Optimize only measured bottlenecks and rerun regression.
- Exit requires traceable in-scope requirements, passing critical workflows on CI and reference hosts, no known cross-device/data-loss/unsigned-execution/plaintext-fallback/double-execution defect, qualified recovery and reproducible performance baselines.

This is a readiness path, not a claim that the product is production-ready or capable of >1M endpoints.

## Owner decisions

The authoritative decision register is in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md). Do not duplicate it here. P1.6.5.1 still requires owner review of the bootstrap CA/server-leaf trust experience and the ephemeral local Setup certificate UX; implementation is on `main` and the superseded PR #51 is closed.

## Suggested implementation sequencing

This is a dependency-oriented order, not a final sprint plan:

1. **Contracts first:** deployment manifest, lifecycle journal, role/privilege boundaries, security threat model and explicit supported topology matrix.
2. **Safe setup foundation:** temporary Setup invocation, host helper, Basic profile using only currently supported components, initial admin bootstrap and lifecycle preview.
3. **Persistent Maintenance foundation:** distinct navigation/API authorization, account lifecycle/recovery and operational audit.
4. **PKI foundation:** local key/CSR generation, CA import/generation, certificate validation and atomic activation; then runtime TLS enforcement and renewal.
5. **Reliability foundations:** job safety, agent durable state and real end-to-end Linux/Windows qualification.
6. **Messaging and database scale:** NATS integration and external database adapter, each with conformance/failure tests.
7. **Lifecycle automation:** supported reinstall/repair, expansion, topology changes and component upgrades after each managed component has a reliable installer/health contract.
8. **Operations and product depth:** database maintenance/retention/archive, telemetry, patching, software/configuration management and richer fleet UX.
9. **Enterprise release gates:** RBAC/MFA/SSO, security review, scale, HA and disaster recovery.

The exact order may change when implementation exposes dependencies. A feature must not be exposed as selectable in Setup until the underlying component, installer, health checks, upgrade/rollback path and tests exist.

## Cross-cutting acceptance rules

Every implementation phase must include:

- Scope limited to a coherent, testable set of changes.
- Source changes in the correct repository (server vs agent).
- Unit and integration tests for success, invalid input, permission failure and interrupted operation.
- Installer/configuration validation where affected (`bash -n`, platform checks, service lifecycle).
- CI results from the changed commit; do not cite stale CI as validation.
- Upgrade compatibility and preservation tests for existing data/configuration.
- Security review of new trust boundaries, secrets and privileged operations.
- Documentation updates to README, Project Handoff and this backlog only where needed.
- Explicit list of what remains unimplemented and any operational limitations.
- No claims of production readiness, capacity, zero downtime or full platform support without measured evidence.

## Not in scope unless explicitly approved

- Python or Rust runtime/dependencies.
- Docker Compose as a required deployment method.
- PostgreSQL or MariaDB as a database direction.
- SQLite on NFS/shared network storage.
- Reusing or sharing the Server's SQLite database from the Agent. The Agent has its own encrypted local SQLite database.
- A permanent separate Setup daemon.
- Arbitrary remote shell execution through either UI.
- Unattended remote access that bypasses operator-configured identities and host-key verification, or copying private keys between nodes/workstations.
- Automatically upgrading customer-managed database engines.
- Treating a 300,000-agent target as achieved capacity before testing.


## Owner-approved scalability objective — no fixed endpoint ceiling

**OWNER-APPROVED OBJECTIVE:** Design Euryphos for effectively unbounded horizontal growth; the eventual deployment may exceed one million managed endpoints. The previously mentioned 300,000 figure was an arbitrary example, not a ceiling, target or capacity claim.

Literal infinite capacity cannot be guaranteed. The architecture must avoid arbitrary fixed ceilings and provide a credible path to horizontal partitioning, service scaling and capacity expansion. Actual capacity must be established by load tests and operational qualification at progressively larger scales.

**Current state:** single-node Debian 13 + local SQLite reference deployment; not qualified for million-device or horizontally scaled production operation.

**Approved:** NATS Agent transport and an independently scalable broker tier under DEC-053. **Not selected:** replacing SQLite, remote database vendor, database partitioning, exact broker cluster sizes/gateway layout, multi-region/HA topology, or a fixed endpoint capacity. These require engineering design and qualification; SQLite remains single-host only.

Required future design/validation:
- Define endpoint-count and growth scenarios, including >1 million.
- Model per-device state, inventory volume, telemetry, jobs, audit and certificate lifecycle at scale.
- Identify partition keys and cross-partition operations without committing to a design prematurely.
- Define service boundaries, statelessness, queueing/backpressure and failure isolation.
- Benchmark enrollment, heartbeat, inventory ingestion, job dispatch/results, certificate renewal and audit throughput.
- Test noisy-neighbor isolation, reconnect storms, server/broker/database failures, rolling upgrades and recovery.
- Publish measured limits and tested topology; never describe a target as achieved capacity without evidence.


## Standing owner working instructions

Follow [PROJECT_HANDOFF.md#consolidated-owner-working-agreement](PROJECT_HANDOFF.md#consolidated-owner-working-agreement) in the server repository. Owner approval labels are mandatory. Do not treat existing code or assistant proposals as approval. Keep routine progress reports concise and include completed, not completed, approval needed, validation and exact documentation links.


---

# Owner-approved policy, instruction and authoring requirements — scope reference, not a status checklist (2026-12-03)

This section records owner-approved product scope and deferred choices. It is normative, not a progress checklist: these items define the intended product, but are not all scheduled or implemented. Current status and work order live in P0–P9 and the Current Work Queue. The full decision record is in the Project Handoff. The full numbered decision record and open questions are in [PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions](PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions).

## Confirmed requirements

- Define distinct product objects for Questions, Actions, Tasks and persistent Policies; keep Deployments and Results as separate concepts.
- Define a common versioned revision model for Questions, Actions, Tasks and Policies; preserve revisions and support restoration/rollback. Each deployment must pin the exact revision.
- Define a common package/manifest contract that can represent native PowerShell, CMD, Linux and macOS components. Whether a higher-level Euryphos language is needed remains open.
- Design the integrated administrative-UI authoring/editor experience. A VS Code extension is later work.
- Use JSON for metadata/manifests and evaluate binary streaming for package content; do not Base64-encode ordinary binary packages. This is a technical recommendation, not a finalized transfer protocol.
- Reconcile package delivery with the owner-approved outbound Agent-to-NATS/WSS/TLS architecture before implementation. JetStream Object Store is the selected package-content path; validate chunking, resumability, integrity/signature checks, bounded download concurrency and backpressure.
- Require complete Agent-side package download, digest validation and digital-signature verification before execution. Agent automatically retries failed/incomplete downloads. Unsigned instructions are rejected.
- Design certificate/key issuance, custody, signing, revocation and rotation.
- Implement temporary instruction delivery TTL and separate result-retention TTL for Questions, Actions and Tasks: configurable 5 minutes to 10 days, units minutes/hours/days.
- Keep persistent Policies installed and evaluating/enforcing/reporting until explicitly withdrawn; do not apply temporary instruction TTL to installed policies.
- Support static/manual and dynamic/rule-based groups, plus external group sources LDAP, Active Directory and SCCM collections. A device can belong to multiple groups.
- Keep one-time commands/instructions separate from persistent policies.
- Provide device-level policy health and targeted-instruction views; aggregate policy health and instruction executions in separate Console sections.
- Define clear pass/fail outcomes for checks and fixes; finalize status names and transitions.
- Detect and warn about potential policy conflicts; define severity and any deployment-blocking classes.
- Keep Euryphos out of general software distribution; do not build an SCCM replacement.
- Implement granular RBAC for distinct administrative operations; administrators retain full access.
- Upload policy results and state changes; maintain central Server audit logging and comprehensive rolling Agent logs.
- Provide deployment pause, resume, cancel, rollback and policy withdrawal controls, with granular RBAC.

## Deferred or not yet approved

- Scheduled deployment and staged rollout (future expansion; immediate deployment is the initial workflow).
- Final policy language/orchestration model.
- Final package/archive format, manifest schema, compression, size limits and resumable transfer.
- Final policy conflict-resolution/blocking behavior.
- Exact status vocabulary and state transitions.
- Final editor testing/sandbox architecture and production signing approval workflow.

## Dependency order before implementation

1. Define Question/Action/Task/Policy/Deployment/Result object relationships.
2. Define the package and manifest contract.
3. Define signing, trust, key custody and revocation.
4. Implement the selected Agent delivery path using NATS over WSS/TLS on TCP 443, with JetStream durable work and Object Store chunked packages.
5. Define execution, privilege, retries, idempotency and result contracts.
6. Define group targeting snapshots and external synchronization.
7. Define policy lifecycle, checks, remediation, removal and scheduling.
8. Build UI sections and integrated editor against the agreed contracts.

Do not start editor implementation or a new package-delivery protocol before the object model, package contract, trust model and Agent transport design are reviewed.


---

# Supplemental owner-approved requirements — execution, trust and group reconciliation (2026-12-03)

These are approved requirements and design constraints, not a status checklist or implementation claim. Current status and execution order are maintained in active P0–P9 sections and Current Work Queue. Detailed decisions and open issues: [PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions](PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions), section F.

## Confirmed requirements to implement

- Adopt the object model: Question = collect/evaluate; Action = operation; Task = workflow combining Questions and Actions; Policy = persistent validation/remediation definition.
- Add per-Action/script approval metadata. Some actions require no approval; sensitive actions can require approval. The approval workflow and override permissions remain open.
- Policy code controls validate-only versus validate-and-fix behavior and can define preconditions before remediation.
- Manage signing certificate material in Server Settings > Certificates; persist trusted public verification material on each Agent for offline policy verification.
- Agent service defaults to root on Linux/macOS and SYSTEM on Windows; user-context execution must be explicitly requested.
- Support stop-on-error and continue-on-failure instruction execution. Preserve step-level failure results in either mode.
- Default Agent logging records lifecycle and error metadata without dumping all command output. Add an Agent-configurable verbose mode for expanded output capture.
- Policy withdrawal removes policy-owned local artifacts/state and records the removal action.
- Group synchronization is scheduled/configurable and has a manual Sync now action.
- Maintain persistent policy-to-group assignments and run background reconciliation so newly matching devices automatically receive the active assigned policy revision without a manual redeployment.

## Open gates; do not guess

- [x] Agent transport: persistent outbound NATS over WSS/TLS on TCP 443 is the approved architecture (DEC-053/DEC-088); NATS remains the broker/message switch. Private Server-to-broker and broker-cluster links use native NATS/TLS. Browser/admin/Setup surfaces use HTTPS under DEC-052. DEC-088 supersedes the earlier DEC-085 no-DNS-match exception: standard PKIX/DNS SAN plus exact SPIFFE URI verification is required with `InsecureSkipVerify=false`.
- [ ] Define approval requirements, second-person approval, MFA step-up, notification, waiver authority and per-action/task propagation.
- [ ] Define behavior when devices leave a policy-target group.
- [ ] Define whether policy withdrawal reverses system changes or only removes policy-owned files/state.
- [ ] Define the exact user-context execution selection and behavior when no user is logged on.
- [ ] Define continue/stop error behavior scope/default and verbose output retention/upload.
- [ ] Define signing private-key custody, rotation, revocation and offline Agent trust updates.
- [ ] Confirm group sync default interval; one hour is a suggestion, not approved.


---

# Messaging architecture implementation and capacity gate (2026-12-03)

**OWNER-APPROVED:** NATS is the selected messaging platform for the current Euryphos architecture. Broker selection is not an open task. See [Owner Decisions and Open Questions](PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions), section H.

- [x] Agent edge transport: NATS over WSS/TLS on TCP 443 selected under DEC-085. No gRPC-only Agent transport is selected; native NATS/TLS remains for private service and cluster links.
- [x] Core NATS for transient live events; JetStream for durable instructions, acknowledgements and results.
- [x] JetStream Object Store selected for chunked policy/instruction package content.
- [ ] Implement the approved Core NATS, JetStream and Object Store architecture; topology, retention, replication, subject ACLs and capacity remain engineering work.
- [ ] Define immutable object keys and preserve policy revision history in Euryphos authoritative state.
- [ ] Design message subjects, per-Agent authorization, group fan-out, acknowledgements, TTL, deduplication, backpressure and reconnect recovery.
- [ ] Benchmark the selected NATS architecture with realistic Agent traffic and failure scenarios before making capacity claims.
- [ ] Do not spend implementation effort benchmarking broker alternatives unless measured requirements expose a concrete NATS limitation and the owner reopens the decision.
- [ ] Benchmark persistent connections, steady-state heartbeat/inventory traffic, policy fan-out, chunked object transfer, reconnect storms, acknowledgements, offline delivery and recovery.
- [ ] Measure CPU, RAM per connection, throughput, p95/p99 latency, queue growth, reconnect recovery, duplicate/redelivery behavior and operational cost.
- [ ] Implement and test the approved Core NATS/JetStream boundary. Use durable semantics for work/results that must survive disconnection; Core NATS alone does not provide offline delivery.
- [ ] Implement JetStream Object Store chunked policy payload transfer. Keep package revisions immutable by object key and preserve authoritative revision history in Euryphos. Always verify application signatures on the Agent.
- [ ] Do not introduce Kafka/Pulsar as primary Agent connection infrastructure absent measured need; consider them later for separate telemetry/event-stream analytics if justified.

No vendor connection-count claim is a substitute for Euryphos-specific capacity qualification.

---

# Compliance-first refactoring and Agent scheduling requirements (2026-12-03)

## Required work order

The immediate development objective is to bring existing code into compliance with owner-approved requirements before adding capabilities that do not yet exist. Do not mix correction work with feature expansion in the same backlog classification.

Use these task classes throughout the backlog:
- **FIX** — existing behavior or architecture contradicts an approved requirement.
- **COMPLETE** — an existing implementation is partial and must be finished.
- **VALIDATE** — implementation exists, but correctness or requirement coverage has not been demonstrated.
- **DEVELOP** — capability is not implemented and belongs to later feature development.
- **DECISION** — owner input is required; do not guess or implement a proposal as approved.

First audit and classify all existing Server and Agent behavior. Prioritize FIX items, then COMPLETE and VALIDATE items needed to establish a compliant foundation. Only after the existing implementation has been corrected and qualified should the team begin DEVELOPs. Preserve useful foundations unless source review proves they conflict with requirements; do not perform broad deletion or rewrites without tracing dependencies, data preservation, security behavior and tests.

## Agent heartbeat, check-in and randomized fleet staggering — owner-approved

- Heartbeat and other Agent check-in intervals are configured in the Agent configuration file and expressed in **seconds**. Do not hard-code a fleet-wide cadence as an unchangeable product default.
- The Agent configuration also exposes a random-stagger window. Its default is **600 seconds (10 minutes)**.
- For larger deployments, recommend a stagger window of **900 seconds (15 minutes) or greater**. This is guidance, not a hard upper or lower deployment limit.
- Agents independently randomize their initial connection/startup offset, routine scheduled check-in timing, and reconnection attempts within the configured scheduling/stagger rules. A common outage, service restart or broker restart must not cause all Agents to reconnect at the same fixed delay.
- Reconnection retries must use bounded randomized backoff/jitter. Repeated retries must not synchronize into a retry storm.
- Apply the same fleet-load-spreading principle to enrollment/initial connection, heartbeat, routine check-ins, inventory synchronization, policy synchronization and recovery after connectivity loss, while keeping lightweight liveness distinct from full inventory refresh.
- Randomness is generated independently per Agent and per retry/scheduling event; do not derive a deterministic fleet-wide schedule from a shared timestamp or fixed interval.
- Expose the relevant timing controls in the Agent configuration with documented units, defaults and validation. The Server must not assume all Agents use identical intervals or stagger windows.
- Urgent server-originated notifications and instructions use the persistent NATS/WSS/TLS connection and must not wait for the next periodic check-in.

### Acceptance criteria

- Configuration values are parsed and validated as seconds, with safe handling of zero, negative, malformed and excessively large values.
- Tests demonstrate that independent Agents produce distributed startup, periodic and reconnect schedules rather than a single synchronized burst.
- Tests cover simultaneous loss and restoration of connectivity across a simulated fleet, including repeated failures and backoff bounds.
- Load tests measure connection-attempt distribution and broker/server recovery under large reconnect events; do not claim fleet capacity without measured results.
- Documentation distinguishes heartbeat/liveness cadence, inventory refresh cadence, policy synchronization cadence and random-stagger window. Do not silently treat them as one timer.

## Immediate audit sequencing

1. Build a source-backed inventory of Server and Agent packages, runtime paths, configuration, database state, installers, UI routes and tests.
2. Compare each existing behavior against the owner decisions and product requirements; record evidence and classification.
3. Create a prioritized FIX list with impact, dependencies, security/data risk, affected files and required regression tests.
4. Correct the highest-risk architectural and security contradictions first (including the selected NATS WSS/TLS transport, HTTPS-only HTTP ingress, enrollment/identity, durable Agent state, authorization and PKI policy).
5. Correct product-model and UI contradictions, legacy job/action surfaces, group/policy reconciliation and inventory mismatches.
6. Complete and validate the corrected foundations with CI and targeted integration/platform tests.
7. Move genuinely absent capabilities into a separate DEVELOPs phase and order them by dependency.

Do not treat this list as proof that the audit is complete. Findings must be source-verified and marked with their evidence and validation status.


## Completed work index — compact history

These items are completed on current main. They are retained only as a navigation index; old branch narratives, failure transcripts and per-run CI logs belong in GitHub history, not the active backlog.

| Area | Completed baseline | Evidence |
|---|---|---|
| Agent scheduling | Random startup/enrollment staggering and bounded retry jitter | Agent scheduling implementation commit |
| FOSS supply chain | Pinned Syft/Grant/govulncheck, SBOMs and license gates in both repos | DEC-086 CI workflows |
| NATS base | Master NATS client, role-separated identities, auth-callout, loopback WSS and strict PKIX/SPIFFE verification | Server PRs #57, #76–#81 |
| Inventory/groups | Source extraction, correlated dynamic-group reconciliation and empty/null safeguards | Server PR #58 |
| Administrator safety | Last-admin, role/password races, session revocation and self-disable audit attribution | Server PR #65 and #105 |
| Operator/API correctness | Audit keyset pagination, stale-inventory rejection and device-list identity fields | Server PR #66 and current-main validation |
| Device transport | Restricted enrollment, UUID-bound certificate, device mTLS/WSS, per-device ACLs | Server PRs #79–#84; Agent PRs #24–#30 |
| Durable NATS work | SQL outbox/inbox, results, progress, running leases, replay/restart, Force Cancel | Server PRs #85–#93; Agent PRs #31–#40 |
| Signed delivery expiry | Protected ML-DSA-87 key, registry/trust sync, canonical manifest, Agent verification, Server acceptance enforcement | Server PRs #98–#104; Agent PRs #41–#44 |
| Current correctness | Group summaries exclude merged devices; dynamic rule blanks rejected; audit actor preserved | Server PR #105 |

Do not treat these merged foundations as unfinished. Remaining work and qualification gates are listed in P0–P9 and the Current Work Queue below.

## Current work queue reconciliation — 2026-12-08

This is the authoritative active issue list. Merged PR details are intentionally not repeated here; use GitHub history for implementation evidence.

### Completed and removed from the active queue

- Server/Agent NATS transport foundations: restricted bootstrap protocol, device-issued identity/certificates, device-scoped WSS ACLs, work notifications, encrypted inbox, results/progress/lease heartbeats, replay/recovery and Force Cancel implementation are merged. Do not recreate these components.
- Server P0.3 implementation and Agent claim-path integration: signed absolute delivery expiry, claim-bound acceptance, signer verification, encrypted persistence and Server enforcement are merged (Server #104; Agent #43/#44). The remaining work is paired qualification, Setup lifecycle and explicit owner policy decisions.
- Agent PR #45 (live pinned-NATS bootstrap integration) and #46 (claim/job identity validation) are merged; both have passing CI evidence.
- Server PR #105 group-count and administrator self-disable audit corrections are merged and validated.
- P3.1.1d bounded progress retention/replay recovery and completed Force Cancel implementation are merged. Their remaining work is integration/host qualification, not initial feature implementation.
- P1.6.4.5 bounded CRL generation/validation primitive is complete (issue #26 closed). The separate runtime lifecycle is #107.
- P0.8 FOSS supply-chain baseline is implemented in both repositories' CI. It is a maintenance/release requirement, not a missing foundation.
- Server audit keyset pagination, stale-inventory protection and the device-list operator fields/search are merged. Treat their earlier "CI pending" entries as historical checkpoints, not active tasks.

### Open Server issues — source of truth

- **#53 — NATS bootstrap installer/package integration.** Bootstrap protocol and Agent CLI are implemented and live-tested. The standard Linux installer still defaults to transitional HTTPS bootstrap. Carry broker FQDN/trust/credential through package configuration, make NATS bootstrap the default, and fail closed without HTTPS fallback.
- **#95 — P0.3.1 paired expiry qualification.** Deterministic Server #109 and Agent #49 just-before/at/after boundary tests are complete and CI-green. Remaining: actual Agent + Server + pinned-NATS lost-ACK, restart, post-deadline accepted work, late-unaccepted work, duplicate/stale notification and audit/state scenarios.
- **#96 — P0.3.2 signer lifecycle/trust freshness.** Protected seed storage, root initializer, Server registry and Agent trust sync/verification are merged. Remaining: Setup initialization/registration/activation/rotation/revocation workflow, paired refresh/restart/revocation tests, and owner decision on maximum offline trust age.
- **#106 — configurable certificate renewal policy.** Remove the staged-renewal handler's fixed 30-day window; use the DEC-003 customer-configurable setting with a 90-day default and 365-day default device leaf lifetime.
- **#22 — disposable Debian 13/systemd qualification.** Exercise Master NATS activation, HTTPS first install/upgrade, reboot, recovery guard and interruption/failure-injection paths on the intended Proxmox CT profile.
- **#107 — protected CRL runtime lifecycle.** Protected storage, distribution, freshness policy, runtime fail-closed enforcement, session/revocation behavior and recovery. The CRL generation/validation primitive in #26 is already complete.
- **#54 — common group targeting.** Shared direct-device/group target resolution for Policies, information Questions and Tasks/Actions, immutable target history and RBAC independent of group membership.

### Open Agent issues

- **#47 — staged certificate renewal.** Local replacement key/CSR/certificate files, mTLS-only submission, idempotent retry and partial-file recovery. Depends on Server #106. Keep the active identity unchanged until separate proof-of-possession activation/cutover.
- **#48 — indeterminate interrupted outcomes.** Confirm Server result-status/aggregation/audit support, then report uncertainty as `indeterminate`; do not replay uncertain work.

### Product work after these dependency gates

- **P0.4:** Replace the transitional generic `jobs/job_targets` model with first-class Instructions, Questions, Actions, Tasks, Policies, Deployments and Results; use common versioned revisions; provide per-device history, approval/RBAC, state transitions and operator workflows.
- **P3.1.1e:** Complete NATS-first logical check-in, request reconciliation, policy revision sync, event delivery and the final XML Agent configuration/migration. Claim, start, presence and inventory still use transitional HTTPS.
- **P3.1.1f:** Measure fleet-scale and failure behavior: reconnect storms, broker/Server/DB loss, queue pressure, dispatch and inventory latency, CPU, memory, file descriptors and p95/p99. The >1M objective is not a current capacity claim.
- **P7.4 / #54:** common group targeting is listed above; don't build separate targeting semantics in each product area.
- **P0.6 / P8:** general policy/update/release artifact-signature integration, full TLS/provider/FIPS profile qualification, RBAC/identity and independent security review. Existing instruction-expiry signing is a narrower implemented path, not general artifact signing.
- **Deployment/product qualification:** public WSS routing, installer/package provenance on a real tagged release, Debian 13/Proxmox clean install/upgrade/backup/restore, Windows service lifecycle and supported-distribution matrix.
- **P9.0 / issue #108 — regression inventory and readiness gate:** trace owner-approved requirements to Server/Agent source, tests, CI and qualification evidence; classify mocked/unit, live pinned-NATS, platform/package and disposable-host coverage; add negative, replay, restart and boundary cases. Begin now while feature work continues.
- **Product tuning:** after the core regression workflow and reference-target qualification stabilize, establish reproducible small/larger fleet baselines, measure CPU/memory/SQLite/NATS/network/queue and p50/p95/p99, then optimize measured bottlenecks and rerun regression. Do not optimize from assumptions or claim >1M capacity without evidence.

### Scope and decision guardrails

- Preserve the self-hosted Server + separate privileged Agent model, SQLite as the current local all-in-one database, NATS as the messaging switch, outbound-only Agent connectivity and per-device certificate/subject authority.
- Devices exist independently of groups. Groups are optional targeting collections, never an enrollment state or permission boundary.
- Euryphos is not a general application distribution platform or SCCM replacement. Installed-software inventory and OS patch management are distinct from arbitrary software deployment.
- Keep Setup (deployment lifecycle), Maintenance (Server administration) and Console (fleet operations) separate.
- Do not expose remote SQL/NATS, clustering, HA or alternative topology selections until the full installer, trust, health, upgrade, rollback, backup and recovery lifecycle exists.
- Keep undecided policy values undecided: delivery TTL default, maximum offline signer-trust age, shared-bootstrap scope/rotation/quotas, heartbeat/inventory defaults, policy language/runtime, and final approval/conflict/status semantics. Record an explicit owner decision before choosing.
- Never mark CI, a mock or a code-level integration test as disposable-host or production qualification. Never claim FIPS/CNSA/CMMC/DoD compliance or capacity without evidence for the exact build and deployment.

