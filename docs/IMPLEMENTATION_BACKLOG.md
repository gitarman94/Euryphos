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
| **Agent messaging** | P3.1.1a/b/c/d, Force Cancel and durable claim acceptance are merged. Signed delivery expiry is also wired: Server PR #104 signs claim expiry and enforces deadline/signer status at durable acceptance; Agent PR #43 verifies/persists the envelope and recovers accepted claims; Agent PR #44 advertises capability only over device mTLS. Paired boundary/restart/replay/revocation qualification and Setup signer activation remain under Server #95/#96. TTL remains disabled unless explicitly configured; offline trust age is an owner decision. Agent PRs #45/#46 are merged and tested. Final XML config, public WSS routing, Debian 13 deployment qualification and load/failure testing remain |
| **Device identity** | Reusable shared package bootstrap is owner-approved for enrollment; Server-issued per-device certificates and configurable automatic renewal are required. Credential scope, rotation and abuse controls remain open |
| **Agent synchronization** | XML-configured logical check-in reconciles requests, policy revisions, certificate status, device facts and queued results. New policies, information requests and urgent commands are pushed immediately; staggering and rollout pacing are part of the design |
| **Policy engine** | Owner-approved requirement: server-authored code policies can target individual devices or optional groups and enforce desired state through periodic/event-triggered evaluation; runtime and signing are open |
| **Administrator access** | Fine-grained per-capability RBAC for individuals and groups is required; Active Directory compatibility is required; exact integration is open |
| **Setup** | Must manage certificates, services, settings, upgrades and reboots across the Server stack; topology/orchestration is open |
| **Agent privilege and data** | Linux root / Windows SYSTEM service without user prompts; collected/exchanged Agent data stored in encrypted local database file(s) |
| **Endpoint platforms** | Windows 10+, Windows Server 2016+, Debian/Arch/Fedora families and derivatives; macOS deferred |
| **Scale** | Small co-located deployments through more than one million endpoints; measurable capacity and latency targets still require testing |
| **Deployment topology** | Master, SQL and NATS are independent components and may be co-located or separated in any supported combination; optional external SNI-aware L4 load balancing uses NATS TLS passthrough. Current Setup still supports Master + local SQLite + optional local NATS only |
| **Next major engineering outcome** | Finish paired P0.3.1/P0.3.2 qualification, Setup signer lifecycle and explicit trust/TTL policy decisions (#95/#96); then resolve configurable certificate renewal (#106 / Agent #47), interrupted-job outcome semantics (Agent #48), operational qualification (#22), CRL runtime lifecycle (#107), and common group targeting (#54). P0.4 first-class Instructions, P3.1.1e logical check-in/policy sync and P3.1.1f load/failure qualification remain later milestones. |

**How to use this backlog:** the short checkpoint below shows the current state. The P-sections hold the detailed work, acceptance criteria and dependencies. Use the [Project Handoff](PROJECT_HANDOFF.md) for source-level facts and history; use the [Lifecycle Reference](PROJECT_HANDOFF.md#consolidated-system-lifecycle-reference) for diagrams.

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
- **P3.1.1d remaining boundary:** work-available wake-up, terminal-result delivery, running-lease heartbeats, execution progress, bounded retention, delayed-result safeguards, Agent restart after lost receipt and Master NATS runtime/outbox reconstruction are merged and pinned-broker-qualified. PR #93 reconstructs the Master NATS subsystem over the same durable SQLite DB and broker identity; it does not restart the whole production Master executable/host. P3.1.1d is complete at the tested subsystem boundary. Explicit administrator Force cancel remains unimplemented; Agent-reported `cancelled` is not a Server-issued command. Claim acquisition/start acknowledgement and ordinary device-presence heartbeat remain HTTPS; progress and running-lease traffic retain HTTPS fallback. No JetStream durable consumer, public WSS listener or production/fleet-scale qualification is claimed.
- **Next implementation — Force cancel control plane:** implement owner-approved instruction-level Force cancel across Server, NATS and Agent. Define durable request/target/ack states, stable request identity, SQL outbox retry, reconnect priority, encrypted local tombstones, cooperative cancellation of matching process trees, actual per-device outcome reporting, offline behavior, audit and expiry/retention. A queued request, publish or broker ACK is not proof of termination.
- **Still outstanding:** owner-approved Force cancel control plane; P3.1.1e logical check-in, policy sync and event delivery; P3.1.1f load/failure qualification; final XML Agent configuration and migration; public WSS ingress; Debian 13/Proxmox CT and Windows endpoint qualification.
- Existing Server SQLite enrollment, device-certificate issuance, current-CRL verification and Agent local key/CSR/certificate storage are reusable. Do not recreate these foundations.
- The final XML Agent configuration schema and migration from JSON remain explicit product work. PR #25 uses temporary environment settings for this one-time bootstrap-only step; it does not claim to implement the final XML contract.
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
- Reconcile the current Server/Agent communication path with persistent outbound NATS over WSS/TLS on TCP 443 (DEC-085). NATS remains the fleet connection switch; existing HTTP polling is transitional and must not be mistaken for the target.
- Inspect NATS service, Master client, PKI identities, broker configuration, WSS listener, external ingress and ACLs. Current health-probe support is not business messaging, Agent connectivity, JetStream delivery or production broker support.
- Replace the current loopback-only NATS client/config assumptions with topology-driven configuration while preserving the local single-node default. Master must connect to its configured NATS endpoint(s) with verified TLS and exact provisioned broker identity; NATS listener configuration must support Agent WSS and the selected cluster topology before Setup exposes remote placement.
- **Partial implementation on branch `feat/topology-aware-nats-client` (not merged):** the protected deployment manifest accepts an optional native NATS TLS endpoint, SNI/server name and exact per-deployment broker SPIFFE allowlist. The Master client retains standard TLS verification and adds exact SPIFFE identity verification; the loopback default derives its existing local broker identity. Setup and the broker listener still provision only the loopback topology. Remote deployment is not complete until NATS server certificates, listener binding, private network exposure, WSS listener, broker ACLs and Setup lifecycle are implemented and tested.
- Agent-edge DEC-053 now follows DEC-088: use standard DNS hostname verification plus exact SPIFFE URI verification with `InsecureSkipVerify=false`. The old no-DNS-match exception and custom-verifier prototype are superseded; do not merge the `InsecureSkipVerify=true` prototype.
- Define a SQL storage interface without changing the current SQLite behavior. Keep SQLite on local persistent storage; choose and qualify a fully FOSS client/server SQL engine before enabling a separate SQL host. Do not assume PostgreSQL or place SQLite on a network share.
- Extend Setup's deployment manifest and component lifecycle to support any supported Master/SQL/NATS placement combination. Each role needs its own install, credentials, health, upgrade, rollback, backup/restore and recovery handling; do not offer partial placements in the UI.
- Implement the NATS Agent-facing WSS listener on TCP 443 and private native NATS/TLS links. Keep the NATS service unprivileged and hardened; keep private keys readable only by the NATS service identity. Listener addresses and advertised endpoints must be configuration-driven rather than hard-coded to loopback.
- Keep native NATS/TLS for private Master-to-broker and broker-cluster links. Do not expose the native NATS client listener to endpoint networks.
- Validate broker PKIX chain, validity, ServerAuth EKU and DNS SAN against the configured broker endpoint using standard Go TLS verification, then require the exact provisioned SPIFFE URI. Agents present individual device certificates for mTLS and receive only device-scoped NATS permissions.
- Configure the public Agent-facing DNS name as TLS SNI and require it to match the broker certificate DNS SAN. Independently verify the exact SPIFFE URI. Optional SNI load balancing must pass the Agent TLS session through unchanged.
- **DEC-085 TLS identity conflict superseded by DEC-088:** standard DNS hostname/SAN verification plus exact SPIFFE URI verification is now required, with `InsecureSkipVerify=false`. Implement the standard Go TLS path and add real NATS WSS/mTLS integration tests. Do not use the former blank-ServerName custom verifier or `InsecureSkipVerify=true`.
- An optional external L4 load balancer may inspect SNI and distribute new Agent connections across healthy NATS nodes behind one stable public NATS URL. It must not terminate/re-originate Agent TLS. Existing persistent connections stay on their selected node; NATS cluster routing and JetStream replication provide inter-node messaging and durability. Do not treat the load balancer as a message-level router or as a replacement for NATS clustering.
- For a multi-node NATS pool, provision an explicit set of allowed broker SPIFFE identities to each Agent (or design and approve a shared cluster identity separately). Never use wildcard URI matching. Health checks must remove failed nodes from new-connection selection; reconnect and jitter must avoid synchronized fleet reconnect storms.
- Add real NATS WSS/mTLS integration tests for SNI routing, end-to-end TLS passthrough, valid/invalid SPIFFE identities, untrusted issuer, expiry, wrong EKU, missing/invalid Agent client certificates, WebSocket Upgrade, NATS PING/PONG, idle timeouts, disconnect/reconnect, reconnect storms, backend health failure, NATS advertisement/discovery and node recovery.
- Preserve SQL as authoritative application state and NATS as the messaging layer. The current embedded SQLite file must remain on local persistent storage and must not be shared over a network.
- Separate policies, deployments, Questions, Actions, Tasks, instruction executions, results and device inventory according to approved product concepts.
- Refactor oversized files and mixed responsibilities where the audit shows this is needed; avoid gratuitous fragmentation.

- **Force cancel implementation — MERGED; CANCELLATION-BEFORE-CLAIM LIVE-BROKER-QUALIFIED; ACTIVE-PROCESS QUALIFICATION OPEN (2026-12-08):** Server PR [#94](https://github.com/gitarman94/Euryphos/pull/94) merged as `c6ea27d4781e491b4b81a9cb6b06c48d6a53ed66`; Agent PR [#37](https://github.com/gitarman94/Euryphos-Agent/pull/37) merged as `c36968529525d48f418ae93f1388f842febcb5c3`. Server delivers durable Force Cancel controls through the SQL outbox on device-scoped `.control` subjects, exposes an admin-only endpoint and Jobs detail UI, authenticates Agent reconnect/result APIs, verifies correlated target identity, and records audit/outcome state. The Master publish ACL permits only `euryphos.v1.devices.*.control`. The reconnect endpoint returns the canonical validated outbox payload so NATS and HTTPS use identical envelope metadata and timestamp. Agent persists encrypted tombstones, subscribes to its own control subject, reconciles cancellations before ordinary work, prevents pending work from starting, cooperatively cancels active execution, terminates managed process trees on supported platforms and reports outcomes without claiming unverified termination. Real Agent + pinned NATS 2.15.3 cancellation-before-claim passed three times ([#81](https://github.com/gitarman94/Euryphos/actions/runs/48046672858), [#82](https://github.com/gitarman94/Euryphos/actions/runs/48046822066), [#84](https://github.com/gitarman94/Euryphos/actions/runs/48047343164)). Agent full validation passed [#1129](https://github.com/gitarman94/Euryphos-Agent/actions/runs/48045981873); Server full validation and supply-chain passed [#4369](https://github.com/gitarman94/Euryphos/actions/runs/48047330955) and [#4370](https://github.com/gitarman94/Euryphos/actions/runs/48047343189). This remains transitional against legacy `jobs/job_targets`; P0.4 first-class Instructions is not implemented. Offline endpoints may continue until reconnect. Active-process termination with real child trees, Agent/Master restart and race qualification on representative Linux/Windows hosts remain open. macOS native support is deferred.
### P0.3 — Correct instruction lifecycle before expanding execution

**Implementation tracker:** [Issue #95 — delivery expiry and durable Agent acceptance](https://github.com/gitarman94/Euryphos/issues/95).
- Implement explicit per-target states and durable execution identity/journaling. **The claim-bound durable acceptance step is implemented and merged on both main branches**; see the execution checkpoint above. Remaining P0.3 work is signed expiry enforcement and boundary/restart tests.
- Delivery TTL expires only work not yet received/accepted by the Agent. An instruction received/accepted by the Agent before delivery TTL expiry remains valid even if it has not started; it may execute and finish after the deadline and must return its output.
- Server must own authoritative expiry and retirement/invalidation of pending delivery records for the selected transport. Durable acceptance is implemented; the signed absolute expiry and expiry enforcement are not. Current wake-up delivery uses the SQL outbox and Core NATS; do not assume JetStream business messaging is implemented. The signed expiry dependency is tracked in [issue #96](https://github.com/gitarman94/Euryphos/issues/96).
- **Force Cancel implementation and process-tree coverage:** cancellation-before-claim is live-broker-qualified; Linux active-process-tree cancellation also passes an actual Agent + Server + pinned-NATS integration, and native Windows Agent process-tree termination passes CI. Remaining race, Agent restart/offline-reconnect and full Windows cross-repository qualification are still required. Offline Agents may continue until they reconnect; report that limitation honestly.
- **Acceptance boundary implemented on both main branches:** the NATS `work_received` receipt remains a wake-up acknowledgement only. A separate authenticated acceptance record is sent after the Agent persists the exact claim and payload to encrypted SQLite. Server stores and audits the claim-bound receipt and will not requeue an accepted claim when its receive lease ages out. See [issue #95](https://github.com/gitarman94/Euryphos/issues/95). Signed expiry/TTL is still open; Agent-reported time is not treated as a trusted signed time.
- Agents check outstanding force cancellations as a top-priority reconnect operation before ordinary queued work. Offline Agents may continue running until reconnection; report that limitation honestly.
- Agents stop matching running work where possible, prevent matching pending work from starting, and report completed-before-reconnect work without rerunning it.
- Track per-device cancellation outcomes; do not equate request publication or message acknowledgment with process termination.
- Add tests for TTL boundary races, delivery/reconnect, receipt-before-expiry followed by local execution after expiry, rejection when receipt occurs after expiry, cancellation while connected/offline, process completion before reconnect, duplicate messages, lost acknowledgments, and cancellation retry.

### P0.4 — Rework existing data model and operator interface
- Current Server schema centers on generic jobs/job_targets/job_alerts and lacks the complete first-class Questions, Actions, Tasks, Policies, revision, delivery-expiry and cancellation model.
- Preserve device inventory, group membership, authentication, audit, PKI and job-claim foundations where they satisfy requirements; identify gaps and conflicting legacy semantics.
- Current Console source embeds a large UI in one source constant and the current operator workflow is Jobs-centric. Restructure the product areas around Policies, Deployments, Results and Instructions, with device-level policy/instruction history.
- Agent PendingJob execution state has been moved from JSON configuration into an AES-256-GCM encrypted local SQLite journal with crash-safe migration/recovery. Separate claim-retirement tombstones are persisted and reconciled before ordinary work; these are not Force-cancel tombstones. Force Cancel controls, encrypted tombstones, reconciliation and cancellation behavior are merged on both repositories; cancellation-before-claim and Linux active-process-tree end-to-end coverage have passed, native Windows Agent process-tree CI has passed, and local Linux/Windows natural-exit race tests are merged. Full Server–Agent natural-completion races, offline/reconnect, Agent-restart and full Windows cross-repository qualification remain open. P0.4 still requires first-class Instructions/Tasks/Actions/Policies, revisioning, durable policy/result data and operator workflows.
- Current Server schema initialization includes in-code schema version records (through version 16). Respect the owner preference to avoid a separate migration SQL file, but assess safe compatibility/data preservation before simplifying or removing existing schema upgrade logic.

### P0.5 — Correct PKI and certificate lifecycle defaults
**Endpoint default correction implemented on main:** endpoint device certificates now use a separate 365-day default lifetime and a customer-configurable 90-day renewal eligibility window. Both are editable Server settings: `pki.endpoint_certificate_lifetime_days` and `pki.endpoint_certificate_renewal_window_days`. The generic internal-service leaf lifetime remains 90 days; the shared PKI default was not globally changed. Server CI passed in [run 47199533937](https://github.com/gitarman94/Euryphos/actions/runs/47199533937), including tests, vet, packaging, NATS integration, builds and cross-builds.

- Preserve the staged replacement foundation and complete proof-of-possession, activation/rollback, overlap, revocation/CRL enforcement and audit history.
- Keep endpoint, browser HTTPS and internal-service certificate profiles distinct. Actual Debian 13 issuance/renewal qualification and the final NATS-based Agent renewal lifecycle remain open.

### P0.6 — Correct enrollment, authorization, grouping and transport security
- Replace legacy username/password enrollment, reusable bearer device credentials and pending/manual device approval with the approved restricted shared-bootstrap flow, Server-issued permanent device UUID and unique revocable device certificate; no second manual approval after valid authorized bootstrap.
- Replace the admin/enroller-only role model with granular per-capability RBAC and permission assignment to users/groups.
- Preserve static and dynamic local groups, then add the approved external-source integration/synchronization for LDAP, Active Directory and SCCM collections plus scheduled/manual refresh and idempotent membership reconciliation.
- Add persistent policy-to-group assignments and background delivery to newly qualifying members; do not confuse one-time job target snapshots with persistent policy targeting.
- **DEC-052 source correction committed to `main`:** removed the plaintext API listener and standalone HTTP UI listener; browser, administrator API and Setup HTTP calls now use verified HTTPS. Installer provisions/preserves the Master HTTPS identity, removes legacy listener configuration, rejects port 80 and performs CA-verified HTTPS health checks. First-run self-signed Master leaf is purpose-bound and create-once. Setup health, bootstrap, inspection, Maintenance handoff and PKI receipt paths were migrated. Final CI and Debian 13 clean-install/upgrade qualification remain required before closing this correction.
- Remove general software install/uninstall from the Euryphos product action surface; retain inventory of installed software. Keep OS patch management separate from general application distribution.

### P0.7 — Consolidate documentation and rework implementation sequencing
- Refactor the oversized/duplicated backlog, handoff and decision text into concise, navigable documents while preserving every current owner-approved requirement and material decision.
- Keep the README installation path simple; keep the Product Manual focused on operator-facing behavior; keep one authoritative decision register and one concise continuation handoff.
- Retain individual flow diagrams and security lifecycle references where they add operational value; remove obsolete overview/lifecycle material only after verifying no unique requirements or recovery steps are lost.
- Replace obsolete milestones and duplicate/stale task descriptions with a dependency-ordered work plan based on the audit.
- Keep approved requirements, proposals, open decisions and implemented facts explicitly separated.
- Promote source correction and test gaps above new feature development. Move feature work behind the architectural prerequisites it depends on.

### P0.8 — Add FOSS SBOM and software supply-chain gates
- Baseline FOSS tools: Syft (Apache-2.0) for SPDX/CycloneDX SBOM generation, Grant (Apache-2.0) for license policy and govulncheck (BSD-3-Clause) for Go vulnerability reachability. Preserve CC-BY 4.0 attribution for Go vulnerability database records.
- Grype (Apache-2.0) is conditional until every enabled vulnerability feed is license-audited. Use only an approved feed set; exclude non-commercial, no-derivatives or commercial-scanner-restricted sources unless separately licensed. The upstream grype-db tool supports provider selection; do not build a replacement database engine.
- Generate SPDX JSON and CycloneDX JSON SBOMs for Server and Agent release artifacts; preserve SBOMs and machine-readable scan results with each tagged release.
- Pin tool versions and verify downloaded tool releases/checksums/signatures. Audit the complete transitive dependency/license inventory of tools and product dependencies; treat unknown/missing license data as a review gate.
- Keep SBOM tools out of the Euryphos Server/Agent runtime initially. No mandatory proprietary scanner, closed SaaS analysis dependency or upload of private source/customer endpoint inventory to a vendor service.
- Endpoint SBOM collection is a separate design/test item. Qualify Windows installed-application coverage, Linux package coverage, performance, payload size and offline data before bundling or fleet-wide invocation. Do not assume a filesystem SBOM replaces native Windows application inventory.

**Exit criteria:** both repositories have been audited; every current requirement has a source-level status and evidence; incompatible behavior is identified and sequenced; the revised backlog is internally consistent; no destructive code change is made without a dependency and recovery plan.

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

## Current execution checkpoint — 2026-12-03

- **P1.6.5.1:** mandatory administrator/API/Setup HTTPS ingress, self-signed identity provisioning and all five Setup HTTPS conversions are committed to `main`; all Server CI checks passed in [run 47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868). PR #51 was closed as superseded; Debian 13 qualification remains.
- **Agent mTLS:** server and Agent transports are merged; dedicated ingress remains disabled. The full server-Agent qualification harness still needs to run on a disposable Debian 13 target.
- **Device certificate renewal:** server-side staging is merged. Agent staging is in Agent PR #11; proof-of-possession activation, overlap, old-certificate revocation, CRL publication and lost/expired-device recovery remain open.
- **Server deployment:** Debian 13 is the reference target. DNF/RPM/SELinux paths are implemented but require real RHEL-family qualification. A signed tagged release and actual artifact-consumption test are outstanding.
- **Product gaps:** OS patch discovery/installation, desired-state configuration, performance telemetry, complete Windows service lifecycle, macOS support, enterprise identity and measured scale remain unfinished. General application install/uninstall and a software deployment catalog are out of scope; installed-software inventory remains supported.

Use the Project Handoff for implementation history and CI evidence. This backlog tracks open work and the next dependency-ready milestone.

### P1.6.4.1 — staged leaf-renewal foundation (merged PR #12)

PR #12 is merged into `main` at `14d25c7c0fc3732260c8e9dd8ad1707ea38e4d15`. Branch and PR validation passed ([runs 46684276484](https://github.com/gitarman94/Euryphos/actions/runs/46684276484), [46684295358](https://github.com/gitarman94/Euryphos/actions/runs/46684295358)); post-merge `main` validation passed ([run 46684623799](https://github.com/gitarman94/Euryphos/actions/runs/46684623799)). The implementation branch was `feature/p1.6.4.1-staged-leaf-renewal`.

- The verified-SSH Setup API can request a renewal CSR for an existing Master browser or provisioned internal-service identity. The new P-256 private key and CSR are generated on the target; only the CSR, operation ID and prior public certificate metadata return to the workstation.
- Pending material is stored below the fixed `/etc/euryphos/pki/pending/<operation-id>/` hierarchy. The pending root and operation directories are root-owned `0700`; pending key, CSR, record and candidate-chain files are root-owned `0600`. The unprivileged Main Server service account cannot traverse this location.
- The operation record binds a 128-bit lowercase hexadecimal operation ID to the typed service identity and SHA-256 fingerprint of the active certificate. Retries return the existing CSR for the same operation. Existing operation directories and candidate chains are never overwritten.
- For Euryphos-managed PKI, the root-only helper validates the pending key/CSR, rechecks that the active certificate is unchanged, uses the root-only online intermediate key, validates the resulting chain and stages the candidate.
- For customer PKI, Setup can relay a customer-signed chain. The target validates it against the currently installed trust roots and pending key. Trust-root replacement is explicitly excluded from this operation.
- Both staging paths require the same exact identity and a candidate fingerprint different from the active certificate; the candidate must remain valid at staging time and expire later than the active leaf. The active key, CSR and certificate slots are read-only throughout the operation.

**Not included in 1.6.4.1:** Maintenance UI, durable workstation approval/journal integration, pending-operation inspection/cleanup, automatic renewal scheduling, expired-leaf recovery, activation, reload/restart, health verification, rollback, revocation or CA rotation. A staged candidate is inert and is not consumed by the browser HTTPS listener or any internal runtime. Do not treat successful staging as deployment success.

The active leaf must still be valid when this first workflow starts; expired-leaf recovery is a separate procedure. No database/schema changes, live deployment changes, listener changes or certificate activation are made by this increment.
 
### P1.6.4.2 — durable renewal approval and inspection/recovery (merged PR #13)

PR #13 is merged into `main` at `44943d0c3b37b104ac4463b55e4e91c37bd54888`. Branch and PR validation passed all Go tests, vet, Linux packaging checks, server/helper/Setup builds and Windows/macOS Setup cross-compilation ([runs 46725165311](https://github.com/gitarman94/Euryphos/actions/runs/46725165311), [46725203360](https://github.com/gitarman94/Euryphos/actions/runs/46725203360)); post-merge `main` validation passed ([run 46725444388](https://github.com/gitarman94/Euryphos/actions/runs/46725444388)). The implementation branch was `feature/p1.6.4.2-renewal-approval-recovery`.

- The workstation Setup app has a separate durable `pki-renewals.json` journal under its private Setup directory. It stores operation IDs, typed identities, verified SSH target binding, public certificate metadata, candidate fingerprint, local approval intent and reconciliation outcome. Journal files are mode `0600`; directories are mode `0700`; writes use a synced temporary file and atomic rename. No private key or passphrase is journaled.
- Setup persists a fresh operation ID and exact SSH target binding before it asks the target to generate a renewal key/CSR. If the first SSH response is lost, the operator can reconnect to the same verified target and inspect the pending operation; the target returns the public CSR and prior-certificate metadata without generating a second key.
- The root-only helper provides `inspect-renewal` and `approve-renewal`. Inspection revalidates the active certificate, staged candidate, exact identity, current trust and any stored target receipt. It reports stale, invalid or mismatched state rather than authorizing continuation.
- The target stores a write-once root-only approval receipt bound to operation ID, typed identity, previous and candidate SHA-256 fingerprints, candidate serial/expiry, approval time and a deterministic domain-separated digest. It is public metadata only; pending private keys remain inaccessible to Setup and the Main Server process.
- Setup writes a durable local approval intent before sending the approval request to the target. If SSH is interrupted, later inspection reconciles the target receipt only when the local intent, operation, identity and exact candidate fingerprint match. An unexplained target receipt or a missing/mismatched receipt becomes `needs_inspection`; it is never silently replayed.
- Setup exposes a renewal review panel with saved-operation inspection and an explicit operator confirmation displaying the exact candidate fingerprint. This approval records intent/receipt only; it does not consume or activate the candidate.

**Not included:** certificate/key activation or swapping, service reload/restart, listener health verification, automatic rollback, revocation, CA rotation, automatic scheduling, pending-slot cleanup or expired-leaf recovery. No live deployment, active certificate, listener, SQLite schema or server configuration is changed. The next increment must design activation/rollback as a separate transaction, retaining the prior identity until a health-checked switch succeeds.

- The disposable Euryphos application-update/recovery drill remains a separate qualification task; it does not block certificate implementation. Keep multi-node mutation disabled until its prerequisites are implemented and qualified. No live deployment was modified.

### P1.6.4.3 — approval-bound Master leaf activation and rollback (implementation branch; CI passed; target validation pending)

Branch: feature/p1.6.4.3-approved-leaf-activation (not merged).

- Consumes the P1.6.4.2 target approval receipt and deterministic digest; activation requires a separate Setup confirmation of the exact candidate fingerprint.
- Prepares a complete Master HTTPS identity directory and retains the previous key/certificate/CSR directory. A Linux renameat2(RENAME_EXCHANGE) operation switches the key and certificate together; no per-file partial swap is permitted.
- Persists a root-only activation journal before mutation. The journal binds operation ID, typed identity, old and candidate fingerprints, and approval digest; state transitions are monotonic and reject changed bindings.
- The Setup workflow records activation intent before SSH mutation and reconciles the target receipt after an interrupted/lost response. The UI differentiates pending, active, rolled-back and unresolved rollback states.
- The Master service restart is guarded by a root-only systemd pre-start recovery command. An interrupted/unconfirmed switch is restored to the prior certificate before service start. Ambiguous fingerprints or an unresolved rollback block startup.
- Activation preflight requires opt-in HTTPS, an exact configured server-name SAN, a local health-checkable listener and valid trust/candidate material. The health check requires HTTP 200 and the exact approved TLS leaf fingerprint. Candidate failure triggers previous-identity restore, restart and previous-fingerprint health verification.
- Scope is only the Master browser HTTPS identity. Internal-service/NATS leaf activation is explicitly refused until dedicated runtime and health checks are implemented. No key is sent to Setup. Old identities remain retained; no automated cleanup is included.

**Automated coverage added:** successful activation and retained previous identity; automatic rollback after candidate health failure; boot recovery after an interrupted directory exchange; refusal to activate internal-service certificates; HTTPS environment/probe validation; Setup journal binding and target-state reconciliation.

**CI passed:** Go validation run #1942 completed successfully, including tests, vet, shell/approval-order checks, release packaging and provenance checks, Linux builds, Setup build, and Windows/macOS Setup cross-compilation (https://github.com/gitarman94/Euryphos/actions/runs/46749982394).

**Still required before production qualification:** isolated Debian 13/systemd integration with actual root/service accounts and filesystem permissions; interruption and failed-start exercises; operator verification that the existing HTTPS service configuration is enabled and the server-name SAN/listener satisfy activation preflight. CI passing does not substitute for those target checks. Do not deploy to a production Master until they are recorded.

**Follow-on:** separate NATS/internal-service activation work must implement runtime-specific reload/start, trust/mTLS handshake checks and rollback. Revocation, CA rotation/recovery, retained-identity cleanup, expired-certificate recovery and RHEL-family SELinux qualification remain separate increments.


### P1.6.4.3 — Master browser HTTPS activation (source implementation merged; target qualification open)

PR #14 is merged into main at 834360412bbf4a86c9624a783e359160693fc6fe. Final PR-head Go validation run #1946 passed: https://github.com/gitarman94/Euryphos/actions/runs/46750321893. The implementation includes the approval-bound activation journal, atomic Master identity directory exchange, retained previous identity, Setup confirmation, systemd pre-start recovery, exact-fingerprint HTTPS health check and compensating rollback.

**Outstanding qualification:** no isolated Debian 13/systemd target has been exercised from this chat. Before production use, run the disposable-host test procedure in PROJECT_HANDOFF.md, including ownership/mode inspection, normal activation, failed candidate health, interrupted directory exchange, interrupted post-exchange recovery and service-start blocking on ambiguous state. Keep P1.6.4.3 target qualification open until evidence is recorded. Do not deploy this feature to a production Master before that gate passes.

### P1.6.4.4 — NATS/internal-service runtime and certificate activation (in progress)

#### P1.6.4.4a — Role-specific PKI ownership (merged PR #15)

The first source increment is merged in [PR #15](https://github.com/gitarman94/Euryphos/pull/15) at `f269a350f1870840445729f3841b7b3f77561192`; final GitHub Actions validation passed ([run #2009](https://github.com/gitarman94/Euryphos/actions/runs/46755468235)). It provisions a dedicated non-login NATS account/group; assigns Master internal identity private keys to the euryphos group and NATS server/cluster-client private keys to the nats group; keeps NATS public CSR/certificate metadata readable to Maintenance without exposing its private key; and adds a root-only `euryphos-pki ensure-layout` operation to the approved installer transaction. It migrates only the known P1.6.3 root:euryphos 0750 directory state and legacy NATS 0640 files, with restart-safe retry for partially applied group/mode changes. Unknown ownership, symlinks and permission drift remain fail-closed. Maintenance distinguishes a deliberately isolated NATS key from a missing/unreadable key.

This PR does not install or start NATS. Isolated Debian 13 permission/migration qualification remains a pre-production gate. No NATS TLS listener, mTLS probe, subject authorization, or certificate activation is included yet.

#### P1.6.4.4b — Pinned NATS runtime and service packaging (implementation branch)

The implementation is in branch `feature/p1.6.4.4b-nats-runtime` and is being validated in PR review. It pins the upstream NATS Server v2.15.3 stable release (Apache-2.0) and installs the official Linux tarball for amd64 or arm64. The installer verifies the exact SHA-256 digest published in the upstream GitHub release API before extraction, checks the archive paths and required binary/license members, verifies the extracted binary reports the pinned version, and records version, digest, upstream URL and license under the root-owned component directory. Unsupported architectures fail closed. Official release: https://github.com/nats-io/nats-server/releases/tag/v2.15.3.

A dedicated non-login `nats` user/group is provisioned and checked for separation from the `euryphos` account. The release package and source-build package include `euryphos-nats.service`. The unit runs as `nats:nats`, is sandboxed with a read-only system and configuration/PKI paths, and may write only `/var/lib/nats`. Startup requires the NATS server leaf key/certificate and trusted-root bundle to exist. The installer installs the unit and runtime but deliberately does not enable or start NATS; no placeholder plaintext configuration is generated. Existing NATS service state is not activated or changed by this increment.

CI now checks both Linux release archives contain the NATS unit and checks the pinned release digests, service identity, required TLS files and systemd hardening contract. Full CI is pending for this branch. The installer/source changes have not yet been qualified on a disposable Debian 13 systemd target.

**Still not implemented:** protected Nats configuration generation; NATS TLS server/client settings and explicit trust roots; mTLS verification; NATS authentication and subject-level authorization; Master-to-NATS client connection; actual mTLS request/response health probes; role-specific activation, restart/reload, rollback and interrupted-operation recovery. Cluster route certificates remain inactive. Agent/device mTLS and enrollment remain out of scope until endpoint identity provisioning and agent transport exist.

1. Build the protected NATS configuration from validated deployment identity, SANs, listener and authorization settings. Never write a plaintext listener or unauthenticated account.
2. Implement separate Master-client and NATS-server TLS paths with exact SAN/EKU/trust validation and explicit mTLS peer verification.
3. Implement NATS authentication plus subject-level publish/subscribe authorization; a trusted certificate alone must not grant broker permissions.
4. Add independent activation transactions. Master-client rotation must prove a real mTLS connection and authorized request/response. NATS server-leaf rotation must use supported NATS reload/restart semantics and prove a fresh mTLS handshake and exact server identity. Retain the previous identity and roll back on failed health checks.
5. Keep cluster route activation inactive until cluster configuration/routing exists.

Acceptance requires isolated Debian 13 tests with actual service users, systemd and NATS process/configuration; success and failure mTLS probes; interrupted activation recovery; least-privilege file access; and full CI. No live NATS service or certificate is configured by this increment.


#### P1.6.4.4c — NATS client identity and least-privilege authorization contract (merged PR #17)

Merged in [PR #17](https://github.com/gitarman94/Euryphos/pull/17) at `904c96239a5579ae6f90531973bac6698adacf47`; final branch CI passed ([run #46757957956](https://github.com/gitarman94/Euryphos/actions/runs/46757957956)). The `internal/natsconfig` package defines a single-node, loopback-only NATS configuration. It maps the Master-to-NATS client certificate's SPIFFE URI SAN (`spiffe://euryphos/{deployment}/{node}/master`) to a NATS user through `verify_and_map: true`. The server uses its dedicated server leaf and the installed trust roots. The mapped user receives separate publish and subscribe permissions for exactly `euryphos.v1.health.probe`; no wildcard subjects, password/token, plaintext listener, cluster route or external listener are rendered.

The renderer requires prior validation of both role-specific leaf chains, key pairs, exact EKUs/SANs and trust roots. It requires the NATS server certificate to contain exactly the loopback IP SAN `127.0.0.1`. This contract does not yet connect the Master process or provide business messaging; the health-probe subject is reserved for a real mTLS/authorization probe. Do not widen ACLs until specific producers/consumers exist.

#### P1.6.4.4d — protected NATS configuration provisioning (merged PR #18)

Merged in [PR #18](https://github.com/gitarman94/Euryphos/pull/18), commit `1e580ba4f440cdca8abc7eefb6e947271c45152e`. The root-only `euryphos-pki configure-nats` helper validates the NATS server and Master client leaf chains, key pairs, EKUs, exact SANs and trust roots; requires the NATS server leaf to contain exactly the loopback IP SAN `127.0.0.1`; and validates the rendered configuration with pinned NATS Server v2.15.3 `-t -c` mode. It installs `/etc/euryphos/nats/nats.conf` as root:nats 0640 via same-directory temporary file, fsync and no-replace atomic rename. Identical config is idempotent; different existing config, unsafe ownership/mode, symlinks and validation failures are rejected. Setup exposes local-token-protected `POST /api/pki/configure-nats` over the verified SSH helper path.

This writes configuration only. It does not enable or start NATS and is not a certificate/config rotation transaction. CI passed in [run #46759151538](https://github.com/gitarman94/Euryphos/actions/runs/46759151538). Debian 13 target qualification remains outstanding.

#### P1.6.4.4e — Master NATS mTLS client and authorized probe (merged PR #19)

Merged in [PR #19](https://github.com/gitarman94/Euryphos/pull/19), commit `d2ef0f2ca298fd97477e713804056ccfe0e30b0a`. The Master-side `internal/natsclient` uses pinned `nats.go v1.48.0`, accepts only `tls://127.0.0.1:<port>`, validates the Master client identity against explicit trust roots and exact server name `127.0.0.1`, and performs a bounded random-nonce publish/subscribe round trip on only `euryphos.v1.health.probe`. The server reads the Master identity from the protected role-specific PKI store and connects only when `EURYPHOS_NATS_ENABLED=true` (also accepts `1` or `yes`); it is disabled by default. Invalid values or a failed identity/probe fail startup. The integration test runs pinned NATS Server 2.15.3 and proves permitted mTLS messaging, denied unauthorized publish/subscribe and rejection of clients without certificates. Final validation passed in [run #46760736986](https://github.com/gitarman94/Euryphos/actions/runs/46760736986).

#### P1.6.4.4f — explicit NATS service activation and interrupted-activation recovery (implementation branch)

Branch: `feature/p1.6.4.4f-nats-service-activation`.

Setup now has distinct configure, activate and recover operations. Activation requires the operator to confirm the exact 64-character SHA-256 fingerprint of the installed NATS server leaf. The root-only helper revalidates the server and Master client identities, trust roots, exact rendered configuration, pinned NATS binary, and installed systemd unit (including the pending-journal startup guard). It accepts only the prior `disabled/inactive` state, writes a root:nats 0640 durable pending journal using fsync and no-replace atomic rename, starts NATS, and waits for the real mTLS/authorized health probe. Only after the probe passes does it enable the unit. It verifies the final `enabled/active` state before removing the journal.

On failure it stops and disables NATS and removes the journal only when rollback succeeds. If rollback is incomplete, the journal is retained; the systemd unit's `ExecStartPre` guard prevents unattended start while that journal exists. Setup exposes an explicit recovery action which securely reads and validates the journal, restores disabled/stopped state, and removes the journal only after recovery succeeds. The Setup UI includes configure, fingerprint-confirmed activate, and recover controls. This phase does not modify /etc/euryphos/euryphos.env or set EURYPHOS_NATS_ENABLED; the long-running Master application client remains opt-in and disconnected by default until a separate enable/restart workflow is implemented. Installer behavior remains unchanged: it installs the unit but never enables or starts NATS.

Go tests/vet, build and cross-compile checks, packaging checks and the pinned NATS integration test passed on [run #46762469194](https://github.com/gitarman94/Euryphos/actions/runs/46762469194). The branch CI run is finishing its cleanup phase. Disposable Debian 13/systemd target qualification remains outstanding.

Not included: automatic activation, cluster routing, NATS business subjects/producers/consumers, certificate/config rotation and rollback, agent/device mTLS, secure enrollment, or production qualification. Next: finish review and merge this transaction, then perform isolated Debian 13/systemd qualification before considering broader runtime use.


### P1.6.5.1 — Mandatory HTTPS-only ingress and first-run TLS (implemented on main; qualification open)

**Implementation:** source changes from the former draft PR #51 have been transplanted into the current `main` branch. PR #51 was 239 commits behind and was not suitable for merging; its implementation is now carried by main, while current documentation was retained and updated separately.

**Committed behavior**
- One mandatory HTTPS application listener serves browser UI and administrator/device API routes. The plaintext compatibility API listener and standalone HTTP UI listener are removed from startup.
- Legacy `EURYPHOS_LISTEN`, `EURYPHOS_API_LISTEN` and `EURYPHOS_HTTPS_ENABLED` settings are removed during installer migration; an explicit legacy HTTPS-disabled value fails closed.
- The browser API uses the current HTTPS origin and no longer rewrites requests to port 80.
- The installer provisions the Master HTTPS identity before service startup, preserves complete customer-issued PKI material, fails closed on partial PKI state, rejects TCP port 80, and verifies API/browser health using CA-verified HTTPS.
- First-run fallback provisions a purpose-bound, create-once self-signed Master HTTPS leaf as an explicit trust pin; it cannot issue endpoint or internal-service certificates.
- Workstation Setup binds only to loopback and uses an ephemeral in-memory HTTPS certificate. Its private key is not persisted or reused for the remote Master.
- Setup health, first-admin bootstrap, existing-deployment inspection, Maintenance handoff redemption and PKI audit receipt calls use verified HTTPS over the authenticated SSH channel.
- Agent HTTP polling remains transitional and is separate from this browser/Setup ingress correction. Agent-to-NATS WSS/TLS messaging remains unimplemented.

**Validation**
- Latest main CI run: [47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868). Go tests, vet, shell syntax, distribution/package adapters, SELinux checks and upgrade approval-order checks passed. Linux release packaging, NATS integration, build and cross-build steps were still running at the time of this update.
- A prior intermediate commit failed because the PKI helper was committed after dependent files; the complete implementation is now present on main and the final-head run is the authoritative validation.
- Disposable Debian 13 clean-install, upgrade, first-admin bootstrap, certificate trust, restart, rollback and invalid/partial-PKI recovery qualification remains outstanding.

**Acceptance:** CI must complete successfully and the exact installer/runtime must pass the disposable Debian 13 qualification. Do not claim production readiness or close the broader transport milestone before those gates pass.

## Product boundaries

| Experience | Responsibility | Lifetime |
| --- | --- | --- |
| **Setup** | Install, reinstall/repair, expand, reconfigure and upgrade the Euryphos server deployment and its managed components. | Invoked on demand for a lifecycle operation; exits afterward. |
| **Main Server → Maintenance** | Ongoing server administration: accounts/recovery, certificates, service health/controls, database operations, backups, settings, audit and launching Setup. | Persistent part of the always-running Main Server. |
| **Main Console** | Endpoint/fleet inventory, groups, policies, jobs, status, performance and reporting. | Persistent part of the Main Server. |

Setup handles deployment operations; Maintenance handles ongoing server administration; Main Console handles fleet operations.

## Current implementation baseline

- **Server:** Go, SQLite, Debian 13 systemd installer; enrollment/approval, inventory, groups, typed jobs, audit, local accounts, Maintenance and deployment manifest.
- **Agent:** separate Go repository; current main uses HTTPS enrollment/heartbeat/inventory/job polling, local job journal, Linux/Windows inventory foundations and initial service control. **Approved target:** persistent outbound NATS over WSS/TLS on TCP 443, per-device mTLS identity/subjects, server-pushed commands/policies and NATS event/result traffic.
- **Setup:** workstation UI, verified SSH, clean Debian 13 install and single-node update/rollback workflow. Custom topology and multi-node mutation are disabled.
- **PKI:** protected CA/leaf storage, certificate inventory, device certificate issuance and server-side renewal staging. Agent renewal staging is in open PR #11; activation, revocation and interrupted-rotation recovery remain open.
- **NATS:** local broker, protected configuration and optional Master mTLS health probe are implemented. Agent connections, business subjects, remote brokers, cluster/gateway routing and durable delivery are not implemented; DEC-053 approves these as the target.
- **DEC-052 HTTPS source correction:** mandatory HTTPS-only browser/API/Setup ingress, no plaintext listener, first-run Master HTTPS identity provisioning and all five Setup HTTPS paths are committed to `main`. All Server CI checks passed in run 47198769868. Debian 13 clean-install/upgrade, certificate trust, restart and recovery qualification remain.
- **Deployment qualification:** Debian 13 clean install/upgrade/recovery, real server-Agent mTLS, RHEL-family host tests, signed release consumption, Windows service lifecycle, macOS support and measured fleet capacity remain incomplete.

Use the Project Handoff for source paths, detailed contracts and CI evidence.

## P0 — Define and lock the lifecycle/security contracts

These are prerequisites for implementation because they define safe boundaries across the installer, server, UI and operating system.

### P0.1 Deployment manifest and lifecycle state

**Implemented foundations:** a version-1 Master-held manifest is created/preserved by the Debian installer; protected host configuration keeps connection secrets outside the manifest/application settings; the schema-v4 workstation journal durably records Basic initial-install operations and non-executable existing-deployment review snapshots, plus a separate approval-bound operation-record foundation (including manifest, plan, release-evidence and recovery-copy bindings); and Setup can inspect the manifest, capture live read-only facts and render digest-bound preview plans without changing the live server.

**Still required:**
- Extend the manifest and schema-compatibility contract as additional roles, endpoints, trust roots and component versions become supported.
- Define durable existing-deployment lifecycle records that include the exact approved operation, initiating principal, manifest/live-state fingerprint, selected artifact, approval, verified backup reference, per-step outcomes, errors and rollback/resume state.
- Make every future remote step idempotent or explicitly detect whether it already ran; uncertain remote outcomes must require fresh inspection.
- Define and test application/database schema compatibility rules and supported upgrade/repair version transitions.

Acceptance: Setup can inspect and render a read-only deployment plan from the Master manifest without changing the live deployment; an approved operation is not enabled until its durable state, backup and rollback contracts pass their own tests.

### P0.2 Privilege and trust boundaries

**Implemented foundations:** Setup serves its browser UI only on workstation loopback, protects local API calls with a per-session token, uses first-use SSH host-key verification and a fixed set of remote operations, and does not expose an arbitrary shell/SQL command field. The Main Server runs as the unprivileged `euryphos` service account; host recovery/restore actions run through the root installer.

**Still required:**
- Define the complete process/privilege diagram and the narrow allowlist for each privileged host operation.
- Add a constrained host-level helper for operations that cannot be safely delegated to the application account; the browser-facing Setup and Main Server processes must not run as root.
- Define authorization for local console, SSH tunnel, Maintenance-launched Setup and break-glass operations.
- Threat-model CSRF, session theft, local privilege escalation, malicious upload paths, symlinks, file replacement, command injection, replay and workstation journal disclosure.
- Complete security review of privilege escalation and every privileged operation's authorization and audit requirements.

## P1 — Separate Setup, Maintenance and fleet management

### P1.2 Additional topology and deployment-profile support
- Current executable profile: one Master with embedded SQLite and optional local NATS. Dedicated remote SQL/NATS placement is not yet supported; do not advertise it as selectable in Setup.
- Keep Custom and all unimplemented component-placement choices disabled. Enable a choice only after its installer, runtime integration, certificate/trust handling, health checks, update path and rollback behavior are implemented and tested together.
- With local NATS runtime already implemented, add dedicated remote broker placement and a supported external database backend only after their identities, trust, installers, health checks and recovery paths exist.
- Complete multi-node validation for DNS, package-repository and inter-node connectivity, resource capacity, certificate trust and component/version compatibility before any host is mutated.
- Do not silently SSH to remote hosts, copy their private keys or provision them without a separately approved remote-host workflow.
- Acceptance: every selectable deployment profile and component placement has an end-to-end installation, verification and rollback test; unsupported combinations remain disabled or are rejected before mutation.

### P1.4 Main Server → Maintenance (implemented for the current Master + SQLite profile; dependency-gated scope remains)

Implemented in the current increment:
- Persistent Maintenance navigation and a Maintenance landing page are served by the always-running Main Server, separate from fleet navigation.
- Account administration is in Maintenance → Accounts: list/create accounts, set administrator or enrollment-only role, enable/disable accounts and reset another user's password. A signed-in administrator can also change their own password from Maintenance using the current password.
- The primary administrator cannot be disabled or demoted. Active administrator-count checks protect the last active administrator.
- Role changes, password resets, self-service password changes and disablement revoke the target user's active browser sessions. Account create/role/enable/disable/reset/change operations are written to the audit log; rejected current-password attempts are also recorded.
- The authenticated host break-glass password reset is complete: `scripts/install.sh reset-password` securely prompts for a new primary-admin password, updates the verifier in SQLite, revokes sessions and audits the operation without restarting the service or deleting customer data. Login displays the recovery command; another active administrator can reset other users. No unauthenticated web reset endpoint is exposed.
- Database Maintenance exposes SQLite connectivity/storage/WAL status and core row counts; quick/full integrity checks plus foreign-key validation; `PRAGMA optimize` and passive WAL checkpoint; and manual consistent backups created via SQLite `VACUUM INTO`. Backups are private, read-only verified (quick_check, foreign_key_check, expected schema and active administrator), SHA-256 hashed, audited and downloadable.
- Restore is executed by the root installer while the service is stopped, not by the live server process. The operator must type an explicit confirmation; the selected backup and current database are checked; a verified pre-restore snapshot is retained; the replaced database is verified; the installer restarts and health-checks a previously active service and restores the pre-restore snapshot on a failed health probe.
- Maintenance → Settings marks only runtime-connected controls as editable: `devices.online_grace_seconds` and `jobs.stale_after_seconds`. Changes validate, persist and apply immediately; environment-variable overrides take precedence and appear read-only. Other persisted defaults (retention, scheduled database maintenance, agent check-in interval, default job timeout/retry) remain labeled planned/read-only until their runtime consumers are implemented. Maintenance → Deployment displays the Master-held manifest and node/component data read-only; existing-deployment actions are not presented as available.
- Maintenance and Fleet audit pages now use separate, validated `scope=maintenance|fleet` filters. The unscoped audit API remains available for combined review.

Remaining (dependency-gated or separately sequenced):
- Complete certificate lifecycle operations: approval-bound leaf renewal/replacement/rotation with rollback, revocation semantics, CA root/intermediate recovery, rotation and proactive notification delivery; aggregate 30/90-day expiry/trust counts are implemented in merged PR #11; public root/intermediate metadata inventory is implemented in merged PR #10; the first read-only leaf-certificate inventory is in PR #9.
- Add start/stop/restart/reload controls only after a constrained host-level helper, explicit service allowlist, authorization model and rollback/audit contract exist. The current Main Server and SQLite health can be observed through the Maintenance page/API; no privileged systemd controls are exposed.
- Maintenance-to-Setup handoff is implemented: Maintenance issues a short-lived single-use code, Setup redeems it over the already verified SSH connection, and both issuance and redemption are audited. The workstation operator still starts Setup locally. Do not add browser-to-local arbitrary process execution or reusable credentials.
- Scheduled background database maintenance, automatic retention, offload/archive and restore-drill automation remain in P4; the current Maintenance tools are operator-triggered and SQLite-specific.
- Preserve the host root/installer `reset-password` route as the browser-independent break-glass path. An unauthenticated login reset remains intentionally absent until a verified external recovery provider/channel is configured.
- Continue authorization checks on every endpoint, CSRF protection for browser mutations, safe last-administrator/primary-account invariants, and tamper-evident/off-host audit protection as a separate security requirement.

Acceptance:
- Account administration and password changes/resets are only exposed through authorized Maintenance routes; protected administrator invariants, session revocation, audit and CSRF checks have tests.
- The root installer reset works against an installed active primary account without stopping the service or discarding customer data; the recovery instructions appear on the login page.
- SQLite health/integrity/foreign-key checks, optimize/checkpoint, consistent backup creation/list/download and root-only stopped-service restore are authenticated or host-authorized as appropriate, audited and tested. Restore retains a verified rollback snapshot and health-checks reactivation.
- Live device-presence and stale-job thresholds are editable, audited, immediately applied and covered by tests; environment overrides are read-only. Planned persisted defaults are identified as not runtime-connected. Read-only deployment manifest inspection and filtered Maintenance audit are available to administrators.
- PKI/TLS, privileged systemd operations and existing-deployment Setup launch remain disabled until their dependent runtimes and safety/rollback controls pass their own acceptance tests.

### P1.5 Manifest-driven reconfiguration and remote update orchestration

- Keep the deployment manifest on the Master as the sole source of truth; do not require operators to maintain or carry a local cluster layout file.
- **Implemented read-only discovery:** the workstation Setup UI can connect to an existing Debian 13 target over the verified SSH channel and read `/var/lib/euryphos/deployment/manifest.json` without a Master HTTPS dependency. It rejects symlinked directories/files, non-`euryphos` ownership, non-0600 permissions, empty/oversized files, unsupported schema versions, duplicate node identities and a missing Master node. The UI shows a read-only deployment/node/component summary and exposes no mutation action.
- **Workstation operation journal, signed-release verification and approval workflow implemented:** `cmd/euryphos-setup/journal.go` uses schema v4 and migrates v1/v2/v3. It persists initial-install progress, distinct read-only `existing_review` records, and separate `existing_operation` records; keeps at most 40 records and evicts older reviews before completed installs. A review stores target/host-key identity, manifest/plan/live-state fingerprints, readiness, impact, timestamps, bounded steps and verified same-host/off-host backup filename/size/SHA-256 evidence. `cmd/euryphos-setup/release_verifier.go` resolves the exact semver Git tag to a commit, downloads the architecture-matched Linux archive and `SHA256SUMS` from the canonical GitHub release API into bounded private temporary files, re-hashes both, requires the selected archive's unique SHA-256 entry to match, then separately runs `gh attestation verify` on the archive and checksum manifest. The verifier requires GitHub CLI >=2.63.0 with strict signer-workflow/source-ref/source-digest/self-hosted-runner flags; it validates the canonical repository and ID, exact tag/ref/commit, certificate issuer/owner/repository/SAN, verified timestamp, SLSA predicate/build type, external workflow metadata, hosted-runner/repository ID, `runDetails.builder.id`, resolved source dependency and exact subject filename/SHA-256. It deletes temporary download files after verification and stores only hashes/metadata. `cmd/euryphos-setup/existing_operation_http.go` and protected loopback/local-token routes create an approval-pending record only from the exact saved review ID/digest and the active verified SSH target; before creation Setup re-reads the Master manifest and live release/SQLite identity and requires fresh integrity and storage-headroom checks. The distinct operation binds target, host key, manifest/live fingerprints, same-host/off-host backup fingerprints, selected release evidence, impact and initiating SSH account. The UI shows the full evidence and requires the exact typed phrase from that same SSH account within 15 minutes. Approval records only approval and does not itself mutate the remote target. A separate guarded activation operation now re-verifies the actual recovery files, staged archive, prepared payload, published release and signed provenance immediately before mutation; requires a second exact typed activation phrase; journals the one-shot transaction; and attempts compensating rollback. Interrupted outcomes require fresh read-only inspection and explicit typed journal-only reconciliation of a fully verified candidate-active, candidate-inactive or previous-release-restored state. Mixed/unknown states remain blocked; automatic replay is never performed.
- **Manifest-derived review plans implemented:** `cmd/euryphos-setup/existing_plan.go` builds SHA-256-bound, read-only Master upgrade/repair reviews from a fresh SSH manifest read. It summarizes nodes, roles, platforms and components; recognizes only the single-node embedded-SQLite profile; blocks unsupported profiles, additional nodes, roles, components, platforms and database placements; warns when the SSH target differs from the Master identity; and lists expected impact and required backup, artifact, compatibility, approval, verification and rollback checks.
- **Live preflight implemented for existing Basic-profile targets:** `cmd/euryphos-setup/live_inspection.go` performs a bounded, 60-second, read-only SSH inspection of systemd state, active release VERSION and executable SHA-256, running process executable, free/total storage on `/var/lib/euryphos` and `/opt/euryphos`, the local Master health endpoint and SQLite quick_check/foreign_key_check only when the validated manifest declares embedded SQLite. The measured SQLite size includes its WAL file; required recovery headroom is at least 10% or 64 MiB. Unsupported/external database profiles do not run SQLite probes. The plan digest binds all returned live facts; failed/unknown critical checks are surfaced and block readiness rather than being treated as passes. The preview does not select/verify a target release, approve, execute, resume or roll back a change.
- **Protected same-host SQLite recovery snapshot implemented:** `cmd/euryphos-setup/existing_backup.go` and `existing_backup_http.go` expose a separate local-token-protected action for a fresh, journaled review of the supported single-node embedded-SQLite profile. Before remote work, Setup rechecks the verified SSH host-key fingerprint, Master manifest fingerprint, installed release/binary identity, SQLite integrity and data-filesystem headroom. The fixed remote script uses `sqlite3 -readonly ... .backup` so the live service is not stopped and the active database is not modified; it checks the real database/WAL size and backup filesystem headroom, refuses symlinks/unsafe paths and never overwrites an existing deterministic backup. The resulting file is root:euryphos mode 0640: the unprivileged Main Server service can read it for the existing authenticated Maintenance → Database backup download flow, but cannot modify the backup contents. It is verified for quick_check, foreign_key_check, required Euryphos schema tables, at least one active administrator and exactly one active primary administrator. The restore path accepts the same mode-0640 file format and tests the positive restore path, pre-restore snapshot and audit outcome. A malformed backup is rejected before a rollback file is made or live database rows are changed. Setup records file name/size/SHA-256 and bounded step state in the workstation journal. A timed-out/interrupted result is marked unknown and the deterministic file must be re-verified before reuse. The operator can download the snapshot through Maintenance → Database, move it to separate storage and select that file in Setup. The host restore success path is also tested with a mode-0640 snapshot: `cmd/euryphos-server/main_test.go` verifies it is accepted, a pre-restore snapshot is preserved and verified, restored data invariants hold and the restore audit event is written. Restore failure tests now cover malformed input rejected before database mutation, WAL symlink rejection before SQLite opens the live database, and compensating rollback after an injected post-activation audit-write failure; the original database rows are verified after rollback. Manual retention cleanup is implemented: only ordinary server-created mode-0600 backups owned by the running service account and older than 90 days are candidates. Deletion re-verifies the SQLite file, requires an off-host-copy operator attestation and exact typed confirmation, preserves the newest verified server backup, and refuses to leave fewer than two verified server backups. Setup-created mode-0640 snapshots and all pre-restore rollback snapshots are excluded. The action is audited and runs only when an administrator explicitly requests it; there is no automatic purge. `cmd/euryphos-setup/existing_backup_offhost.go` streams the selected file through the workstation app, compares its exact filename, size and SHA-256 with the journaled snapshot, and discards the bytes. It records the successful file fingerprint and a non-secret destination label. This verifies the selected file's bytes; the destination label is operator-provided and Setup cannot independently inspect the physical storage location.
- **Tagged Linux release packaging, SLSA provenance attestation and installer enforcement implemented; not yet exercised by a real release tag:** `scripts/package-release.sh` builds the installer's exact `euryphos-linux-amd64.tar.gz` and `euryphos-linux-arm64.tar.gz` assets from tagged source, embeds the exact tag in each `VERSION`, validates archive contents, emits `SHA256SUMS` and only publishes the complete local output directory after both archives validate. `.github/workflows/release.yml` runs tests/vet, packages both architectures, generates signed SLSA provenance attestations for both archives and `SHA256SUMS` with `actions/attest@v4.2.2` pinned to commit `1e69f48acb82d1966a394da916b4c1698aa569d6`, and creates the corresponding GitHub Release assets. `.github/workflows/go.yml` tests the packaging, checks required attestation workflow permissions/action pin, and verifies the installer runs two attestation checks before extraction. `scripts/install.sh` installs GitHub CLI from its official signed APT repository after validating the published keyring SHA-256, then runs `gh attestation verify` on the archive and `SHA256SUMS`, requiring the Euryphos release workflow, SLSA provenance predicate, Actions OIDC issuer, hosted runner identity and exact `refs/tags/$VERSION`. Any failure blocks extraction. Normal CI passed for the attestation workflow commit `1d1d54a74aea4ac28386d6ba5de93846ed91b7b1` (run [46500684054](https://github.com/gitarman94/Euryphos/actions/runs/46500684054)). Installer enforcement, including checks for both attestation subjects before archive extraction, passed full CI at commit `a8261b8bb6f9c9affe95c3f4112759c19bf826f9` (run [46502973667](https://github.com/gitarman94/Euryphos/actions/runs/46502973667)); this also passed tests, vet, shell validation, release packaging, server/Setup builds and Windows/macOS cross-compilation. No production version tag has been created and no real release attestation/installer verification has yet been exercised, so a production target version cannot yet be selected.

- **Remaining P1.5 delivery sequence:**
  1. **Disposable Euryphos product-update qualification.** Run the supported single-node application update on a disposable Debian 13 systemd/SQLite host. This tests Euryphos binaries, service configuration and SQLite compatibility only; it must not run `apt upgrade`, change Debian packages or upgrade the host OS. Inject failures at service stop/start, current-link switch, unit replacement/daemon-reload, API/UI health, SQLite integrity/restore, SSH loss, Setup termination and disk-full. Verify the original active/inactive and enabled/disabled state, exact data restore and off-host recovery copy. CI contract tests do not replace this product-update drill.
  2. **Published application artifact check (later release task, not a coding gate).** The GitHub release workflow packages versioned Euryphos Linux binaries, `SHA256SUMS` and provenance attestations. No public Euryphos version has been published yet; once a normal product build is ready to publish, exercise that workflow and confirm the installer consumes the published Euryphos artifacts. This is not an OS update and does not block continued feature development.
  3. **P1.6 certificate and service trust.** Continue from the purpose-bound validation foundation into protected CA/key storage, CSR/import, HTTPS for the Master UI/API and verified internal service trust. Keep TLS/mTLS-dependent options disabled until runtime validation and rollback are implemented.
  4. **P1.5.5 multi-node lifecycle.** Multi-node installation, node add/remove, distributed upgrade, Custom topology and multi-Master remain disabled. Resume only after P1.6 service identity/internal mTLS and trust, messaging, external database support, component installers, remote authorization, dependency ordering, health checks and rollback contracts are implemented and qualified together.

- Reinstall/repair, node add/remove, topology changes and coordinated component upgrades remain unavailable. Keep Custom/multi-node, dedicated remote NATS placement or clustering, and external SQL backend choices disabled until their runtimes, trust configuration, installers, health checks and recovery paths exist.
- The orchestration engine must order dependencies, verify every supported node before mutation, enforce concurrency limits, stop on unsafe partial state, and resume/rollback only where component contracts explicitly permit it.
- Continue to separate operator authentication from host authorization. Current workstation app uses SSH password, key or agent; AD-style usernames work only when the target SSH/PAM authentication accepts them. GSSAPI/Kerberos and Entra/Azure-specific SSH auth remain future adapters.
- Support Linux remoting through OpenSSH with host-key verification and host-local privilege elevation. Add Windows remoting only through a separately designed and tested WinRM/PowerShell path.
- Keep private credentials in workstation agents, OS credential stores or a dedicated secret provider. Never store passwords/private keys in the Master manifest.
- Acceptance: from an admin workstation with no local cluster file or Master HTTPS dependency, an authenticated operator can retrieve the Master manifest over SSH, preview target/impact, approve once, execute supported component updates, and inspect per-node results. Unsupported roles/topologies fail before any target is changed. The initial-install journal must remain private, bounded, durable across process restarts and free of reusable credentials; interrupted operations must be inspected before any recovery action.

## P2 — Certificate and service trust infrastructure

The P1.6 implementation sequence advances this platform-independent PKI/TLS workstream. Certificate purposes and validation rules must not depend on Debian paths, APT packages or a particular service manager.

### P1.6.1 Purpose-bound X.509 identity validation (implemented foundation)

- `cmd/euryphos-server/certificate_identity.go` defines distinct purposes for browser HTTPS, internal service server identity, internal service client identity and endpoint/device identity. Telemetry encryption is explicitly not treated as a TLS identity.
- Validation requires a certificate/private-key pair and an explicit trusted CA bundle. It verifies the chain at a supplied validation time, checks validity dates, rejects CA certificates as leaf identities, requires exactly the purpose-specific EKU, requires an exact DNS/IP SAN for server identities or exact URI SAN for service/device identities, and rejects weak or unsupported private-key algorithms (RSA below 3072 bits and ECDSA below 256 bits).
- PEM input and chain sizes are bounded; malformed blocks, non-CA trust roots/intermediates, mismatched keys, untrusted chains, ambiguous EKU and telemetry-encryption-as-TLS use are rejected.
- Regression tests cover valid browser/service/device identities, wrong EKU/SAN, untrusted roots, expired certificates, mismatched keys, malformed trust bundles, trailing PEM data and weak keys.
- This increment is validation groundwork only: no CA or leaf certificate is generated, no private key is persisted, no certificate is uploaded, no listener is switched to HTTPS, and no mTLS path is enabled yet.

### P1.6.2 CA custody and protected key storage — initial implementation merged; qualification open

**Selected trust model**

- Customer-provided PKI is the preferred enterprise path. Euryphos generates each service key on its destination host, exports only the CSR, imports the customer-signed leaf and issuer chain, and never receives or stores the customer CA private key.
- The Euryphos-managed private CA uses a two-tier hierarchy: an offline root CA and a distinct online issuing intermediate. The root private key is created and retained on an administrator-controlled offline workstation or HSM-backed trust authority. Only its public certificate is installed on Euryphos hosts. Setup temporarily uses the protected root key to sign an intermediate CSR; the root key is not copied to the Master and is not stored in the Setup journal, manifest, database, environment file, application release or ordinary backup.
- The intermediate private key is generated on the Master and stored root-owned, mode 0600. Only a fixed-purpose root helper invoked by the verified-SSH Setup workflow may use it to sign approved CSRs. The unprivileged `euryphos` server process must never read the root or intermediate signing key.
- Each service leaf private key is generated on the host where that service runs. The leaf key is root-owned and readable by only that service account/group; the service can read but cannot replace or rotate its own key. A service private key is never copied to another host.

**Linux path and permission contract**

- CA/intermediate signing material: `/etc/euryphos/pki/private/`, directory `root:root 0700`, private key `root:root 0600`.
- Public trust chain: `/etc/euryphos/pki/trust/ca-chain.pem`, directory `root:euryphos 0750`, chain file `root:euryphos 0640`.
- Master leaf identity: `/etc/euryphos/pki/services/master/tls.key` and `tls.crt`; directory `root:euryphos 0750`, key `root:euryphos 0640`, certificate `root:euryphos 0640`. The Master daemon receives read access only; it does not own or write these files.
- Future service identities use distinct directories and service-specific groups. Do not grant the common `euryphos` group read access to keys for unrelated services.
- Paths are fixed by the host helper, not supplied as arbitrary API or UI paths. Every path component is checked for symlinks and unexpected ownership/type before use. Creation uses restrictive umask, exclusive temporary files, fsync and atomic rename. SELinux labels are handled by the later cross-distribution adapter; disabling SELinux is never an acceptable workaround.

**Cryptographic profile and lifecycle defaults**

- Default generated service keys use ECDSA P-256 with SHA-256 signatures. Customer-supplied RSA keys must be at least 3072 bits; supported alternatives must pass the common validator and compatibility tests.
- Default validity targets: offline root 10 years, issuing intermediate 3 years and internal-service leaf 90 days. Endpoint device certificates have a separate 365-day default lifetime and 90-day configurable renewal window (DEC-003). These defaults do not imply completed automatic activation; proof-of-possession, overlap, cutover, revocation and recovery remain separate work.
- Every CA and leaf has a stable fingerprint, serial number, issuer fingerprint, purpose, exact SAN/EKU, validity period and lifecycle status. These public metadata may be recorded; private keys and passphrases never enter SQLite.
- Replacement must be staged as new material and validated against the active trust chain and exact identity. P1.6.4.1 starts that staging foundation in root-only pending slots; it deliberately does not install or activate the candidate. A later lifecycle increment must perform an approval-bound switch, retain the prior key/certificate for rollback, and complete listener health checks before retiring the prior identity.
- Use the Go library `filippo.io/age` v1.2.1 for encrypted offline-root exports. Its tagged `go.mod` declares Go 1.19 compatibility and its license is BSD-3-Clause. Use the standard age v1 passphrase format via `ScryptRecipient` and `ScryptIdentity`, explicitly set the generation work factor to 18 and cap decryption at 22, and bound encrypted input size. Pin the dependency and test interoperability with the age CLI. The upstream v1.3.2 line requires Go 1.25, so the DEC-088 toolchain upgrade is now required for PQC support; retest age CLI interoperability after the upgrade. References: [age v1.2.1](https://github.com/FiloSottile/age/tree/v1.2.1), [go.mod](https://github.com/FiloSottile/age/blob/v1.2.1/go.mod), [license](https://github.com/FiloSottile/age/blob/v1.2.1/LICENSE), [Go API](https://pkg.go.dev/filippo.io/age@v1.2.1).
- The offline root backup is operator/customer-controlled and separate from the Euryphos database backup. The online intermediate-key backup is also separately protected; neither is silently bundled into ordinary application or SQLite backups. Root loss, intermediate compromise, CA replacement and dependent-leaf reissuance require explicit recovery procedures.

**Implementation boundary**

The initial P1.6.2 implementation is merged in PR #6. P1.6.3 Setup CSR, customer-PKI import and internal-CA issuance workflows are merged in PR #7. Remaining CA/key-storage interoperability, backup/recovery, failure-injection and real-target permission/SELinux work is qualification work within these increments. Browser HTTPS runtime is merged in PR #8; the read-only Maintenance leaf-certificate inventory is merged in PR #9 at `3760a3581850b547c23745d8e8ef72bffdedaf82`; CA root/intermediate metadata inventory is merged in PR #10 at `11fb03fba2191c505d58b2f2427e63f33c9eda82`; the aggregate expiry/trust summary is in progress as the next Maintenance UI increment. Agent mTLS production qualification, remote NATS placement/trust, CA lifecycle, issuance/renewal/rotation/revocation and privileged Maintenance controls remain open. The current Agent/Setup HTTP API remains unchanged. No live deployment has been reconfigured by these implementation slices.

**Acceptance**

- The Master process cannot read CA signing keys and cannot write certificate directories.
- Root/intermediate/service keys are distinct; each service's key remains on its destination host.
- Customer PKI import never asks for or persists the customer's CA private key.
- Root and intermediate compromise/rotation paths are documented and tested before enabling signing.
- Symlink, path traversal, owner/mode, malformed PEM, key mismatch, invalid identity, expiry and interrupted/low-disk writes fail closed without replacing the active material.
- Logs and workstation journals contain only operation IDs, fingerprints, serials, role/identity and outcomes—not private-key bytes, passphrases or raw secret files.

### P1.6.3 Setup certificate workflows

**Merged implementation:** PR #7 is merged into `main` at `1d841a039eb7173ea0c090bd804a0f207d32ca6e`, on top of P1.6.2 PR #6.

- **Customer-PKI Master browser HTTPS:** the Master generates and retains its private key and CSR. Setup imports a customer-signed leaf/issuer chain and optional public trust bundle; the target validates exact purpose/SAN/EKU, chain/trust, validity and key match before storing inactive material.
- **Euryphos-managed two-tier CA:** local Setup generates the offline P-256 root and age/scrypt-encrypted private-key export. The root key is backed up offline with its passphrase stored separately. Setup creates/retrieves the online intermediate CSR on the Master, signs it locally with the offline root, and sends only the public intermediate/root chain back to the Master. The intermediate private key remains root-only.
- **Master browser leaf:** Setup invokes the fixed helper to issue a 90-day leaf from the target-held CSR and stored key. The leaf plus intermediate chain is validated and stored inactive. Repeated issuance returns the matching stored certificate rather than generating a new serial.
- **Additional internal identities:** separate CSR/key/certificate slots are implemented for `master/internal_service_client` (Master-to-NATS client), `nats/internal_service_server` (NATS listener), and `nats/internal_service_client` (future NATS cluster client). Identities are bound to deployment ID and node ID through the typed identity and URI SAN. Server identities require DNS/IP SANs and serverAuth EKU; clients reject endpoint SANs and use clientAuth EKU.
- **Customer PKI and internal CA for service identities:** local-token-protected Setup routes create/retrieve each CSR, issue through the installed intermediate, or import a customer-signed leaf chain plus public trust bundle. The target generates and retains private keys; no customer CA private key is requested or transferred. CSR retrieval, issuance and identical imports are retry-safe.
- **Storage isolation / current state:** internal service keys use separate fixed directories under `/etc/euryphos/pki/services`. Master private keys are restricted to the `euryphos` service group; NATS server and cluster-client private keys are restricted to the dedicated `nats` service group. The P1.6.4.4a installer/helper work implements these role boundaries; public trust and certificate metadata remain readable by the services that require them.
- **No silent replacement:** partial or mismatched key/CSR state is rejected. Existing different trust roots, service keys or leaf certificates are not overwritten. Certificate/key rotation with overlap, rollback and revocation is a separate lifecycle operation and is not implemented here.
- **Boundaries:** the offline root private key never reaches the Master, and the unprivileged Master service cannot read the online intermediate key. P1.6.3 itself stored internal-service certificates inactive and did not activate NATS; later P1.6.4.4b/c increments added the optional local NATS runtime, controlled activation/recovery and Master mTLS health probe. This P1.6.3 increment did not change the SQLite schema or automatically restart/reconfigure a live deployment.

The multi-role code and regression tests passed the full GitHub Actions validation job at code head `3a9772cc63d31651ca7edeca0ce3fdbff0eaf1d0` ([run 46658245541](https://github.com/gitarman94/Euryphos/actions/runs/46658245541), [run 46658235197](https://github.com/gitarman94/Euryphos/actions/runs/46658235197)). The merged documentation head also passed ([run 46658593237](https://github.com/gitarman94/Euryphos/actions/runs/46658593237), [run 46658575847](https://github.com/gitarman94/Euryphos/actions/runs/46658575847)). The merged main commit `1d841a0` passed full post-merge CI ([run 46662634102](https://github.com/gitarman94/Euryphos/actions/runs/46662634102)); the following documentation/status sync commit also passed ([run 46663102427](https://github.com/gitarman94/Euryphos/actions/runs/46663102427)). Both code and documentation workflows passed the complete validation job, including tests, vet, shell checks, Linux release packaging, installer/provenance checks, server/helper builds and Setup Linux/Windows/macOS builds. Tests cover separate service identity slots, target-key-bound CSR storage, idempotent issuance/import, identity substitution rejection, customer trust replacement refusal and no trust side effect after a rejected certificate replacement.

**Still open within P1.6.3:** approved certificate/key replacement and rotation with rollback; offline-root/intermediate backup and recovery drills; low-disk/fsync/rename failure injection; and actual target ownership/mode/SELinux qualification. Dedicated NATS service identity and role-specific PKI ownership merged in P1.6.4.4a; host qualification remains open.
 
### P1.6.4 Runtime trust enforcement — merged baseline

PR #8 added an opt-in browser HTTPS listener with protected certificate/key/trust validation and same-origin browser API routing. The main branch retained a separate plaintext compatibility API listener; this is the DEC-052 gap addressed by P1.6.5.1 / PR #51.

The dedicated Agent mTLS listener is also merged but remains disabled by default. Server HTTPS, device mTLS and routine certificate rotation have separate activation and qualification requirements.

**Historical main-branch configuration:** `EURYPHOS_HTTPS_ENABLED`, `EURYPHOS_HTTPS_SERVER_NAME` and `EURYPHOS_HTTPS_LISTEN`. Do not use the opt-in design for new deployments; PR #51 removes the opt-in and plaintext listener.

## P1.7 — Cross-distribution Linux server deployment

The server application and SQLite runtime remain shared Go components. Distribution differences belong in the host-deployment adapter, not duplicated server implementations.

### Completed slices

- **P1.7.1 — Distribution identification and fail-closed support gate:** merged in PR #38 (`44276436f1d4cd06abc1219e007395e434e0eab8`). Added read-only `/etc/os-release` classification, rejected unknown and unsupported distributions before mutation, and established Debian 13 as the first installable target.
- **P1.7.2.1 — DNF dependency and baseline SELinux adapter:** merged in PR #39 (`09aaa9fb42c2d3abf104f1490a3ca69491f1c7f7`). Added DNF prerequisite operations, GitHub CLI RPM repo key verification, RHEL/Rocky/AlmaLinux 9/10 installer and Setup preflight paths, early SELinux mode checks, persistent baseline file contexts, and distribution-aware manifest metadata. PR-head validation run #46784143875 passed; post-merge main run #46784362253 and documentation run #46784487520 passed.
- **P1.7.2.2 — Euryphos application RPM release artifacts and verified staging:** merged in PR #40 at `82cd62cc27980a4aef7124641967380b7363b8ab`. Adds scriptless x86_64/aarch64 RPM transport payloads to tagged release packaging, checksums and pinned SLSA provenance; the DNF installer verifies provenance, checksum, RPM metadata, file inventory, modes and SHA-256 digests before non-installing extraction into inactive staging. It never installs the RPM into the host database or executes package scriptlets. PR-head runs #46792450629 and #46792443606 passed, including both-architecture byte-for-byte round trips.
- **P1.7.2.3 — SELinux process confinement:** merged in [PR #41](https://github.com/gitarman94/Euryphos/pull/41), squash commit `aec915d8aab0dd7e306759b69f95289aad05645d`. Adds separate server, root PKI-helper and NATS process domains; dedicated labels for binaries, SQLite/application state, NATS state/configuration, role-separated PKI material, activation journals and Euryphos systemd units/symlinks; constrained systemd control and local health-probe network rules; and a fail-closed policy lifecycle that does not change SELinux mode or overwrite administrator-defined port mappings. The module compiles against AlmaLinux 9 targeted policy and is packaged in the Linux tar/RPM payloads. PR-head workflows #46868929931 and #46868917718 passed; post-merge `main` run #46869393001 passed. Real-host AVC and install/upgrade/recovery qualification remains P1.7.2.4.
 
### Next small increments

P1.7.2.3 is merged in PR #41 (squash commit `aec915d8aab0dd7e306759b69f95289aad05645d`). Its exact-head workflows #46868929931 and #46868917718 and post-merge main workflow #46869393001 passed. The module compiles against the AlmaLinux 9 targeted policy and is included in both Linux archive and RPM payloads. This is code/CI validation only; no live host has been qualified.

P1.7.2.4 is split by one outcome per gate. Do not combine these into one qualification milestone:

**Release and RPM path**
- **P1.7.2.4a.1 — Tagged-release provenance gate: completed.** PR #42 merged at `c56d06572ba34c2d9bdaab84e12067a6ded24a83`. The release workflow verifies SLSA provenance for both architecture tar archives, both RPM assets and `SHA256SUMS` before publication. PR validation runs #46873007453 and #46872981409 passed. Post-merge `main` validation run #46873868708 was in progress at the time of this update; verify its final result before treating main validation as complete.
- **P1.7.2.4a.2 — Publish and verify one approved release candidate:** create one explicitly approved semantic-version tag; confirm the release contains the expected amd64/arm64 tar and RPM assets plus `SHA256SUMS`; verify all five attestations against the exact tag and check all four payload digests. Do not perform a target install in this gate.
- **P1.7.2.4a.3 — Consume the published RPM on one disposable RHEL-compatible VM:** use the normal installer path; verify architecture selection, provenance/checksum validation, rejection of RPM scriptlets, exact payload staging and SELinux module handling without changing SELinux mode. This is an artifact-consumption smoke, not full OS certification.

**Debian 13 reference path**
- **P1.7.2.4b.1 — Clean install and service smoke:** on a disposable Debian 13/systemd target, run the supported APT/tar path, verify service ownership, API/UI health and SQLite creation/write/read. Confirm the RHEL policy artifact is not installed or loaded.
- **P1.7.2.4b.2 — Product upgrade and rollback:** qualify one application upgrade and one deliberately failed activation/rollback. Confirm the host OS and unrelated packages remain unchanged and the previous release remains recoverable.
- **P1.7.2.4b.3 — SQLite backup and restore:** restore a consistent snapshot and verify integrity, foreign keys, administrator invariants, application records and audit data.
- **P1.7.2.4b.4 — Reboot recovery and uninstall:** qualify restart/reboot behavior, recovery from an interrupted product operation, and removal of Euryphos-owned files/services while preserving retained data and unrelated host state.

**First enforcing RHEL 9 path**
- **P1.7.2.4c.1 — Clean install under SELinux Enforcing:** on one disposable RHEL 9 target, verify DNF, scriptless RPM staging, policy installation, labels, executable transitions and service startup. SELinux must remain Enforcing.
- **P1.7.2.4c.2 — Runtime confinement smoke:** verify SQLite writes, Master/NATS mTLS health, PKI role separation and expected SELinux allow/deny behavior. Review AVCs; do not use permissive rules, `setenforce 0` or generated `audit2allow` rules to make tests pass.
- **P1.7.2.4c.3 — Upgrade, rollback and reboot recovery:** exercise one product upgrade, an injected activation failure, rollback and reboot with services returning to the correct state.
- **P1.7.2.4c.4 — Uninstall and policy cleanup:** verify removal of Euryphos-owned services, labels, policy and artifacts without removing unrelated administrator resources.

**Expansion to other Red Hat-family distributions**
- **P1.7.2.4d.1 — RHEL 10 clean-install smoke.**
- **P1.7.2.4d.2 — Rocky Linux 9 clean-install smoke.**
- **P1.7.2.4d.3 — Rocky Linux 10 clean-install smoke.**
- **P1.7.2.4d.4 — AlmaLinux 9 clean-install smoke.**
- **P1.7.2.4d.5 — AlmaLinux 10 clean-install smoke.**
- Run the relevant upgrade/recovery/uninstall suite for each OS only after its clean-install smoke passes. Record exact image/minor version, architecture, DNF/RPM/SELinux policy versions and AVC evidence. Passing on one distribution does not certify another.

**External prerequisites:** an approved release tag/version; disposable VM images for the specific OS gate; console/recovery access; test-only credentials and no production data. Host qualification is incomplete until the actual target result is recorded. A missing VM blocks only the affected target gate; safe independent implementation and CI work may continue.

### Cross-distribution acceptance rules

- Use `/etc/os-release`; reject unknown platforms before any package/service/data change.
- Keep APT and DNF dependency installation narrowly scoped. No broad `apt upgrade`, `dnf upgrade`, distro-sync, host reboot or operating-system updater.
- Keep server/SQLite payload behavior and operator approval/recovery contracts shared between distributions.
- Use SHA-256 checksums and signed SLSA provenance for both archive and RPM artifacts. Never weaken provenance verification to accommodate a new format.
- Keep SELinux Enforcing where enabled; apply explicit file labels and a least-privilege policy. Do not generate permissive policy automatically from AVC logs.
- Do not claim RHEL-family production support until clean install, upgrade, rollback, restore, reboot recovery, uninstall and service-confinement qualification pass on actual targets.
## P3 — Modular server deployment and persistent messaging

### P3.1 Internal NATS messaging and broker placement
- **Implemented:** NATS Server v2.15.3 packaging/service, protected role-separated configuration, Master mTLS client, authorized health-probe round trip, Setup activation/recovery transactions and narrow subject ACL.
- NATS is the persistent Agent message switch and an independently scalable broker tier. Small deployment may co-locate Master, local SQLite and NATS; larger deployments separate broker nodes/clusters from the Master.
- **Remaining:** implement Agent-facing WSS/TLS listener on TCP 443, DEC-088 TLS 1.3/PQC profile, standard DNS SAN + exact SPIFFE verification, per-device mTLS/revocation, restricted bootstrap, per-device subjects, Master publishers/subscribers, external broker advertisement, NATS gateways/optional leaf nodes, health monitoring, reconnect/replay and qualification.
- Keep SQLite or the selected supported SQL backend as the durable source of truth for business state. Broker messages must not be treated as proof that an operation was received or completed.
- **OWNER-APPROVED TARGET (DEC-053, Agent edge transport refined by DEC-085):** Agents connect outbound to NATS over WSS/TLS on TCP 443 using unique revocable device identities and strict per-device subject permissions. The Master publishes commands/jobs/policies and consumes Agent events/results through NATS. Private Server-to-broker and broker-cluster links use native NATS/TLS. No polling or inbound endpoint connections.
- JetStream is the selected durable messaging layer for instructions, acknowledgements and results, with Object Store for chunked packages. Do not assume that one durable consumer per Agent is the correct topology; shard and benchmark stream/consumer design before implementation.
- Acceptance: every approved internal message has an identity/authorization contract, bounded delivery/retry behavior, observable failure state and deterministic restart/recovery. Dedicated broker placement passes install, trust, health, restart, upgrade, rollback and network-failure qualification before Setup advertises it.

### P3.1.1 — Agent bootstrap, device certificates, NATS push and check-in (DEC-053, DEC-065–084)
**Execution status — 2026-12-08:** Server PRs #76, #79, #81–#89, #92 and #93 are merged. Agent PRs #24, #25 and #27–#36 are merged. P3.1.1a/b/c are implemented and live-qualified. P3.1.1d includes transactional Core NATS work notifications, encrypted Agent inbox receipts/deduplication, correlated terminal results, claim-bound running-job lease heartbeats, durable execution progress, bounded per-job progress history, publish/receipt race protection, stable outbox replay, stale-result claim rejection, encrypted Agent journal recovery, actual Agent restart after a lost receipt, and Master NATS runtime/outbox reconstruction over the same SQLite DB. Server PR #93 Go/vet/release packaging/FOSS/SBOM passed in [run #4307](https://github.com/gitarman94/Euryphos/actions/runs/47951170414); independent push validation passed in [run #4306](https://github.com/gitarman94/Euryphos/actions/runs/47951163647); pinned NATS Server 2.15.3 cross-repo integration passed in [run #71](https://github.com/gitarman94/Euryphos/actions/runs/47951170431). PR #93 reconstructs the Master NATS runtime inside the integration process and does not claim a restart of the full production Master executable/host. P3.1.1d recovery is complete at the tested subsystem boundary. **Next:** implement owner-approved instruction-level Force cancel across Server, NATS and Agent; only the Agent's confirmed outcome proves termination. P3.1.1e logical check-in/policy sync and P3.1.1f load/failure qualification follow.



- Replace current Agent HTTP polling with a persistent outbound NATS over WSS/TLS connection on TCP 443. Agent must never accept inbound Server connections or poll the Master machine API.
- Installation supplies the owner-required XML Agent configuration plus the dedicated broker trust-root/intermediate certificate material and WSS broker FQDN. The XML schema and migration from current JSON remain explicit work.
- Initial enrollment uses a reusable shared bootstrap credential carried in the Agent installer/package or XML install-time configuration. It supports CM deployment, manual installation and non-domain-joined endpoints without CM-to-Euryphos API integration or per-machine secret delivery. Treat it as extractable. Its only authority is the restricted NATS bootstrap exchange: submit a new enrollment request and receive only the response bound to that request. It must not authorize ordinary Agent subjects, arbitrary Server API/data requests, fleet-wide reads, commands to other devices, Agent-to-Agent traffic or relay/proxy access. The Server creates a new UUID and device record; the Agent creates the private key locally and submits a CSR bound to the Server-assigned UUID; the Server issues the per-device certificate. Package holders can create bogus new enrollments/resource load, but must not impersonate or gain access to existing devices. Exact credential scope, rotation, revocation, request/reply isolation and quotas remain open.
- After authorized bootstrap, issue a unique per-device X.509 client certificate. The certificate contains the permanent Euryphos device UUID as its cryptographic identity, the endpoint hardware serial or best available signed hardware/VM identifier as an attribute, and its distinct CA-assigned certificate serial. MAC address is only a supporting fallback signal, not primary identity.
- Certificate lifetime and renewal window are configurable in Server UI/database. Agent checks at least daily and when a new Server connection is established. Implement staged renewal, proof of possession, overlap, new-connection verification, atomic cutover, revocation/CRL enforcement and expired/lost-identity recovery.
- NATS immediately notifies connected Agents about newly assigned policies, administrator information requests and urgent commands. The scheduled check-in is a reconciliation/synchronization cycle, not the only way new work becomes visible.
- Logical check-in synchronizes pending Server requests, policy revisions, certificate renewal status, default device facts and locally queued results. Report default core device facts at check-in and when relevant facts change; keep installed software and performance data separate from the core device record.
- Agent XML configuration includes a configurable check-in stagger range/window and startup/reconnect jitter. Use a stable per-Agent phase where practical so one million clients do not synchronize their periodic traffic. The interval sets average work rate; staggering only smooths peaks. Exact values require measurements.
- Immediate notifications must not imply unbounded simultaneous download/execution. Implement bounded policy download/apply concurrency, backpressure, retry guidance and staged waves for large non-urgent rollouts; retain an explicitly urgent path.
- Compare Server-assigned policy revisions with local encrypted SQLite. If a policy is new/changed, download and validate it, atomically store/activate the revision, then execute it immediately. If no policy changed, loop the existing local policy set and evaluate it. The remaining decision is whether that loop executes all policies every check-in or only those whose configured triggers are due.
- Each policy supports service-start trigger, system-event trigger or both; it may explicitly skip service-start execution. The language/runtime is intentionally deferred. Support eventual execution under the Agent service identity or logged-in user, with exact context selection and multi-session rules still open.
- Persist policies, collected/requested data, execution output and pending results in encrypted local SQLite file(s). The Server database remains authoritative for central fleet state; NATS is message routing, not durable storage.
- Implement stable message IDs, durable Agent result journaling, Server dispatch/outbox state, acknowledgements, deduplication, reconnect/resume and replay. Core NATS live routing alone does not preserve messages while an Agent is disconnected.
- Handle slow subscribers, bounded pending bytes, backpressure, reconnect storms, broker/node loss and Master restarts. Evaluate JetStream only for defined retained streams; do not create one durable consumer per Agent without a measured requirement.
- Support small all-in-one deployment (Master + local SQLite + one NATS) and future separate broker deployments. Add independent NATS clusters joined by gateways; optional leaf nodes are site-level bridges, not one per endpoint.
- Benchmark progressively from small fleets to beyond one million: persistent connection load, routine check-ins, event/policy fan-out, burst downloads, query responses, inventory uploads, command results, reconnect storms, node failure, memory/file descriptors, throughput and p95/p99 latency.
- Acceptance: restricted shared-credential bootstrap enrollment, per-device certificate authentication, push delivery, staggered check-in, policy revision/activation, durable result recovery and per-device authorization pass cross-repository tests; capacity and failure limits are measured. Do not claim million-agent capacity before qualification.

**Required implementation order — keep these as small, independently testable increments:** The first slice is tracked in [Euryphos issue #53](https://github.com/gitarman94/Euryphos/issues/53).
1. **P3.1.1a — Bootstrap-only NATS enrollment.** Provision XML/package with broker endpoint, dedicated NATS server trust chain and reusable shared bootstrap credential. Establish a restricted bootstrap authentication context and request/reply contract. Test that the credential can only submit enrollment and receive its own correlated response; test that it cannot subscribe to normal device subjects, read fleet/device records, publish commands or access other APIs. Rate-limit and audit attempts. Do not add a CM callback or per-machine token workflow.
2. **P3.1.1b — Server-assigned device identity and certificate.** Server allocates a new permanent Euryphos UUID after valid bootstrap. Agent generates its private key locally and submits a CSR for that UUID. Server signs the certificate with UUID identity, reported serial/platform attributes and a separate CA-assigned serial. Agent validates and stores the key/certificate securely. No pending approval gate.
3. **P3.1.1c — Normal certificate-authenticated NATS connection and subject ACLs.** Agent reconnects with its per-device certificate. Broker derives device identity from the verified certificate, not client-supplied subject names. Permit own-device inventory/results and subscriptions to own authorized work only. Prove cross-device reads, cross-device commands, Agent-to-Agent traffic and relay/proxy behavior are denied.
4. **P3.1.1d — Message contract and durable delivery.** Add versioned schemas, Server database outbox, Agent encrypted-SQLite journal, receipt/progress/result acknowledgements, idempotency/deduplication, reconnect reconciliation and replay. NATS Core remains live routing, not the durable source of truth.
5. **P3.1.1e — Check-in, policy sync and event delivery.** Implement immediate push notification, revision comparison, validate/store/activate/run-new-revision, existing-policy trigger evaluation, event reporting, and local XML stagger/startup/reconnect jitter. Do not assume whether unchanged policies run every check-in or only when triggers are due until DEC-083 is answered.
6. **P3.1.1f — Load and failure qualification.** Exercise check-in storms, million-endpoint workload models, broker/cluster outage, Master restart, reconnect, queue pressure, policy rollout waves and urgent bypass. Report measured limits; do not claim an endpoint count from design intent alone.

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

- Separate Agent device trust from Master/internal-service trust and from browser HTTPS identity.
- Agent installation is external to Euryphos Server. CM, manual and non-domain installs use the same package/XML configuration path; no CM-to-Server provisioning API or per-machine secret injection is required.
- **OWNER-APPROVED BOOTSTRAP (DEC-071):** the Agent package/XML configuration carries a reusable shared bootstrap credential. Treat it as extractable. It can perform only the restricted NATS enrollment exchange: submit a new enrollment request and receive only its correlated response. It cannot access fleet data, arbitrary Server APIs, ordinary Agent subjects, other devices, commands or network relay/proxy functions. Exact credential scope, rotation/revocation, overlap, enrollment quotas and abuse monitoring remain open.
- **OWNER-APPROVED NO-APPROVAL ENROLLMENT:** a valid bootstrap request automatically creates a new Server-assigned Euryphos UUID and proceeds to individual certificate issuance. No second human approval or pending/Approve gate is required.
- The Agent generates its private key locally, creates a CSR bound to the Server-assigned UUID and receives an individual Server-issued X.509 certificate. The UUID is the cryptographic identity; hardware serial/platform identifiers are signed attributes only. The CA-assigned certificate serial is distinct.
- **Current implementation mismatch to remove:** legacy HTTP/account-password enrollment, per-device bearer tokens, pending-device approval, direct Agent HTTP/mTLS management routes and HTTP polling are transitional. Preserve useful certificate/key groundwork, but move normal Agent management and certificate lifecycle messages to NATS over WSS/TLS on TCP 443.
- Implement strict per-device NATS permissions. An Agent may publish its own inventory/results and receive only work explicitly authorized for its own device identity. It cannot read another device's data, subscribe/publish to another device's subjects, command another endpoint, communicate Agent-to-Agent or act as a relay/proxy.
- **Acceptance:** package credential permits bootstrap only; successful enrollment creates a unique UUID/certificate without approval; private keys never leave endpoints; spoofed requests cannot claim an existing identity; cross-device and arbitrary Server access tests fail; revocation blocks subsequent NATS authentication; lost-identity recovery is explicit and audited.

**Delivery slices**
- **P5.1.1 — Agent HTTPS-by-default and no-downgrade: completed in Euryphos-Agent PR #1**, merge commit `9d57a668bead19e21d12d4258489d2140430d1aa`. HTTPS is accepted by default, HTTP requires a locally persisted exception, server URLs are validated before traffic, and redirects are rejected. PR-head runs #46876173692/#46876127709 and post-merge `main` run #46876430949 passed.
- **P5.1.2 — Customer CA trust bundle: completed in Euryphos-Agent PR #2**, merge commit `f2ca1b4305909c38a98584e38a8d5a6f95e3fada`. Optional `server_ca_file` is bounded to 1 MiB; PEM blocks must be CA signing certificates; symlinks, invalid/trailing data, non-CA certs and writable Unix files are rejected. Custom roots are appended to system roots; hostname/chain verification is not bypassed. TLS integration tests include trusted private CA success and wrong-name/wrong-issuer rejection. Post-merge `main` run #46877805329 passed.
- **P5.1.2a — Initial enrollment CA bootstrap: completed in Euryphos-Agent PR #3**, merge commit `68e806165104b099b844cbe93f4087f84772eb7c`. Linux installer `--server-ca-file PATH` and `EURYPHOS_SERVER_CA_FILE` seed the protected config before one-shot enrollment; existing enrolled devices are not silently modified. Latest PR push/PR runs #46878627957 and #46878639629 passed; post-merge `main` run #46878835211 passed.
- **P5.1.3a — Endpoint-generated key and CSR foundation: completed in Agent PR #4**, merge commit `7f9888e962fa2525ef210cf5fb685056e2ec2fbd`. On Linux, generate the P-256 private key locally and CSR with the exact `urn:euryphos:device:<device-id>` SAN; protect the key/CSR in separate owner-only files, validate on startup, and refuse overwrite/partial/mismatched/symlink state. Windows/macOS are intentionally deferred pending native DPAPI/Keychain storage. Push/PR runs #46880842609/#46880847732 and post-merge main #46881117069 passed.
- **P5.1.3b — Authenticated CSR issuance and protected certificate receipt: implemented in server PR #46 and Agent PR #5.** Server merge `12c3cbb9920abe5e03c92166652e0c416560c65a`; Agent merge `5f66946de4eedbe9a1ee8bee42a5f8208946795d`. **Current behavior:** the Server accepts a bounded CSR only from the matching approved canonical device authenticated by its existing bearer credential; validates exact CSR identity, issues with the protected online intermediate after validating its current CRL, persists the public chain and metadata, and provides admin status. Exact CSR retries are idempotent; different CSR, revoked or expired certificate requires the separate rotation workflow. Device revocation marks the SQLite certificate record revoked. The Agent submits after an approved heartbeat, verifies the response identity/key/usage/validity and stores the public chain in a protected file. It does not switch API transport to mTLS. **Required correction:** remove the manual approved-state dependency from certificate issuance while retaining authenticated device identity, CSR validation, revocation checks and audit. Server final push/PR CI #46885323497/#46885337755 passed; Agent push/PR #46884539366/#46884798020 and post-merge #46885041518 passed.
- **P5.1.3c — Dedicated Agent mTLS API listener: merged in server PR #49.** The listener uses a separate server identity and requires verified device certificates, exact `endpoint_device` EKU and URI-SAN/device-record binding plus current CRL. It remains disabled by default. **Required correction:** remove any manual approved-state gate from mTLS device authorization; a valid authenticated device identity must be sufficient unless revoked/otherwise invalid. Run the disposable Debian 13 end-to-end qualification before enabling it for a live fleet.
- **P5.1.3d1 — Server-side certificate renewal staging: merged in server PR #50.** Current code accepts a CSR from a valid mTLS-authenticated approved device during the customer-configured renewal window (90-day default). The endpoint lifetime (365-day default) and renewal window are editable Server settings. The replacement is stored as staged, exact retries are idempotent, competing CSRs are rejected, and the active identity is unchanged. Schema version 16 records staged rotation metadata and an audit event. **Required correction:** remove the legacy manual approved-state gate in favor of valid device identity and revocation checks, consistent with DEC-016.
- **P5.1.3d1a — Agent-side staged renewal: open Agent PR #11; CI passed, not merged.** Generates a second protected P-256 key and CSR without modifying active key material; submits over current mTLS; validates the returned chain against the staged key; and stores the rotation ID and staged identity. Repeated checks reuse the same CSR and staged record.
- **P5.1.3d2 — Proof-of-possession activation and safe cutover.** Activate only when the new key proves possession. Atomically switch the server's active certificate identity and the Agent's local active files; preserve a recoverable record of the prior identity. Old identity must not be revoked before successful activation.
- **P5.1.3d3 — Revocation, CRL publication and interrupted-rotation recovery.** Publish revocation through the protected PKI workflow, verify the old certificate is rejected, and recover deterministically from interruption without silently replaying a partial rotation.
- **P5.1.4 — Legacy HTTP compatibility containment:** after secure agent and Setup transport migration, make the plaintext compatibility listener loopback-only or explicitly operator-controlled, retaining the verified-SSH Setup tunnel. Do not break current Setup/agent installations without a staged migration and rollback.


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

# Owner-approved policy, instruction and authoring requirements (2026-12-03)

This section records the latest owner answers. It supplements the existing implementation history; it does not claim these capabilities are implemented. The full numbered decision record and open questions are in [PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions](PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions).

## Confirmed requirements

- [ ] Define distinct product objects for Questions, Actions, Tasks and persistent Policies; keep Deployments and Results as separate concepts.
- [ ] Define a common versioned revision model for Questions, Actions, Tasks and Policies; preserve revisions and support restoration/rollback. Each deployment must pin the exact revision.
- [ ] Define a common package/manifest contract that can represent native PowerShell, CMD, Linux and macOS components. Whether a higher-level Euryphos language is needed remains open.
- [ ] Design the integrated administrative-UI authoring/editor experience. A VS Code extension is later work.
- [ ] Use JSON for metadata/manifests and evaluate binary streaming for package content; do not Base64-encode ordinary binary packages. This is a technical recommendation, not a finalized transfer protocol.
- [ ] Reconcile package delivery with the owner-approved outbound Agent-to-NATS/WSS/TLS architecture before implementation. JetStream Object Store is the selected package-content path; validate chunking, resumability, integrity/signature checks, bounded download concurrency and backpressure.
- [ ] Require complete Agent-side package download, digest validation and digital-signature verification before execution. Agent automatically retries failed/incomplete downloads. Unsigned instructions are rejected.
- [ ] Design certificate/key issuance, custody, signing, revocation and rotation.
- [ ] Implement temporary instruction delivery TTL and separate result-retention TTL for Questions, Actions and Tasks: configurable 5 minutes to 10 days, units minutes/hours/days.
- [ ] Keep persistent Policies installed and evaluating/enforcing/reporting until explicitly withdrawn; do not apply temporary instruction TTL to installed policies.
- [ ] Support static/manual and dynamic/rule-based groups, plus external group sources LDAP, Active Directory and SCCM collections. A device can belong to multiple groups.
- [ ] Keep one-time commands/instructions separate from persistent policies.
- [ ] Provide device-level policy health and targeted-instruction views; aggregate policy health and instruction executions in separate Console sections.
- [ ] Define clear pass/fail outcomes for checks and fixes; finalize status names and transitions.
- [ ] Detect and warn about potential policy conflicts; define severity and any deployment-blocking classes.
- [ ] Keep Euryphos out of general software distribution; do not build an SCCM replacement.
- [ ] Implement granular RBAC for distinct administrative operations; administrators retain full access.
- [ ] Upload policy results and state changes; maintain central Server audit logging and comprehensive rolling Agent logs.
- [ ] Provide deployment pause, resume, cancel, rollback and policy withdrawal controls, with granular RBAC.

## Deferred or not yet approved

- [ ] Scheduled deployment and staged rollout (future expansion; immediate deployment is the initial workflow).
- [ ] Final policy language/orchestration model.
- [ ] Final package/archive format, manifest schema, compression, size limits and resumable transfer.
- [ ] Final policy conflict-resolution/blocking behavior.
- [ ] Exact status vocabulary and state transitions.
- [ ] Final editor testing/sandbox architecture and production signing approval workflow.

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

These are requirements, not implementation claims. Detailed decisions and open issues: [PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions](PROJECT_HANDOFF.md#consolidated-owner-decisions-and-open-questions), section F.

## Confirmed requirements to implement

- [ ] Adopt the object model: Question = collect/evaluate; Action = operation; Task = workflow combining Questions and Actions; Policy = persistent validation/remediation definition.
- [ ] Add per-Action/script approval metadata. Some actions require no approval; sensitive actions can require approval. The approval workflow and override permissions remain open.
- [ ] Policy code controls validate-only versus validate-and-fix behavior and can define preconditions before remediation.
- [ ] Manage signing certificate material in Server Settings > Certificates; persist trusted public verification material on each Agent for offline policy verification.
- [ ] Agent service defaults to root on Linux/macOS and SYSTEM on Windows; user-context execution must be explicitly requested.
- [ ] Support stop-on-error and continue-on-failure instruction execution. Preserve step-level failure results in either mode.
- [ ] Default Agent logging records lifecycle and error metadata without dumping all command output. Add an Agent-configurable verbose mode for expanded output capture.
- [ ] Policy withdrawal removes policy-owned local artifacts/state and records the removal action.
- [ ] Group synchronization is scheduled/configurable and has a manual Sync now action.
- [ ] Maintain persistent policy-to-group assignments and run background reconciliation so newly matching devices automatically receive the active assigned policy revision without a manual redeployment.

## Open gates; do not guess

- [x] Agent transport: NATS over WSS/TLS on TCP 443 selected under DEC-085; NATS remains the broker/message switch. Private server-to-broker and broker-cluster links use native NATS/TLS. HTTP-based browser/admin/Setup surfaces use HTTPS under DEC-052.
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

# First correction queue — source-confirmed conflicts and gaps (2026-12-03)

This is the initial prioritized correction queue derived from the source-review findings already recorded in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md). It is intentionally not marked complete; remaining packages and paths still require audit. Items below are not a claim that the full codebase has been reviewed.

## Priority 0 — architecture and security contradictions

| Class | Existing condition | Required correction / acceptance |
|---|---|---|
| COMPLETE | Server previously allowed opt-in HTTPS and a plaintext compatibility listener; Console code had port-80 API behavior. | Current main requires the protected Master HTTPS identity and server name before startup, serves browser/API/Setup routes only through the TLS listener, rejects port 80, and no longer rewrites Console API requests to port 80. Regression tests cover port-80 rejection and secure-origin behavior; Server CI [47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868) passed. Debian 13 install/upgrade and certificate recovery qualification remain. |
| BLOCKED — ENGINEERING IMPLEMENTATION | Agent runtime still uses direct HTTP(S) request/response for heartbeat, inventory, job polling and results; target is persistent outbound NATS WSS/TLS TCP 443. DEC-088 resolves the old identity-policy conflict: standard DNS SAN + PKIX verification and exact SPIFFE URI verification with `InsecureSkipVerify=false`. Remaining gates are Go toolchain/PQC implementation, real WSS/mTLS interoperability, AES-256-GCM enforcement, ML-DSA-87 artifact signing and FIPS provider qualification. |
| FIX / COMPLETE | Enrollment source accepts administrator/enroller username/password and issues a device bearer token with pending manual approval. This conflicts with the approved restricted shared-bootstrap, single-use enrollment and server-issued device identity flow. | Align enrollment with the approved token and certificate identity decisions; remove conflicting legacy trust/approval behavior; test replay, expiry, unauthorized enrollment, duplicate device identity and recovery. |
| COMPLETE | PendingJob execution state was stored in JSON configuration rather than encrypted local SQLite. | Agent now migrates PendingJob into AES-256-GCM encrypted SQLite, recovers it before normal work, and fails closed on conflicting or unauthenticated state. Agent CI [47201581587](https://github.com/gitarman94/Euryphos-Agent/actions/runs/47201581587) passed tests, vet, Linux build and Windows/macOS cross-builds. |
| COMPLETE | Endpoint certificate defaults previously used the shared 90-day leaf lifetime and 30-day renewal window, conflicting with DEC-003. | Implemented endpoint-specific 365-day default lifetime and 90-day default renewal window, both customer-configurable; preserved the 90-day internal-service leaf profile. Config, PKI lifetime, renewal-boundary and customer-override tests passed in Server CI run 47199533937. Debian 13 qualification and later PoP/activation/revocation remain separate. |

## Priority 1 — existing product surfaces that contradict approved scope

| Class | Existing condition | Required correction / acceptance |
|---|---|---|
| FIX / COMPLETE | Console exposes Overview, Devices, Groups, Jobs and Maintenance, not the approved distinct Policies, Deployments, Results and Instructions areas or Questions/Actions/Tasks authoring. | Rework existing navigation/routes and legacy job UI around the approved object model; avoid retaining Jobs as a competing product model. |
| COMPLETE | Legacy Server job allow-list exposed general software install/uninstall while Agent executors were stubs; general application distribution is outside approved Euryphos scope. | Server now rejects both actions; Agent classifies them as unsupported. Installed-software inventory remains intact and patch actions remain separate. Server CI [47200220923](https://github.com/gitarman94/Euryphos/actions/runs/47200220923) and Agent CI [47200227800](https://github.com/gitarman94/Euryphos-Agent/actions/runs/47200227800) passed. OS patch executors are still not implemented. |
| FIX / COMPLETE | Existing job targeting expands groups once at job creation; no persistent policy-to-group assignment reconciliation for newly qualifying devices. | Separate one-time instruction target snapshots from persistent policy assignments; implement scheduled/manual group sync and background reconciliation for assigned policies. |
| FIX / COMPLETE | Account model supports only admin/enroller and authorization primarily checks administrator session; approved granular capability permissions and user/group assignment are absent. | Replace legacy coarse authorization with the approved RBAC model after the permission matrix is finalized; keep unresolved approval/MFA gates as DECISION, not assumptions. |

## Priority 2 — correctness/compliance validation of existing foundations

| Class | Existing condition | Required correction / acceptance |
|---|---|---|
| VALIDATE | Server and Agent have Linux/Windows inventory provider foundations, but full device field coverage, freshness, privacy controls and platform parity have not been proven. | Audit each required field against Windows/Linux source collectors and tests; verify GPS opt-out is enforced locally; record unsupported fields honestly. macOS remains deferred. |
| VALIDATE | Existing job lease/claim, execution heartbeat, stale-job handling and result paths provide useful reliability foundations but are from the legacy job model. | Trace and test each mechanism before adapting it to durable Instructions/Tasks; do not discard proven behavior or assume it already satisfies delivery TTL and force cancellation. |
| VALIDATE | PKI, Setup backup/upgrade/recovery and certificate workflows are substantial and security-sensitive. | Perform dedicated source-to-test review before refactoring; preserve journals, approvals, recovery/rollback and revocation enforcement. |

## Audit controls

- Every item must be traced to exact source files/functions and mapped to one or more approved decisions/requirements before implementation begins.
- Add exact file/function references, regression tests, and a validation result as each item is audited. A test passing does not by itself establish product requirement compliance.
- Split any row into smaller independently verifiable tasks where the code paths differ by platform or subsystem.
- Keep truly absent capabilities in the later DEVELOP backlog. The correction queue takes precedence; do not start new feature work while Priority 0/1 corrections remain unqualified.
- Do not close an item because documentation was updated. Close only after code correction and required tests/qualification pass.

## Focused implementation update — Agent scheduling (2026-12-03)

**Implemented and CI-validated:** Agent config now exposes random_stagger_seconds with the approved 600-second default. Each process draws one independent cryptographic startup/enrollment offset, establishing a distributed phase for routine check-ins without extending the configured interval. Failed cycles use bounded exponential retry with equal jitter, capped by the configured stagger window. A zero setting disables added startup staggering and retry jitter. Existing seconds-based cycle and inventory interval settings remain separate and backward-compatible.

Agent CI [47202240587](https://github.com/gitarman94/Euryphos-Agent/actions/runs/47202240587) passed module tidy, tests, vet, Linux build and Windows/macOS cross-builds.

**Still open:** restart-safe inventory staggering, independent liveness/inventory/policy schedules, NATS reconnect jitter, and fleet-scale simulation/load validation. This increment does not close the overall fleet-load-spreading requirement.



## DEC-086 — FOSS SBOM and software supply-chain gates

**Implemented in both repositories; CI qualification pending.**

- Syft v1.57.2 and Grant v0.7.0 are downloaded from official Anchore releases. Their checksum-manifest digests are pinned, and downloaded archives plus official release SBOM assets are verified against those manifests.
- govulncheck v1.10.0 is installed from an exact Go module version, not @latest.
- Server and Agent CI generate SPDX JSON and CycloneDX JSON SBOMs, run Grant against the project SBOM and official Syft/Grant release SBOMs, and retain reports as 90-day artifacts.
- The initial Grant policy fails closed on missing licenses, unknown/non-SPDX license identifiers and licenses outside an explicit permissive allow-list. New or ambiguous licenses require review; do not silently widen the allow-list.
- govulncheck emits a machine-readable JSON report retained as an artifact. Findings are initially report-only pending baseline triage; a successful workflow does not prove there are no vulnerabilities.
- Tool code licenses: Syft/Grant Apache-2.0; govulncheck BSD-3-Clause. The Go vulnerability database is CC-BY-4.0; attribution is required if database records are redistributed. Euryphos retains scan output, not the database.

**Validation remaining:** both workflows must pass; review every reported dependency license; verify SBOM coverage for release artifacts as well as source trees; define severity/waiver policy before making vulnerability findings a hard release blocker.


## PR #57 — regression found and corrected (2026-12-03)

- **FIX committed:** the pinned real-NATS integration fixture omitted the now-required exact broker SPIFFE identity allowlist. The integration test failed closed before connecting. Added the exact identity matching the issued test broker certificate in `internal/natsclient/client_integration_test.go`.
- **Commit:** `2e696e0c98ff35cdaef1c74a1d21892ce24cb1f2`.
- **Validation:** corrected PR #57 merged as `7d3836453ccd863d2ab890db4e0cb585b6369a12`; full Go validation, real NATS mTLS/subject-authorization integration and FOSS supply-chain checks passed in [run 47219089481](https://github.com/gitarman94/Euryphos/actions/runs/47219089481).


## DEC-086 CI correction — PR #57

- **FIX committed:** the previous Grant input combined product Go modules with transitive modules from the Syft, Grant and govulncheck toolchains into one 3,450-package synthetic source inventory. The resulting missing-license findings were not attributable to the product or to one scanner release.
- The pipeline now runs separate strict Grant checks for (1) Server go.mod dependencies, (2) checksum-verified Syft official release SBOM, (3) checksum-verified Grant official release SBOM and (4) the exact pinned govulncheck binary SBOM.
- No package is ignored and the permissive allow-list is unchanged. Unknown/unlicensed or non-allowlisted entries still fail each relevant gate.
- Correction commits: `bdaeec15705b7206f2a1dd5112af6a1524675788`, `21cbec37d2b69918ae0c30dab37a53789e7460f6`, `ee90879c8cb7ae0b4ea78281933b2ee8efed0c30`.
- **Validation:** Server supply-chain and Go validation passed in PR #57 and again on PR #58 head; retain fail-closed unknown-license handling. Agent workflow qualification remains tracked separately.


### DEC-086 Go module scan correction

- The intermediate source-tree scan still discovered nested GitHub workflows/examples and failed to provide a clean dependency-only inventory.
- The pipeline now uses Syft's Go cataloger on the repository's actual Go module graph and searches the local module cache for license files.
- Only the Euryphos root package is excluded from the third-party Grant decision; it remains in the complete SBOM. The script fails if the root package is missing or duplicated.
- Added exact evidence for `c2sp.org/CCTV/age@v0.0.0-20240306222714-3ec4d716e805`: upstream C2SP policy states code/data are BSD 1-Clause; exact version override is recorded in `.github/sbom-license-overrides.json`, and BSD-1-Clause is explicitly allow-listed.
- The override must match exactly one package. No wildcard or package-wide ignore is used.
- Fresh CI pending for the Go dependency gate and each scanner's official/binary SBOM.


### DEC-086 scanner dependency license evidence

- First scanner-source SBOM check failed closed on unknown LicenseRef values, documentation/license-notice matches, and FOSS copyleft licenses missing from the initial permissive-only allow-list.
- Added exact scanner/tool/module/version-scoped evidence mappings in .github/scanner-license-overrides.json. Every mapping must match exactly one package in the corresponding Syft or Grant SBOM; no package ignore or broad wildcard is permitted.
- Added MPL-2.0, GPL-2.0-only/or-later and BSD-2-Clause-Views to the explicit FOSS allow-list. Existing Unicode-DFS-2016 and Unlicense allowances cover the reviewed Unicode data and public-domain source.
- Distinguish software-code licenses from bundled documentation and notice files. The source SBOM continues to enumerate dependencies individually; reviewed overrides only correct the license expression attributed to the exact Go module package.
- Fresh CI is required for Syft, Grant and govulncheck after these changes. Any further unknown or non-FOSS license remains a blocker pending upstream review.


## Inventory/group extraction — PR #58 checkpoint (2026-12-03)

Inventory persistence/history and machine-group rule evaluation/API handlers have been extracted from `cmd/euryphos-server/main.go` into `inventory.go` and `groups.go`. Dynamic-group cleanup now evaluates rules against a correlated `devices` row and deletes stale membership only for the affected device/group. Empty and SQL NULL values are non-matches. Regression coverage is in `TestDynamicGroupMembershipRemovesWhenAttributeIsCleared`.

This branch is based on current `main` after PR #57 merged (`7d3836453ccd863d2ab890db4e0cb585b6369a12`), so it retains the approved topology-aware Master NATS client and the qualified FOSS SBOM workflow. PR #58 merged as `b60ed421b4f88140fa69d4a410d476b0bda4f91f` after full Go validation, deployment checks, real NATS integration, cross-builds and FOSS supply-chain validation passed in run [47226328604](https://github.com/gitarman94/Euryphos/actions/runs/47226328604).


## Dynamic-group correction follow-up — 2026-12-03

PR #58 run [47225897969](https://github.com/gitarman94/Euryphos/actions/runs/47225897969) failed because the first correlated-cleanup SQL edit contained literal escape characters in Go source. The compiler errors in the remaining handlers and the downstream govulncheck job were parser/build cascades, not independent defects. Corrected the SQL string construction in `groups.go`. Also tightened rule compilation so every operator, including `ne`, rejects empty/whitespace and SQL NULL inventory attributes using `NULLIF(trim(devices.<field>),'') IS NOT NULL`. Extended the SQLite regression to prove a cleared attribute does not match a `ne` rule. Corrected head passed full validation and supply-chain checks in [run 47226328604](https://github.com/gitarman94/Euryphos/actions/runs/47226328604); PR #58 merged as `b60ed421b4f88140fa69d4a410d476b0bda4f91f`.


## Merge checkpoint — 2026-12-03

- PR #57 merged as `7d3836453ccd863d2ab890db4e0cb585b6369a12`: topology-aware Master-to-NATS native TLS client; Go, real NATS mTLS/subject authorization and FOSS supply-chain gates passed.
- PR #58 merged as `b60ed421b4f88140fa69d4a410d476b0bda4f91f`: inventory/group source extraction; correlated dynamic-group cleanup; empty/whitespace/NULL values are non-matches for every rule operator; SQLite regression test covers cleared values and `ne`; full Go/deployment/integration/cross-build and FOSS supply-chain gates passed.
- Agent WSS remains blocked by the unresolved DEC-053/DEC-085 Go TLS verification conflict. Do not weaken the approved trust policy.


## Administrator-disable transaction guard — 2026-12-03

**Classification: FIX.** `disableUser` previously counted active administrators before opening its write transaction. Two concurrent disable requests could both observe multiple active administrators and then invalidate the last-admin invariant. The first write is now a single conditional SQLite `UPDATE` whose predicate includes the active-admin count. SQLite serializes that write before the count is evaluated, preventing two concurrent requests from both acting on the same stale count. Rejected requests are classified afterward without writing a success audit event. Added `TestDisableUserProtectsLastActiveAdministratorInsideTransaction` and `TestConcurrentAdministratorDisableLeavesOneActiveAdministrator`. Fresh CI is required before merge.

## Atomic administrator-demotion guard — 2026-12-03

**Classification: FIX.** Follow-up review of the account invariants found that changing the last active administrator's role to `enroller` used a transaction-local count followed by an unconditional update. Concurrent account changes could make that count stale. The role update now uses one conditional SQLite `UPDATE` that compares the expected account state and checks the active-admin count in the same write statement. Failed predicates are classified without writing a success audit event. Added `TestUpdateUserRoleProtectsLastActiveAdministrator` and `TestConcurrentDisableAndDemotionCannotRemoveLastAdministrator`; the latter races a disable against a demotion and verifies exactly one active administrator remains. Fresh CI is required before merge. The acting administrator ID is captured before target-session revocation, so self-demotion requests do not lose actor attribution in the audit record.

## Disabled-account password-reset guard — 2026-12-03

**Classification: FIX.** Password reset previously checked whether the target account was disabled before beginning its write transaction, then updated the password without repeating that condition. A concurrent disable could therefore race the preflight. The password update is now the first conditional write (`WHERE id=? AND disabled=0`); session revocation and success auditing occur only after that update succeeds. Added `TestPasswordResetRejectsDisabledAccountWithoutChangingCredential`, which verifies a disabled account's password hash is unchanged and no successful reset audit is written. Fresh CI is required before merge. The acting administrator ID is captured before session revocation, preserving audit attribution when an administrator resets their own password.


## Conditional administrator account-state transitions — 2026-12-05

**Classification: FIX.** PR #65 merged as `730a50b5f02ad8062d1b00a46c63f76e66c55a95`; disabled-account password reset is guarded by the first conditional SQLite write, and rejected resets do not revoke sessions or emit success audit events. Follow-up main commits `bc4e805faa2c3f1183b7a08ea68bbf2d7ceb536b` and `2c4023fb85fa6827d80d2ee39f45d445d7de3ab3` make account enable a conditional first write, preserve actor identity before disable-session revocation, and add regressions for self-disable audit attribution and exactly-once enable success auditing. Full validation and FOSS supply-chain checks passed in [run 47517895118](https://github.com/gitarman94/Euryphos/actions/runs/47517895118).

## Agent DEC-085 / supply-chain gate — 2026-12-05

Agent PR #13 remains rejected and must not merge: it uses `InsecureSkipVerify=true`, which violates DEC-088. Standard DNS SAN + exact SPIFFE verification is now the required model. Its supply-chain findings remain separate and do not change the TLS decision.


## Credential verification race closure — 2026-12-05

**Classification: SECURITY FIX; CI pending at checkpoint.** Login and device enrollment previously verified a password against a user row, then created a browser session or enrollment credential in a later transaction without confirming that the account credential and authorization state were still current. A concurrent password reset, disable, or role change could therefore race the credential-backed operation.

The Server now reloads and re-verifies the current password hash after any legacy-hash upgrade, then makes a conditional account-state write the first statement in the session/enrollment transaction. The predicate requires the same password hash, an enabled account, and the required role. This ensures a reset/disable/role change that wins the race prevents the new session or enrollment token from being persisted; if login wins first, the subsequent reset/disable revokes the session through its existing transaction. Regression coverage verifies stale hashes and changed roles are rejected while an active enroller remains eligible for enrollment. Validation is running on commit `862e900fae8f28851668904311c5ad1c2f72b511`; do not treat the fix as CI-qualified until the run completes.


## Audit API scale and query controls — 2026-12-05

**Classification: IMPLEMENTED; CI pending.** Extended `GET /api/v1/audit` with stable keyset pagination using `before_id` and `limit`, returning `has_more` and `next_before_id`. Added exact `actor_id` filtering and RFC3339Nano `from` (inclusive) / `to` (exclusive) time bounds. Cursor requests reject invalid IDs and cannot be combined with offset-page parameters. Existing page/page_size and limit behavior remains available. The cursor query uses the audit table's integer primary key ordering and avoids increasingly expensive OFFSET scans for deep history. Regression coverage checks monotonic cursors, no duplicate rows, actor/time filtering, and invalid parameter combinations. CI pending on `14f095c0f011e8d5a80e70f2b89299c3fb22ae84`.


## Out-of-order inventory protection — 2026-12-05

**Classification: DATA-INTEGRITY FIX; CI pending.** Inventory ingestion now compares an incoming category snapshot's observation timestamp with the currently stored snapshot before writing history or normalized fields. An older delayed snapshot receives HTTP 409 (`stale_inventory_snapshot`) and cannot roll current device facts backward or create a misleading history entry. Added protocol regression coverage verifying both current payload and history remain unchanged after a stale submission. The check is per device/category; server receipt timestamps and heartbeat state remain server-derived.

## Device-list operator context — 2026-12-05

**Implemented on branch `feat/device-list-operator-context` (CI pending):** the paginated device API search now includes local IP, serial number, manufacturer, model and Agent version alongside existing hostname/OS/directory fields. The Console list places the hostname link first and displays local IP, connection state, last-online time and last-boot time without exposing the internal database sequence as the first column. Regression coverage verifies IP search and returned IP/boot fields. This is a focused P0.4 operator-surface correction; it does not change enrollment approval semantics, identity, targeting or transport.


### P0.6 — PQC and defense-contractor security baseline (DEC-088)

**Required product target; not yet implemented or certified.** Implement and qualify the security profile in [PROJECT_HANDOFF.md#consolidated-security-baseline](PROJECT_HANDOFF.md#consolidated-security-baseline). This work is a prerequisite to production release and is not subordinate to SBOM tooling.

- Upgrade Server and Agent from Go 1.23 to a currently supported patched Go toolchain with ML-KEM-1024 hybrid TLS and ML-DSA-87 support; pin exact patch versions and patch cadence.
- Require TLS 1.3 and hybrid P-384 + ML-KEM-1024 key establishment on all supported Euryphos transport paths; no silent classical-only downgrade in the PQC-required profile.
- Enforce and test AES-256-GCM / SHA-384 profile; select a TLS/provider implementation that can enforce TLS 1.3 cipher requirements rather than assuming `CipherSuites` config controls TLS 1.3.
- Verify broker identity with standard DNS SAN + exact SPIFFE URI, `InsecureSkipVerify=false`, per-device client certificates and TLS passthrough.
- Add ML-DSA-87 signing/verification for release metadata, updates, policy and instruction packages, including rotation/revocation/rollback tests.
- Select a CMVP-validated module/provider for the FIPS deployment profile; verify certificate scope, operating environments and PQC algorithm coverage. Do not infer validation from algorithm standards or a FIPS mode flag.
- Complete protected key management, encrypted data-at-rest/backups, PKI revocation/recovery, MFA/RBAC, tamper-evident audit, secure update chain and a CMMC Level 2 / Level 3 control-evidence mapping.
- Add PQC handshake interoperability, downgrade, performance and fleet-scale qualification. A release may not claim PQC/CNSA/FIPS/CMMC/DoD status without evidence for the exact product build and deployment profile.


### P0.6 provider selection evidence update — 2026-12-05

- **Primary candidate:** Go Cryptographic Module v1.26.0, NIST CMVP #5581 (active FIPS 140-3 Level 1). Approved algorithms include AES-GCM, SHA2-384/512, TLS 1.3 KDF, ML-KEM and ML-DSA.
- **Toolchain dependency:** Go 1.27.5 is scheduled for 2026-12-08 and is documented as carrying the v1.26.0 snapshot. After release, update Server and Agent from 1.27.4 to the patched version, build with `GOFIPS140=certified`, verify build metadata, and qualify.
- **Secondary candidate:** OpenSSL FIPS Provider 3.5.9, CMVP #5586. It lists ML-KEM, ML-DSA and the P-384 + ML-KEM-1024 hybrid component, but does not itself establish hybrid SSPs or implement full TLS; caller composition and external integration remain in scope. No cgo/provider dependency is approved yet.
- **Qualification caveats:** both modules are Level 1. Module validation does not validate Euryphos TLS or application behavior. Go's policy requires caller-composed hybrid establishment; Debian 13 is not listed as a tested Go-module environment. Validate exact platform, configuration, entropy, key-management and protocol scope before any FIPS claim.
- **Status:** research completed; provider/build-profile selection is provisional; production qualification and claims remain blocked.


**Debian 13 OE classification correction:** Go Cryptographic Module v1.26.0 certificate #5581 lists Debian GNU/Linux 13 (Trixie), generic ARM64/AMD64, as a vendor-affirmed OE, not a lab-tested OE. The Proxmox CT/hypervisor deployment is not listed as a tested configuration. Track this as vendor-affirmed coverage with deployment qualification required—not as an unlisted OS and not as independently tested.


## P0.6.1 — Master-to-NATS hybrid PQC TLS floor — COMPLETE (2026-12-05)

- PR #70 merged.
- Server toolchain raised to Go 1.27.0 / Go 1.27.4.
- Master-to-NATS mTLS requires TLS 1.3 and only `SecP384r1MLKEM1024`; no classical fallback.
- Standard PKIX/DNS and exact SPIFFE identity checks remain enabled; `InsecureSkipVerify=false`.
- Real pinned-NATS integration verified the negotiated TLS 1.3 hybrid group, mTLS and subject authorization; full Server CI and FOSS supply-chain workflow passed.

**P0.6 remains OPEN.** Remaining transport surfaces: browser HTTPS, Setup/API, Agent API, Agent WSS/NATS, NATS listener TLS, cluster/gateway links and any inter-service links. TLS 1.3 AES-256-GCM/SHA-384 cannot be pinned through Go's standard `tls.Config.CipherSuites`; choose and qualify a compatible stack/provider before claiming the full CNSA 2.0 suite. PKI/certificate algorithm migration and operational revocation/recovery remain open.

### P0.6.2 — ML-DSA-87 artifact-signing integration — IN PROGRESS

- Server PR #73 merged: purpose-bound detached ML-DSA-87 signatures for policy, instruction, update-manifest and release-manifest purposes; context binds protocol version, purpose and key ID; verification pins the caller-selected trusted key ID/purpose. Unit tests, vet, all builds/cross-builds and FOSS supply-chain CI passed.
- Agent PR #19 was closed without merge. The narrower instruction-expiry verifier is merged in Agent PR #42 and wired into the claim lifecycle by Agent PR #43; do not report the general artifact-signing flow as complete.
- Live policy, update-manifest and release-manifest signing/verification, canonical payload schemas, replay/rollback protection, integration with Setup and release provenance remain. Signer custody and trust distribution are implemented for the instruction-expiry path, but operational Setup activation and rotation/revocation qualification remain.

### P0.6.3 — FIPS profile and toolchain maintenance

- Go Cryptographic Module v1.26.0 / CMVP #5581 is the primary native candidate; OpenSSL FIPS Provider 3.5.9 / CMVP #5586 is secondary.
- Both repositories currently pin Go 1.27.4, the latest published Go 1.27 point release as of 2026-12-08 (see https://go.dev/doc/devel/release). Review new security releases promptly; do not assume the ordinary toolchain pin is itself a FIPS-certified build.
- Debian 13 Trixie is vendor-affirmed, not lab-tested, in the Go module OE table. Qualify the actual Proxmox CT/hypervisor environment and all deployed hardware/OS combinations.
- No FIPS claim until provider, algorithm, protocol, environment and application scope are independently qualified.


### P0.6.2 — ML-DSA-87 detached manifest signature primitive (2026-12-05)

**Implemented on branch `security/mldsa87-manifest-signing-clean`; draft PR #73.** Go-native FIPS 204 ML-DSA-87 signing and verification is added for purpose-bound detached signatures. The FIPS 204 context includes protocol version, purpose and key ID; verification pins the expected public key ID and purpose. Supported purposes are policy, instruction, update manifest and release manifest. Unit tests cover valid verification, payload modification, purpose/key-ID mismatch, unsupported algorithms/keys, malformed envelope data, non-canonical base64 and payload limits.

**Remaining:** canonical payload format, trusted-key registry and distribution, private-key custody, key rotation/revocation, replay/rollback protection, Server release/policy/instruction integration, Agent verification, HSM/KMS and production FIPS profile qualification. No artifact is considered signed/trusted until end-to-end integration is complete.

## Restricted enrollment implementation update — 2026-12-05

The active cross-repository branch `feat/restricted-bootstrap-enrollment` implements the first restricted bootstrap slice: deployment-supplied shared bearer credential, fail-closed behavior when unset, audit of rejected attempts, bounded device-fact validation, and automatic approved-device creation with a transactional audit event. The Agent consumes the shared credential from a temporary environment variable and does not persist it. This is an interim HTTPS bootstrap implementation only; the approved NATS bootstrap exchange, per-device broker permissions, credential rotation/abuse controls, proof-of-possession and retirement of the pending/Approve compatibility route remain outstanding. Do not describe this slice as production-qualified or as completion of DEC-053 enrollment.


## Dedicated Agent API mTLS activation — implementation in progress (2026-12-06)

Server branch `feature/activate-dedicated-agent-mtls-listener` adds a Setup-controlled activation path for the already implemented dedicated Agent API listener:

- Setup PKI provisions the dedicated `agent` internal-service server identity with one exact DNS SAN and target-held private key.
- Activation requires the exact installed leaf fingerprint and a current internal CA CRL; listener address is validated as a separate non-port-80 HTTPS endpoint.
- The target helper writes only the protected Euryphos environment settings, creates a root-only recovery journal, restarts the Server, checks API health, then proves a TLS 1.3 P-384 + ML-KEM-1024 mTLS handshake with an ephemeral CA-issued device certificate.
- Setup exposes explicit activate/recover controls. The systemd pre-start guard restores the prior environment if an activation is interrupted before its committed listener settings are applied.
- Failure after restart triggers rollback to the exact prior environment and service state; incomplete rollback retains the recovery journal.

**Not yet production-qualified:** fresh Server CI must pass, followed by Debian 13 / Proxmox CT target qualification. This is a dedicated mTLS HTTPS API listener, not Agent NATS WSS. The persistent Agent WSS transport, per-device NATS permissions and NATS bootstrap request/reply remain separate work.

## Loopback NATS WSS listener foundation — 2026-12-06

Server branch `feature/server-nats-wss-listener-foundation` adds a separate loopback-only NATS WebSocket listener at `127.0.0.1:4223`, alongside native Master-to-NATS on `127.0.0.1:4222`. It reuses the dedicated NATS server certificate/trust, requires client-certificate mapping, TLS 1.3 and P-384 + ML-KEM-1024 only. The current static ACL is unchanged and still permits only the Master health-probe subject. SELinux now accounts for both loopback ports.

Pinned NATS 2.15.3 integration now performs a real WSS Upgrade/NATS protocol handshake, mTLS client authentication, authorized health probe and negotiated hybrid TLS assertion. Full Server workflow run [47683573564](https://github.com/gitarman94/Euryphos/actions/runs/47683573564) passed, including Go tests/vet, SELinux/deployment checks, release packaging, native NATS + WSS integration, builds and FOSS SBOM/license/vulnerability checks.

**This is not Agent transport completion.** Agent bootstrap auth-callout, restricted per-session reply permissions, device certificate authentication/subject ACLs, durable business message flows and external WSS exposure remain outstanding. The Agent-side WSS client primitive is merged in Euryphos-Agent PR #23; the runtime remains on transitional HTTPS polling. Continue with the Server NATS auth-callout and device-scoped authorization increment, then cross-repository enrollment and durable delivery integration. Keep the WSS listener loopback-only until a DNS-SAN server identity and external routing policy have been provisioned and qualified.


## 2026-12-08 — group and administrator audit correctness follow-ups

- **Group membership counts:** the group-list aggregate counts only non-merged device rows, matching the group-member detail endpoint. Historical membership rows for merged devices remain available for history and are excluded from the current member count.
- **Dynamic group rule validation:** whitespace-only values are invalid. Trimming is used only to detect an empty rule value; it does not silently rewrite the stored comparison value.
- **Administrator self-disable audit:** capture the authenticated actor ID before revoking the target's sessions so a self-disable success event retains the acting administrator identity.
- Regression coverage verifies merged-device exclusion in both group views, rejection of whitespace-only rule values, and cookie/CSRF-authenticated self-disable audit attribution.
- No SQLite schema or public API response-shape change is intended. Server PR #105 merged these correctness fixes as af58c15cce2d8a20d4696599df011e29dabfe438. Its live-enrollment run [#48079410829](https://github.com/gitarman94/Euryphos/actions/runs/48079410829) and validation/supply-chain run [#48079410743](https://github.com/gitarman94/Euryphos/actions/runs/48079410743) passed.


## 2026-12-08 — staged certificate renewal policy follow-up

- Server PR #50 is merged: authenticated endpoint mTLS renewal can stage a replacement certificate without replacing/revoking the active identity.
- Server issue #106 is open: reconcile the hard-coded 30-day handler window with owner-approved DEC-003 (90-day default, customer-configurable renewal eligibility and 365-day default leaf lifetime).
- Agent issue #47 is open: implement local staged key/CSR/certificate persistence, mTLS-only request, rotation ID/idempotent retry/recovery and active-identity preservation on current Agent main. Do not merge stale Agent PR #11.
- No activation/cutover or revocation is included in these staging milestones.

## Current work queue reconciliation — 2026-12-08

This section supersedes earlier checkpoint bullets that said signed expiry had not reached nextJob/Agent acceptance, or that the Server group/audit correction branch still needed CI. The current main state is as follows.

### Completed issue scopes

- **P3.1.1a restricted NATS enrollment — complete:** issue [#53](https://github.com/gitarman94/Euryphos/issues/53) closed after the Server/Agent bootstrap, session-bound response isolation, UUID-bound certificate issuance, device-certificate authentication and per-device authorization were merged and live-tested.
- **P1.6.4.5 CRL primitives — complete:** issue [#26](https://github.com/gitarman94/Euryphos/issues/26) closed after Server PR #27 and its CRL generation/validation tests passed. This was explicitly a primitive-only milestone, not the complete CRL runtime lifecycle.
- **Server PR #105 correctness corrections — merged:** group summaries exclude merged devices, whitespace-only dynamic rules are rejected, and self-disable audit events retain the actor identity. Live-enrollment, validation and supply-chain workflows passed.

### Open tracked issues

- **#95 P0.3.1 — paired delivery-expiry qualification:** implementation is merged in Server #104 and Agent #43/#44. Remaining: actual paired tests at/before/after deadline; accepted-before-expiry recovery after lost acknowledgement/restart; unaccepted late-claim rejection; duplicate/stale broker redelivery; signer rotation/revocation and audit outcomes.
- **#96 P0.3.2 — Setup signer lifecycle and trust freshness:** protected custody, root-only initialization, audited registry, mTLS trust distribution, Agent encrypted trust sync, manifest signer and Agent claim verifier are implemented. Remaining: Setup registration/activation workflow, rotation/revocation and restart qualification, and owner decision for maximum offline trust age.
- **#106 certificate-renewal policy:** reconcile the hard-coded 30-day staged-renewal window with DEC-003's customer-configurable 90-day default and 365-day leaf-lifetime default. Agent #47 depends on this.
- **#22 Master NATS activation:** implementation, systemd recovery guard and qualification harness are merged; actual disposable Debian 13/systemd CT qualification and reboot/SSH/Setup-interruption failure injection remain.
- **#54 common group targeting:** one target-resolution model for direct devices/static groups/dynamic groups across policies, information questions and actions/tasks remains unimplemented.
- **#107 CRL runtime lifecycle:** protected CRL storage/distribution, runtime enforcement, freshness policy and real-host recovery qualification remain beyond completed issue #26.

### Other Agent and product follow-ups

- Agent #47: staged replacement key/CSR/certificate persistence through device mTLS, idempotent retry and active-identity preservation; do not activate/cut over automatically.
- Agent #48: change unknown interrupted execution from failed to indeterminate only after confirming the paired Server result contract; never replay uncertain work.
- P0.4 first-class Instructions/Tasks/Actions/Policies, P3.1.1e logical policy/check-in synchronization, P3.1.1f load/failure/scale qualification, general policy/update/release signature integration, final XML Agent configuration, public WSS routing, and Debian 13/Proxmox clean-install/upgrade/recovery remain later work.

Both repositories currently pin Go 1.27.4, the latest published Go 1.27 point release as of 2026-12-08 (official Go release history: https://go.dev/doc/devel/release). This does not establish FIPS/CNSA compliance.
