# Euryphos — Pending Work Queue

**Status date:** 2026-12-23

**Purpose:** This document contains only unfinished work. It is not a progress report, implementation inventory or CI diary. Completed tasks are removed from this queue; durable evidence belongs on the owning GitHub issue/PR. The current repository snapshot and the one next action belong in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md).

**Required reading:** [AGENTS.md](../AGENTS.md), [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md), then the owning issue/PR and referenced architecture document. At the beginning of every session, verify GitHub's live branch and PR state before selecting the first pending task.

## Execution rules

Every task must state: **Next action**, **Missing**, **Dependencies/owner**, **Relevant locations**, **Validation**, **Acceptance evidence**, and **Next task**. Do not add completed/implemented lists, historical CI runs, past commit narratives or status tables. Remove a task once its acceptance criteria are met. Do not ask the owner to repeat documented requirements. Do not advance a dependent phase to work around a blocker.

---

## 0. First installer and Server product test — P0-A alpha

**Next action:** Run the current source-pinned Workstation Setup candidate through the owner workstation check (W1), then install Euryphos on one disposable full Debian 13/systemd Server and complete issue #22. The exact-source candidate is available from [current-main push run #51321058327](https://github.com/gitarman94/Euryphos/actions/runs/51321058327), artifact [#17658446350](https://github.com/gitarman94/Euryphos/actions/runs/51321058327/artifacts/17658446350). It pins Setup to source `486fbd2bd96d8acdd409700833408a78cf036236`; GitHub's artifact ZIP SHA-256 is `0d455650bf98f935945bdbdcf84b68db9b37cccd8737054e613055a5ac06ad4d`. The candidate is unsigned and for disposable alpha only.

**Missing:** Current-main Go/supply-chain, Setup browser-trust, hybrid/composite SSH, seven prerequisite-image and Debian 13/systemd container installer jobs passed in [run #51321058327](https://github.com/gitarman94/Euryphos/actions/runs/51321058327); paired NATS passed in [#51321058588](https://github.com/gitarman94/Euryphos/actions/runs/51321058588). These are CI/container results. No owner workstation trust lifecycle or full-system Debian 13 VM/bare-metal install, activation, failure recovery and actual reboot evidence has been recorded. The earlier artifact `17453811376` / source `fb829a5a` is superseded because main later corrected numeric NATS/Master listener-port validation.

**Dependencies/owner:** Owner Linux amd64 workstation and disposable full Debian 13/systemd VM or bare-metal host with SELinux Enforcing, snapshot and console recovery. Use only the exact artifact above and its internal `SHA256SUMS`. Do not test on production. The Agent DEC-086 license disposition and independent source reviews are not prerequisites to the Server-only installer test; they apply at the later accepted-Agent-package and release/integration stages.

**Relevant locations:** [Alpha Test Plan](ALPHA_TEST_PLAN.md), [Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md), [Server #22](https://github.com/gitarman94/Euryphos/issues/22), and the artifact/run links above.

**Validation:** Follow Alpha Test Plan order W1 → full Server #22. Verify the original ZIP digest and internal hashes, run Setup's Linux help, check temporary browser-root fingerprint/import/removal and Setup restart/reconnect; then perform the actual Master + local SQLite + co-located NATS install, activation/readiness, negative/failure/rollback/interruption, SSH-loss/read-only recovery, service restart and actual reboot matrix. Keep NATS native TCP loopback-only and Agent WSS on the selected local IPv4/TCP 443. Do not begin Agent #53 until #22 is accepted.

**Acceptance evidence:** W1 records actual workstation/browser, source pin, trust import/removal and Setup restart/reconnect. #22 records exact VM/bare-metal image/source, SELinux Enforcing, complete install/activation/failure/recovery matrix and actual reboot. CI is not substituted for either host record.

**Next:** After #22 passes, resolve the Agent DEC-086 package gate and execute one separate-host Agent, then five separate Agents, under #53. Independent reviews remain post-alpha/pre-production gates, not prerequisites to W1 or #22.

---

# 1. P0-A — Run and qualify the installer/product alpha

The required sequence is owner workstation trust/restart (W1) → full Debian 13/systemd/SELinux-Enforcing Server #22 → one, then five separate Linux Agents #53 → independent source review → production runbook approval. The exact-main Setup candidate and CI evidence are recorded in Task 0. Do not put Agent license findings or independent reviews ahead of W1/#22; those gate an accepted Agent package, candidate-source integration and later production use. Do not start #53 before complete #22 acceptance. Direct WSS implementation is integrated; this queue requests actual installer/product qualification, not another broker. Follow [ALPHA_TEST_PLAN.md](ALPHA_TEST_PLAN.md).

## 1.1 Owner-workstation Setup trust and restart/reconnect

**Next action:** Run Setup trust lifecycle on the actual owner Linux amd64 workstation/browser with the exact-main candidate in Task 0 / [Alpha Test Plan](ALPHA_TEST_PLAN.md).

**Missing:** No owner-workstation record exists. Headless Chromium CI does not prove the real browser/OS trust manager, local PEM cleanup, SSH agent or restart behavior.

**Validation:** Import only temporary public Setup root after matching DER SHA-256 fingerprint; verify TLS 1.3 hybrid/ML-DSA; verify loopback-only listener; test PEM cleanup on normal and forced exit; remove trust entry and verify it no longer validates; connect to disposable Debian 13 using approved hybrid/composite SSH and exact host fingerprint; interrupt/restart Setup in initial-CRL journal flow; verify fresh proof rotation, no bearer persistence, same-host/account/fingerprint reconnect, correct reconciliation and no blind install replay.

**Dependencies/owner:** Merged PR #192 and exact-source Setup candidate; actual owner workstation/browser; disposable target for the restart/reconnect portion. Independent review and production runbook approval are not alpha prerequisites.

**Acceptance evidence:** Redacted OS/browser versions, Setup binary/source SHA, fingerprints, trust import/removal, restart/reconnect logs and pass/fail record on owning issue.

**Next:** Full-system Server qualification #22.

**Relevant locations:** Server #22, `cmd/euryphos-setup/{main,ssh,initial_install_recovery}.go`, initial-CRL audit journal/workflow, runbook §4/owner-workstation acceptance and alpha rows W1/W2.

## 1.2 Full-system Server qualification — issue #22

**Next action:** Immediately after W1, execute the approved server-only runbook using the Task 0 source-pinned candidate on one disposable **full Debian 13 systemd VM or bare-metal host** with SELinux Enforcing. This is the first owner test target: Master + local SQLite + mandatory co-located NATS, without a separate Agent. Containers, Proxmox LXC and isolated systemd fixtures are not substitutes.

**Missing:** No full-system target evidence for installed service accounts/permissions, SELinux labels/AVCs, real listener/network behavior, persistent state across reboot and full transaction recovery.

**Dependencies/owner:** Owner-workstation alpha acceptance in Task 1.1; current owner-authorized runbook; disposable VM/bare metal with snapshot/console recovery and package/GitHub access. Independent review and production runbook approval remain release/production gates, not prerequisites to this alpha. Host executor must inspect SELinux, systemd, firewall, DNS and filesystem state.

**Relevant locations:** Server #22, `scripts/install.sh`, `cmd/euryphos-setup`, `cmd/euryphos-pki`, `deploy`, runbook §§5–6.7 and alpha rows S1–S3.

**Validation:** Execute every row below and the exact read-only preflight/evidence commands in [ALPHA_TEST_PLAN.md](ALPHA_TEST_PLAN.md); dangerous injections only on the owner's disposable snapshot with console recovery.
1. Record image, kernel, architecture, disk/resources, `getenforce`, package versions, systemd and OpenSSH. Require Enforcing; never use permissive mode.
2. Validate TCP4 host addressing, Master HTTPS, local native NATS connectivity on loopback:4222, direct NATS WSS binding to the selected local ingress IPv4:443, and Master/NATS IP:port separation. This #22 stage proves the Server's install/activation path; separate-host Agent reachability, DNS/firewall and NATS-only enrollment are qualified next under #53. The direct WSS binding code is already implemented in PR #192; do not add another broker server or expose native TCP 4222.
3. Run Setup over verified hybrid/composite SSH. Install Master + local SQLite + mandatory NATS. Verify source/installer digests, service accounts, protected files/keys, manifest, signed initial CRL #1 and SELinux contexts.
4. Activate NATS/Master mTLS only after exact fingerprint confirmation. Verify real listener TLS 1.3 hybrid group, authorized mTLS/ACL probe, `/api/ready` and `messaging=nats-mtls`. First-admin creation must stay blocked until readiness.
5. Inject unavailable broker, wrong fingerprints, failed mTLS/ACL, service restart failure and transaction interruption. Verify exact prior state restoration, protected pending journals, incomplete-rollback startup block and no early first administrator.
6. Drop actual Setup-to-OpenSSH TCP session during install. Verify durable `needs_inspection`, no blind replay, active-installer inspection refusal, exact-host-key reconnect and read-only inspection before further action.
7. Reboot with valid pending journal and separately malformed/insecure journal; verify recovery/fail-closed behavior. Perform actual reboot after successful install; verify services, NATS/Master readiness, SQLite integrity, certs/CRL, audit and primary admin.
8. Preserve redacted commands/logs, journals, SELinux AVCs, listener/TLS probes, before/after service state, rollback and reboot evidence.

**Acceptance evidence:** #22 records exact host/image/source SHA, completed matrix, SELinux Enforcing, all failure/recovery results and actual reboot/recovery. Independent maintainer reviews evidence. Container CI cannot close #22.

**Next:** After #22 host acceptance, qualify the direct NATS WSS listener already implemented in PR #192 from a separate Agent host under #53. Use one Server with co-located Master/SQLite/NATS; validate one Agent, then five Agents against that same broker. Full distributed/HA work in #171 is not a prerequisite.

## 1.3 Agent enrollment and public WSS qualification — issue #53

**Next action:** After #22's Server activation/host gate passes, install one Agent on a separate disposable Linux host and prove direct outbound WSS to the NATS listener configured by the merged Setup implementation. Then expand the same Server/NATS deployment to five separate Agents.

**Required topology:** Qualify the existing single co-located broker with exact DNS/loopback/ingress SANs, WSS on the selected locally assigned IPv4:443, no Master same-IP:443 collision and native NATS TLS on loopback only. Do not add a remote broker or bypass Setup.

**Missing:** Real full-system Server install/activation, external DNS/firewall/routing and separate-host Agent package/enrollment qualification. Existing live Server/Agent CI uses a loopback WSS fixture and does not prove the production interface path.

**Dependencies/owner:** #22 accepted full-system Server evidence; direct WSS code from PR #192; DNS A record and firewall/routing; separate Agent test host(s); Agent installer/operator access; an exact-source Agent package that passes the required DEC-086 license gate. Agent PR #97 corrects SBOM discovery but intentionally exposes 27 denied and four unlicensed modules; that disposition is required before accepting the Agent package for #53, not before Server W1/#22.

**Validation:** Source-pinned standard install using current restricted shared bootstrap credential and hidden prompt; it is reusable, not an approved one-time design. Agent creates private key locally; Server assigns UUID/cert; outbound per-device NATS WSS/TLS TCP 443; per-device ACL; wrong bootstrap credential and copied/cross-device identity rejection; retry/duplicate/disconnect/restart/renewal/revocation recovery; no Agent SSH or HTTPS fallback. Proxmox LXC and AWS/Azure Debian VM results are separate target classes.

**Acceptance evidence:** #53 includes package/host identity, exact Server/Agent SHAs, WSS/TLS negotiation, enrollment/audit records, negative/retry/recovery outcomes and connectivity from outside Server host.

**Relevant locations:** Server #53/#22, Agent `scripts/{install,test-installer}.sh`, `cmd/euryphos-agent/{nats_enrollment,nats_transport}.go`; runbook §7 and alpha A1/A5. Select an exact-source policy-accepted Agent package before execution; no moving-main download or dirty #86 binary.

**Following task:** Alpha feedback, then independent #190/#192 source review and production runbook approval; PQC gates remain separate.


## 1.4 Independent maintainer review of PR #190 and PR #192

**Next action:** Deferred until after the first alpha feedback cycle. Independently review the merged #190 security/transport changes and the merged #192 installer/PKI/recovery changes at their exact merge/source SHAs before any release or production use. This review is not a prerequisite for merging the CI-green development candidate or running the owner-authorized disposable alpha.

**Missing:** No independent review is recorded. This does not block integration merge or owner-directed alpha. Complete it before release/production approval; do not self-approve or infer approval from green CI.

**Review scope:** #190 TLS 1.3/hybrid PQC enforcement, TLS consumer inventory, OpenSSH hybrid KEX/composite host-user signature restrictions and downgrade rejection, plus direct NATS WSS ingress identity/bind validation and numeric Master/NATS IP:port collision checks. #192 installer lock/mutation, package bootstrap, SSH host-key verification, source/installer digest pinning, privileged PKI proof custody/redemption, initial-CRL journal, restart/replay/tamper behavior, bearer framing/tmpfs storage, activation/rollback, active-installer inspection/recovery and clean-source Setup build provenance.

**Dependencies/owner:** Independent Server maintainer with repository access; owner must arrange review after the first alpha feedback cycle and before release/production use. This review does not block W1 or #22. Do not invent a reviewer.

**Relevant locations:** Merged #190/#192 source; Agent [#90](https://github.com/gitarman94/Euryphos-Agent/pull/90), [#91](https://github.com/gitarman94/Euryphos-Agent/pull/91), [#97](https://github.com/gitarman94/Euryphos-Agent/pull/97); Server [#196](https://github.com/gitarman94/Euryphos/pull/196), [#197](https://github.com/gitarman94/Euryphos/pull/197); [ALPHA_TEST_PLAN.md](ALPHA_TEST_PLAN.md), [INSTALLER_OPERATOR_RUNBOOK.md](INSTALLER_OPERATOR_RUNBOOK.md) and [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md). The Task 0 / W1 → #22 → #53 sequence is now canonical on main; do not reopen #195 or move independent review ahead of initial alpha.

**Validation:** Review exact merged source and retained tests/vet, builds, clean-source Setup, supply-chain, hybrid/composite SSH, installer locking, Debian 13/systemd install/readiness and SSH-loss/recovery evidence. Revalidate any changed source; hosted CI/container results cannot qualify the owner workstation or full-system host.

**Acceptance evidence:** Independent GitHub reviews of the merged #190/#192 source SHAs, resolution of review findings, explicit release/production approval, and retained exact-head validation/candidate provenance.

**Following task:** Independent production runbook approval after review findings are resolved; neither closes PQC or release gates.

## 1.5 Independent approval of the installer operator runbook

**Next action:** Deferred until after alpha. The runbook is now explicitly scoped for disposable alpha use; independent review and approval remain required before production operation.

**Missing:** Independent runbook review/approval is still outstanding for production use. Alpha testing is limited by the disposable-host scope and stop conditions in docs/ALPHA_TEST_PLAN.md.

**Dependencies/owner:** Independent maintainer and owner approval register, before release/production use. This review does not block integration merge or the documented disposable alpha.

**Validation:** Check every command/path against exact source; ensure no trust bypass, SELinux relaxation, installer-lock bypass or recovery-journal deletion.

**Acceptance evidence:** Before production, explicit approval must be recorded on PR #192 and the runbook approval register updated with reviewer/date/commit/scope. Do not call this alpha candidate production-approved.

**Following task:** Complete remaining security/platform/release acceptance after explicit runbook approval; no production use inferred.

**Relevant locations:** Server #192 and `docs/INSTALLER_OPERATOR_RUNBOOK.md` approval register; deferred until after alpha. Do not reset this task's position ahead of host work.


---

# 2. Security and transport work

## 2.1 PQC Gate 0 — Server issue #183

**Next action:** Complete cross-repository trust/TLS/SSH consumer inventory and resolve source-level gaps before installed-host Gate 0.

**Missing:** Reviewed inventory of TLS consumers/termination points, trust stores/system roots, MITM behavior, providers/runtimes, classical dependencies and approved exceptions.

**Dependencies/owner:** P0-A reviewed install candidate and host path; security/cryptographic reviewer; [CRYPTO_TRANSPORT_PROFILE.md](CRYPTO_TRANSPORT_PROFILE.md); Server #183 and Agent repository.

**Work:** Inventory Server UI/API, Setup local browser TLS, Master-to-NATS, Agent-to-NATS WSS, private server links, Setup SSH, package/update signing, PKI/CRL/recovery. Define direct-connection trust so unapproved enterprise roots/proxies cannot impersonate Server/NATS. Add wrong-SAN, unknown/substituted/expired/revoked and unapproved-termination tests. Verify TLS 1.3 approved hybrid group on every Euryphos TLS leg, including private links; reject TLS 1.2/classical-only/downgrade/fallback. Verify SSH KEX `mlkem768x25519-sha256` and composite `ssh-mldsa44-ed25519` signatures on supported endpoints. Record classical identity/signature dependencies; no live CA/device/NKEY/JWT/XKey migration without reviewed interoperability/rollback. Keep optional enterprise inspection disabled unless two-leg hybrid TLS, upstream identity, device-mTLS binding, scope/revocation/audit are approved.

**Relevant locations:** #183/#107; Server `docs/CRYPTO_TRANSPORT_PROFILE.md`, `internal/natsclient`, `cmd/euryphos-setup/ssh.go`, PKI/release paths and `scripts/qualify-pqc-gate0-debian13.sh`; Agent transport/identity/state and manifests.

**Validation:** Both readonly suites/vet and existing TLS/SSH negatives; on the qualified disposable host execute the profile's collector with all four explicit deployment inputs and `--restart`, then separately record reboot, external reachability, extracted-binary provenance and owner dispositions. Collector read-only exit 2 is NOT QUALIFIED; CI/collector cannot replace missing host rows.

**Acceptance evidence:** Reviewed inventory, negative source tests, runtime/provider results, workstation/host evidence and named/time-limited exception register. No FIPS/NIST/FedRAMP/CNSA 2.0 claims without separate validation/authorization.

**Next:** Gate 1 installed NATS WSS proof.

## 2.2 PQC Gate 1 — installed NATS WSS hybrid proof

**Next action:** Review/port paired Server #185 / Agent #81 negotiated-state inspection and safe connect/reconnect diagnostics against current main and the separate runtime permission patch. Source work is independent; installed Gate 1 acceptance waits for its entry gates.

**Missing:** Installed-host negotiation/downgrade, reconnect, restart, rotation/renewal/CRL and Windows/Linux performance evidence.

**Dependencies/owner:** Server/Agent transport maintainers for paired source work; security reviewer and host owner for Gate 1 acceptance after Gate 0, #22 and #53. Do not declare Gate 1 entered from a source-only diagnostic patch.

**Relevant locations:** Server `internal/natsclient/client{,_test}.go`, `.github/workflows/nats-agent-server-e2e.yml`; Agent `cmd/euryphos-agent/nats_transport{,_test}.go`. Replace old paired workflow pin only with a newly reviewed exact Agent SHA.

**Validation:** Capture TLS version/group/peer/SAN/chain/auth; reject classical-only/TLS1.2; test reconnect, service restart, staged rotation, CRL update/revocation and reconnect-storm performance.

**Acceptance evidence:** Reproducible records from exact installed binaries/platforms, with no downgrade or alternate HTTP transport.

**Following task:** Reviewed PQ identity/key-store/signing design, not an automatic live identity migration.

## 2.3 NATS-only transport cleanup — Server issue #173

**Next action:** Continue the existing paired Server #194 / Agent #87 retirement scopes. Reconcile current main and the separate runtime/heartbeat/CRL-negative patches before removing only proven-unused HTTP code; do not create competing cleanup PRs.

**Missing:** Legacy Agent `ServerURL`/`AgentAPIURL`, HTTP request/client compatibility, installer/config remnants; Server device-mTLS listener/routes pending shared-handler caller audit.

**Dependencies/owner:** Server and Agent maintainers; paired source audit and separately authorized integration. NATS WSS remains sole Agent management transport. Reconcile Server #181 and Agent #78 tests before deleting their old fixtures.

**Relevant locations:** Server #194 `cmd/euryphos-server/{main,device_mtls,device_revocation_material,nats_auth}.go`, `cmd/euryphos-pki/retire_legacy_agent_config.go`, Setup/deploy/workflows; Agent #87 `main.go`, `device_transport.go`, `cycle_test.go`, `state_journal_test.go`, `scripts/{install,check-nats-only-transport}.sh`. See [source reconciliation](LOCAL_SCOPE_RECONCILIATION.md) for retained/shared-handler boundaries.

**Validation:** Search callers both repos; add route-absence/config-migration/no-HTTP-attempt/reconnect regressions; Go tests/vet, cross-builds, live pinned-NATS integration.

**Acceptance evidence:** Paired PRs, caller audit, route/compatibility absence tests and live integration.

**Following task:** Reconcile trust inventory #183 and qualify the accepted pair on hosts; #173 stays open until acceptance.

## 2.4 CRL freshness and established-session enforcement — issue #107

**Next action:** Obtain independent source review and integrate the fully CI-validated certificate-expiry guard in Server PR #201 only after that review. Then implement and test confirmed-CRL-revocation termination across every applicable active Server and Agent NATS session. Implement freshness-deadline termination only after the owner approves the Server-side maximum age and refresh cadence. Do not add numeric freshness settings by assumption.

**Owner-confirmed behavior — do not re-ask or reinterpret:**
- A valid, signature-verified CRL that lists the certificate serial confirms revocation: immediately terminate every active session authenticated by that certificate and deny new authentication/reconnection.
- An expired certificate is immediately untrusted: terminate active sessions and deny reconnection, audited separately from CRL-confirmed revocation.
- When the configured maximum age of successfully verified revocation information is exceeded, disconnect active sessions and deny new connections until current valid revocation information is obtained and verified.
- CRL retrieval/validation failure is not proof of revocation. Emit structured warning/audit state; do not relabel the certificate as revoked.
- The proposed 24-hour maximum / 15-minute refresh interval was not approved. The blanket 24-hour Agent-side cutoff was expressly rejected because it can strand long-offline devices. Preserve the independent restricted recovery path required by #182.

**Merged implementation and regression baseline:**
- Server #196 is merged to `main` as `c8305e5db9830168bed95f25272a5a0e18a38a08`; it validates Master/auth-responder CRL material and adds production disk-backed Master-authentication coverage plus consumer negatives.
- The protected CRL serialization increment from stacked #197 is integrated to `main` through PR #198, merge `5108ee591e089a68365c4fae1a2bf7b2cfa3d459`. It serializes protected CRL publication, preserves monotonic CRL numbers under concurrent writers, and adds adversarial lock-file tests plus revoked-Master new-session denial.
- Agent #89 is merged to Agent `main` as `e40ecf90b2b3db5c8f85777b77c147ce6eea3b5d`; this is test-only broker CRL regression coverage, not Agent runtime/session termination code.

**2026-12-23 progress — certificate expiry, exact-head CI and broker revocation investigation:**
- Draft Server [PR #201](https://github.com/gitarman94/Euryphos/pull/201) caps certificate-authenticated NATS user-JWT expiry at the earliest `NotAfter` in the TLS-verified client certificate chain, bounded by the existing configured JWT lifetime. Bootstrap-token sessions remain unchanged. Regression coverage covers Agent/device and Master identities plus the bootstrap boundary. This is an expiry control, not the whole #107 requirement.
- Exact PR head `22b8da3097f2ce17b139ade2b3b76cbe2bdd4309` passed both [push workflow #51360783556](https://github.com/gitarman94/Euryphos/actions/runs/51360783556) and [pull-request workflow #51360790231](https://github.com/gitarman94/Euryphos/actions/runs/51360790231). Both completed successfully, including Go tests/vet, supply-chain/SBOM/license/vulnerability checks, Server and PKI-helper builds, Linux release packaging, Setup source build/cross-compilation, ML-DSA TLS/Chromium trust lifecycle, OpenSSH 10.6p1 hybrid/composite interoperability, supported platform prerequisites, and Debian 13/systemd disposable integration (first install/ready gate, real Setup-over-SSH, and injected SSH-loss/read-only recovery). This is hosted disposable-system evidence, not owner workstation trust/restart or full owner-host #22 acceptance.
- The implementation/test code head `22b8da3097f2ce17b139ade2b3b76cbe2bdd4309` remains the source baseline; follow-on branch commits change only the handoff and backlog. Prior documentation-only head `07506adca80d778ab2943f7223e0de0804ff2a18` passed exact push [#51362487086](https://github.com/gitarman94/Euryphos/actions/runs/51362487086) and PR [#51362501259](https://github.com/gitarman94/Euryphos/actions/runs/51362501259), both successful. Subsequent docs-sync push [#51368950782](https://github.com/gitarman94/Euryphos/actions/runs/51368950782) and PR [#51368959073](https://github.com/gitarman94/Euryphos/actions/runs/51368959073) were in progress at 2026-12-23 15:28Z; do not count them as passes. This handoff/backlog-only refresh requires its own exact-head checks before integration.
- No submitted review or inline review thread is recorded for PR #201. The connected account is the PR author; independent review must be recorded by a separate reviewer. Keep the PR draft; do not self-approve or merge.
- Pinned NATS Server 2.15.3 supports server-directed `$SYS.REQ.SERVER.<server-id>.KICK` with a connection-ID payload. The repository pins `github.com/nats-io/jwt/v2 v2.8.3`; its signed auth-callout request carries `server_id.id` and `client_info.id` (`uint64`). This permits a future authorization path to record (broker server ID, connection ID, verified certificate serial and JWT expiry) at authentication time, potentially avoiding a `CONNZ` inventory query for sessions recorded by that registry. A complete design still has to define protected/durable and bounded registry storage, stale-record cleanup, rollout/restart reconciliation for sessions not in the registry, multi-node coverage, and least-privilege system-account KICK permissions.
- NATS `CONNZ` with authenticated details can return client tags and live client JWTs. It should not be treated as a default inventory mechanism; any fallback use requires explicit review of the exposed claims. The current generated Euryphos broker config has no system account and keeps `EURYPHOS_AUTH` as a dedicated auth-callout account. No system-account privilege expansion or runtime KICK implementation has been added.
- PR #201 remains draft pending independent source review. The CI pass does not close #107 or establish full active-session revocation.

**Missing:** Confirmed CRL revocation still does not terminate already-established certificate-authenticated sessions; the existing `RevokedMasterNewSession` regression proves denial of a new connection only. PR #201's certificate-expiry code and current documentation-synchronized head both pass exact-head CI, but the draft remains blocked on independent review. After review and integration, implement protected certificate-to-connection tracking and broker KICK enforcement. The numeric Server-side maximum CRL age and refresh cadence remain unapproved. Full disposable Debian 13/systemd CRL lifecycle qualification remains open.

**Dependencies/owner:** The owner is only needed for the numeric Server-side maximum age and refresh cadence. Session semantics above are already owner-confirmed in the 2026-12-11 clarification on #107. Implement revocation and expiry session termination without inventing freshness values; complete deadline-based enforcement after numeric approval. The disposable CRL qualification is post-implementation and on a disposable full-system host; do not run it on production.

**Relevant locations:** Server `internal/pki/protected_crl_linux{,_test}.go`, `cmd/euryphos-server/nats_auth.go`, `nats_crl_test.go`, `nats_pki_test.go`, `nats_e2e_test.go`, `internal/natsclient/{client,crl}_test.go`; Agent `cmd/euryphos-agent/nats_transport.go`, `device_revocation.go`, `nats_crl_test.go`; Server #107, #196, #198 and Agent #89. The superseded stacked Server #197 is not the main-branch integration reference; use #198.

**Validation:** Exact-head PR Go and live NATS runs passed for Server #196 [#51336246991](https://github.com/gitarman94/Euryphos/actions/runs/51336246991) / [#51336246959](https://github.com/gitarman94/Euryphos/actions/runs/51336246959) and the #197/#198 source tree [#51336267914](https://github.com/gitarman94/Euryphos/actions/runs/51336267914) / [#51336268005](https://github.com/gitarman94/Euryphos/actions/runs/51336268005). Native paired CRL diagnostic [#51336257866](https://github.com/gitarman94/Euryphos/actions/runs/51336257866) passed consumer negatives x10, production disk-backed Master auth, protected CRL writer concurrency/adversarial tests, full Server/Agent suites and vet, and pinned NATS 2.15.3 live tests. The current-main repeat at Server commit `1a4106f6045957c715b315ae8e1eb83e27021384`, using Agent source pin `e40ecf90b2b3db5c8f85777b77c147ce6eea3b5d`, also passed in [#51350187356](https://github.com/gitarman94/Euryphos/actions/runs/51350187356); the retained diagnostic artifact is [#17669662722](https://github.com/gitarman94/Euryphos/actions/runs/51350187356/artifacts/17669662722) (SHA-256 `14c26378a40f7ab45b5b094efaf7460b04002de5fab202433ab536e173c8c435`). These runs verify the recorded new-session and consumer regressions only; they do not prove confirmed-revocation active-session termination, approved numeric freshness policy or disposable-host qualification. PR #201 supplies certificate-expiry unit regression coverage; exact-head push/PR CI results are recorded above. Independent source review and the remaining revocation/host gates are still required. Add broker-level active-session disconnect/reconnect tests; use injected clocks for exact freshness boundaries only after its value is approved.

**Acceptance evidence:** Consumer-by-consumer source/test inventory; active-session termination and new-session denial at applicable boundaries; exact owner approval for numeric Server freshness settings; paired regression evidence; full disposable-host CRL lifecycle evidence. Do not count a new-session negative alone as proof of established-session termination.

**Following task:** After independent review and integration of PR #201, implement the protected, durable, bounded certificate-to-connection registry and separately privileged broker KICK path. Add auth/CRL race, stale-entry, Server restart, NATS node restart/connection-ID reuse, and multi-node termination regressions. Keep `EURYPHOS_AUTH` isolated; do not use `CONNZ` as the default inventory path. Implement freshness-deadline enforcement only after owner approval of the Server maximum age and refresh cadence. Then complete disposable full-system CRL lifecycle qualification. No CRL age or session policy is a prerequisite to the W1/#22 installer alpha.

## 2.5 Certificate Recovery Safe Mode — issue #182

**Next action:** Complete the recovery protocol/threat-model before implementing the recovery channel. The high-level behavior below is already owner-approved; only the mechanism and detailed authorization contract remain open.

**Approved behavior:** A revoked/expired Agent loses normal management authority but must not be permanently orphaned. It remains visible in inventory and enters persistent Recovery Mode; the recovery channel is separately authenticated and device-scoped; it permits only certificate replacement and narrowly scoped client recovery/update; it receives no policies, Jobs, general instructions or ordinary device work; normal authority resumes only after the replacement credential is installed/proved and the Agent successfully re-authenticates normally; operators can see/filter remediation status and audit failed recovery. Agent-to-Server transport remains NATS-only.

**Missing mechanism decisions:** Independent recovery credential/proof; OS/hardware protection and non-TPM fallback; credential rotation/revocation/emergency recovery; exact fixed-purpose action allowlist; authorization/session isolation; disabled/quarantined behavior; stale-CRL reporting and coordination with #107 freshness enforcement. Do not design these by assumption and do not reuse the revoked device certificate as sole recovery proof.

**Dependencies/owner:** Owner/security design and threat-model review. This is a separate later cross-repository feature, not a prerequisite to the first Server installer/product alpha or W1/#22.

**Validation after decision:** Separate recovery authentication; persistent Normal → Safe Mode → Recovery Pending → replacement credential installed/proved → Normal; no ordinary Jobs/policies in Safe Mode; replay/duplicate/race/restart/long-offline tests; protected Linux root/Windows SYSTEM storage and audit/UI visibility.

**Acceptance evidence:** Approved protocol and threat model, adversarial Server/Agent tests, native platform qualification and clear remediation visibility. No remote shell or policy/job bypass.

**Relevant locations:** Server #182/#107/#183, `cmd/euryphos-server/nats_auth.go`, device/certificate APIs and UI; Agent device identity/rotation, encrypted state and NATS dispatch.

**Following task:** Implement the first approved persistent-state/authorization slice only after the mechanism is approved.

# 3. Agent and product work

## 3.1 Agent software supply-chain license gate — Agent PR #86

**Next action:** Obtain explicit owner license disposition or approval/review of an isolated complete metadata-scanning design preserving exact module/version coverage. Use the per-pattern failure artifacts linked by [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md) to distinguish missing checksum metadata, readonly module updates and dependency-test imports absent from the selected root graph. Do not modify DEC-086, omit patterns or change selected dependencies to manufacture acceptance.

**Missing:** Complete real license reports and compliant scanner/toolchain validation or explicit owner disposition. Readonly expansion cannot resolve dependency tests outside the selected root graph or missing checksum/module metadata. Agent PR #86 remains open/draft with failed authoritative supply-chain checks; diagnostic branches cannot replace the gate.

**Unresolved license findings:** Both current scanner graphs contain ten MPL-2.0 dependencies and `howett.net/plist@v1.0.1` with BSD-2-Clause-Views. No new license allowance, package ignore or policy exception is approved. Keep diagnostic output outside the product source tree, scan the scanner dependencies as well as the Agent graph, and reject missing module/license results rather than counting partial reports as acceptance.

**Dependencies/owner:** Agent PR #86; owner license disposition or an independently validated, checksum/provenance-verified compliant scanner/toolchain. This item is not a prerequisite to Server W1/#22; a DEC-086-accepted Agent package is required before Agent #53.

**Execution constraint:** Use approved GitHub-hosted Ubuntu jobs with pinned Go/tools, fresh external output, explicit exits and retained failures. Do not install WSL or provision infrastructure. Preserve synchronized concurrent-output regressions and bounded timeouts. Tool-double results are not real scanner/license acceptance.

**Relevant locations:** Agent #86 and separate diagnostic scanner/pattern branches linked in the handoff; `scripts/evaluate-go-licenses.sh`, reporting/isolation regressions, `scripts/diagnostics/diagnose-module-patterns.sh` and `.github/workflows/native-diagnostics.yml`. Use exact-source manifests and fresh external output for any changed scanner design; do not reuse prior reports as current acceptance.

**Validation:** `python3 scripts/test-check-go-licenses-coverage.py`; `python3 scripts/test-go-licenses-module-patterns.py`; `bash scripts/test-ci-sbom.sh`; `bash scripts/test-evaluate-go-licenses-reporting.sh`; `bash scripts/test-evaluate-go-licenses-isolation.sh`; fresh evaluator and separate authoritative gate runs. Preserve exact Agent/per-scanner module/version parity; enforce unknown/unlicensed/denied packages failing closed; verify scanner checksums/provenance, vulnerability scans, builds and zero-package/incomplete-inventory rejection. Do not count `continue-on-error` diagnostics as policy acceptance.

**Acceptance evidence:** Clean compliant scan of the Agent product and selected scanner-tool dependencies, exact Agent SHA and retained SBOM/license/vulnerability reports; or explicit owner disposition recorded with scope and rationale. Do not add package ignores or copy Server license allowances.

**Following task:** Continue the first dependency-ready independent task; encrypted operational database work still requires schema/key and policy decisions and is not unblocked by scanner results alone.

## 3.1a Agent broker-CA runtime permission hardening — Agent PR #90

**Next action:** Obtain independent security review of [Agent PR #90](https://github.com/gitarman94/Euryphos-Agent/pull/90), covering Unix ownership and Windows owner/DACL trust boundaries, then reconcile its semantic overlap with #87 before separately authorized integration.

**Missing:** No independent review or accepted #87 overlap resolution is recorded. Exact-head automation is green; this is not installed-host acceptance or Windows device-mTLS qualification.

**Dependencies/owner:** Independent Agent security reviewer and explicit integration authorization. No policy/dependency changes. Preserve the broker-CA trust boundary and all platform permission files.

**Relevant locations:** Agent PR #90; `cmd/euryphos-agent/broker_ca_permissions_{unix,windows}{,_test}.go`, `nats_transport{,_test}.go`, `state_journal_test.go`, and focused Windows job in `.github/workflows/go.yml`. #87 has adjacent test/workflow overlap; #86 scanner work is independent.

**Validation:** Previous source-only head `eebe63c4cf4b148136888aaf69b114a12226a507` passed all 6/6 checks: Go tests, real pinned-NATS bootstrap, vet, Linux build, Windows/macOS cross-builds, release package, Windows broker trust DACL/missing-key regression, Windows process-tree and supply-chain checks [PR run 51134242063](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51134242063) / [push run 51134234356](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51134234356). The current documentation/workflow head `0239653895c11f421901c11c08808fcabdbb7b10` also passed fresh exact-head PR Go validation [51196476005](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51196476005), push Go validation [51196465992](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51196465992), and push/PR actionlint [51196465986](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51196465986) / [51196475897](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51196475897). Unix validation requires owner to be root or the effective Agent UID, rejects unverifiable owner metadata and retains group/world-writable rejection.

**Acceptance evidence:** Independent review of Unix owner trust (root/effective service UID), Windows opened-handle identity, trusted reader/SYSTEM/Administrators owners, explicit/inherited ACE rejection, null/missing DACL behavior, and no state-key/database mutation; reviewed #87 overlap resolution; preserve exact-head green checks. CI is not installed-host acceptance.

**Following task:** Integrate only after independent review and explicit authorization; retain #22/#53 host qualification and Gate 0 requirements unchanged.

## 3.1b Agent NATS heartbeat test synchronization — Agent PR #91

**Next action:** Obtain Agent test-maintainer review of [Agent PR #91](https://github.com/gitarman94/Euryphos-Agent/pull/91) and reconcile its `cycle_test.go` change with #87 before separately authorized integration. Keep this test-only and separate from PR #90.

**Missing:** No independent test-maintainer review or accepted #87 overlap resolution is recorded. Exact-head CI is complete and green; no production runtime behavior is changed.

**Dependencies/owner:** Agent test maintainer and explicit integration authorization. Preserve two delivered heartbeats, pending/claim identity, increasing sequence, NATS-only behavior, no HTTP, bounded timeout and worker join.

**Relevant locations:** Agent PR #91; `cmd/euryphos-agent/cycle_test.go:TestJobHeartbeatRenewsDeviceAndRunningClaimOverNATSOnly` and `cmd/euryphos-agent/main.go:startJobHeartbeat`; #87 has overlapping test changes.

**Validation:** Exact-head #91 passed all 6/6 checks on `2ca9699a8e3e366b83e9edf4344bf9473f26029b`: Go validation/tests, real pinned-NATS bootstrap, vet, Linux build, Windows/macOS cross-build, release-package checks, Windows process-tree and supply-chain. Runs [51132825992](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51132825992) and [51132798072](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51132798072). Native Linux heartbeat x100/full-suite/vet also passed on heartbeat-only and combined diagnostic heads [51093184086](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093184086) and [51093203723](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093203723).

**Acceptance evidence:** Independent test-maintainer review, documented #87 overlap resolution, exact-head green checks, and preserved assertions for two delivered heartbeats, claim/pending identity, sequence advancement and no HTTP fallback. No production behavior or host qualification is claimed.

**Following task:** Integrate as a separate test-only change after review, then rerun the paired #87 cleanup regression without combining approval gates.

## 3.2 Agent encrypted operational database

**Next action:** Specify schema/persistence for operational data that must survive disconnect/restart, then implement a bounded slice.

**Missing:** Normalized policy/evaluation tables, Question/query answers, command/task output, inventory changes, acknowledgements, pending transmissions and durable results in Agent encrypted local SQLite. Install XML config is separate; XML schema/migration from JSON remains undecided.

**Dependencies/owner:** Encryption/key design, schema migration and approved policy semantics. Do not choose a policy runtime here.

**Validation:** Atomic/crash-safe writes, corruption, restart/reboot, migration, key rotation/recovery, disk bounds, Linux/Windows key protection and no duplicate result delivery.

**Acceptance evidence:** Cross-platform tests and disposable-host evidence; document root/SYSTEM trust boundary.

**Relevant locations:** Agent `internal/agentstate/journal.go`, `cmd/euryphos-agent/{state_journal,state_key_unix,state_key_windows,policy_sync}.go`; Server policy/Question/Job contracts. New schema files follow the approved design.

**Following task:** Inventory/result persistence and retry reconciliation, only after schema/key/semantics approval.

## 3.3 Inventory and logical check-in

**Next action:** Define default device-information payload and change-notification contract, then implement next NATS event/consumer slice.

**Missing:** Broad OS-specific facts, core-field change events, certificate renewal status, queued-result reconciliation, event sources and durable result persistence.

**Dependencies/owner:** Approved field/freshness definitions and Agent NATS contract. Keep installed software/performance outside core device row.

**Validation:** Schema/privacy, bounded payloads, event dedupe/replay, reconnect delivery, Linux/Windows fact-source tests.

**Acceptance evidence:** Real records and freshness/change timestamps; not mock-only.

**Relevant locations:** Agent `cmd/euryphos-agent/{main,nats_inventory}.go`, OS fact collectors and journal; Server `cmd/euryphos-server/{inventory,nats_inventory}.go` and schema migrations.

**Following task:** Approved typed Question/event increment and logical check-in integration.

## 3.4 Policy language, evaluator and execution context

**Next action:** Obtain owner decisions before implementing code execution or policy enforcement.

**Missing decisions:** Language/runtime, signer/publisher trust, trigger catalogue, service-start skip, event scheduling, service vs logged-in-user context, no-user/multiple-session behavior, conflict/precedence, validate-only vs remediate, rollback/withdrawal and resource limits.

**Dependencies/owner:** Explicit owner approval and security review. Snapshots may be stored/synchronized but must not be executed.

**Acceptance evidence:** Approved versioned policy contract/threat model and Linux/Windows tests for signing, authorization, execution context, resources, restart, conflicts and rollback.

**Relevant locations:** Server policy definitions/assignments/sync, `cmd/euryphos-server/{policy_sync,questions_dispatch,question_deployment_execution}.go`; Agent `policy_sync.go` and execution journal. Snapshot storage is not authorization to execute.

**Validation:** Before code, owner approves a decision matrix including no-user/multi-session cases, validate/remediate/withdrawal, signer/replay/resource boundaries; then both readonly suites and native Linux/Windows scenarios against that versioned contract.

**Following task:** Implement one signed, bounded evaluator/handler only after explicit approval.

## 3.5 Job/action safety and patch lifecycle

**Next action:** Define per-operation idempotency/retry classes and first approved patch workflow.

**Missing:** Uncertain side-effect handling, staged rings, maintenance windows, approval, pause/stop, platform verification and rollback.

**Dependencies/owner:** Owner/security approval of per-action RBAC/idempotency and package signatures; Server/Agent Job maintainers and native platform hosts.

**Validation:** Duplicate delivery, stale claim, crash/restart, reconnect, cancellation, rate/concurrency, maintenance windows and per-device outcomes.

**Acceptance evidence:** Live NATS workflows and supported Linux/Windows host runs.

**Relevant locations:** Server `cmd/euryphos-server/{job_acceptance,job_results,nats_job_claim,nats_delivery}.go` and audit; Agent managed-process/Force Cancel/patch handlers and `internal/agentstate`. Preserve SQL authority and durable receipts.

**Following task:** First approved patch ring workflow, then platform failure/rollback qualification.

---

# 4. Deployment, persistence and scale

## 4.1 Linux distribution and Windows qualification

**Next action:** Qualify each declared platform/release/architecture as its own install, update, repair, rollback, uninstall and recovery target.

**Missing:** Full Debian 13 first; RHEL 9 SELinux Enforcing; then RHEL 10, Rocky 9/10, AlmaLinux 9/10. Agent Windows 10+/Server 2016+ native service, key protection, WSS and update lifecycle. Arch/Fedora families require declared release matrix.

**Dependencies/owner:** #22 primary Server acceptance; owner supplies native platform machines and declared release/architecture matrix; platform maintainers execute.

**Validation:** Install, silent deployment, boot, upgrade, interrupted update, rollback, uninstall, AVC review, cert/NATS health and data preservation. LXC/cloud runs are separate classes.

**Acceptance evidence:** Per-image report with OS, architecture, policy, SHA, commands, logs and results.

**Relevant locations:** Both `scripts/install.sh`, package/deploy adapters, `deploy` and workflows; Server #22/#53/#171; Agent Windows service/state key/process-tree runtime.

**Following task:** Accepted platform support declaration, then release-specific upgrade/recovery gates.

## 4.2 Backup, restore and retention

**Next action:** Implement WAL-safe SQLite backup/verified restore and a documented restore drill.

**Missing:** Config/certificate references, encryption/key custody, schedule/retention/destination and restore evidence.

**Dependencies/owner:** Server at-rest/backup policy; Maintenance API/UI.

**Validation:** Restore known deployment; validate schema, admins, devices, jobs, certs, CRL references and audit; interrupted restore/rollback; preserve current state under historical retention.

**Acceptance evidence:** Repeatable restore report on disposable Debian 13.

**Relevant locations:** Server `cmd/euryphos-setup/{existing_backup,existing_backup_offhost,existing_operation_final_backup}.go`, `cmd/euryphos-server/maintenance.go`, SQLite schema/audit. Reuse reviewed existing-backup boundaries; do not assume no backup code exists.

**Following task:** Retention/archive integration and repeatable recovery drill.

## 4.3 Database maintenance and archival

**Next action:** Decide retention categories and implement bounded SQLite maintenance.

**Missing:** Retention exceptions/default, archive format/checksum/verification, integrity/WAL monitoring, maintenance ownership and audit.

**Dependencies/owner:** Retention/archive decisions; DB safety design.

**Validation:** Bounded batches, disconnected device retention, active jobs, restart, integrity and disk pressure.

**Acceptance evidence:** Deterministic tests and restore-verified archive samples.

**Relevant locations:** Server `cmd/euryphos-server/maintenance.go`, migrations, SQLite WAL/backup helpers and audit; preserve current device/active-job references.

**Following task:** Approved bounded maintenance increment, then disk-pressure/restore qualification.

## 4.4 JetStream and package content

**Next action:** Design migration from transient Core NATS notifications to approved durable messaging.

**Missing:** JetStream business streams/consumers for durable instruction/ack/result, and Object Store/chunking for immutable packages.

**Dependencies/owner:** Stream/retention/replication decisions; preserve SQL transaction authority and encrypted Agent journal.

**Validation:** Lost ack, duplicate, expiry, restart, redelivery, consumer reconfiguration, broker loss, storage limit and package integrity.

**Acceptance evidence:** Live Server+Agent+JetStream integration and recovery/resource measurements.

**Relevant locations:** Server `cmd/euryphos-server/nats_delivery.go`, `internal/natsconfig`, SQL outbox; Agent `nats_delivery.go` and `internal/agentstate`. New stream/Object Store contracts require approved retention/ack design.

**Following task:** One durable instruction/ack/result slice, then immutable package delivery; no HA claim.

## 4.5 Remote component placement and HA — issue #171

**Next action:** Reconcile existing draft #187 read-only topology validation with #171 and current single-node constraints before designing one independently deployable role. Keep unsupported remote/cluster/SNI/multi-Master paths unavailable in Setup; resolve the draft's WSS 443 versus SNI backend 4223 inconsistency before accepting that design.

**Missing:** Remote SQL backend/dialect layer; separated/multiple NATS; topology-aware installer; multi-Master shared state/leases; cluster/routing; load balancer/failure domains and distributed recovery.

**Dependencies/owner:** Backend/topology decisions; identity/health/upgrade/rollback/recovery per role.

**Validation:** Placement matrix, DNS/SAN/port, TLS trust, partial failure, upgrade ordering, node loss, split brain and recovery.

**Acceptance evidence:** End-to-end install/upgrade/rollback per selectable topology. Current selectable profile remains one host with SQLite+NATS until then.

**Relevant locations:** Draft #187 `internal/deployment/topology{,_test}.go` (not on main), `internal/natsconfig`, Setup plans, Server/Agent #171 contracts. See source reconciliation; do not start a competing topology model.

**Following task:** Owner-approved single-role placement design, not automatic distributed/HA implementation.

## 4.6 Performance and capacity

**Next action:** Define repeatable baseline workload and SLOs before tuning.

**Missing:** Endpoint targets beyond >1M objective, host sizing, event/telemetry rates, latency/availability goals, NATS/storage model and measurements.

**Dependencies/owner:** SLO/platform/topology decisions; supported profile and observability.

**Validation:** Stepwise 10k, 50k, 100k, 300k, 500k and 1M+ loads where possible; measure CPU, memory, FDs, TLS/WSS, throughput, reconnect storms, p50/p95/p99, DB contention, NATS queues and recovery.

**Acceptance evidence:** Reproducible manifests/raw data/bottleneck analysis and rerun regression. >1M is not a capacity claim.

**Relevant locations:** #108/#171, Server SQLite/SQL outbox/NATS/API paths, Agent runtime/journal and exact-source integration workflows. New load harness follows approved workload/SLOs.

**Following task:** Measure supported single-node baseline, then prioritize measured bottlenecks before scale-out.

## 4.7 Cross-repository regression/readiness inventory — #108

**Next action:** Maintain the compact requirement → source/test/workflow → evidence-maturity map in issue #108 as PR/source heads change. A current cross-repository matrix was posted on 2026-12-23; refresh its CRL row to record Server #196/#198 and Agent #89 as merged main-branch source/test state. Do not create another architecture document.

**Missing:** Owner W1 and full Server #22 host acceptance; a DEC-086-accepted Agent package before #53; independent reviews of Agent #90/#91; numeric Server CRL freshness maximum/cadence approval and consumer-level active-session termination implementation/tests under #107. The CRL session semantics themselves are owner-confirmed. Agent #87/#90/#91 integration review still records 30 Windows overlap skips; these are not passes. CI is not installed-host acceptance.

**Dependencies/owner:** Server/Agent maintainers own the source/test mapping; independent reviewers provide the remaining Agent source-review evidence; owner supplies numeric Server CRL freshness settings, workstation and host records. Maintain W1 → #22 → accepted Agent package → #53 order.

**Relevant locations:** #108; Agent PRs #87, #89–#91 and #86/#93/#96/#97; Server PRs #196/#198 and issues #22/#53/#107/#173/#182/#183/#195; [LOCAL_SCOPE_RECONCILIATION.md](LOCAL_SCOPE_RECONCILIATION.md); alpha W1/W2/S1–S3/A1/A5.

**Validation:** Issue #108's 2026-12-23 matrix links exact PR/source heads, exact-head push/PR/native runs, artifacts/digests and result maturity for current CRL and Agent security/supply-chain surfaces. It explicitly distinguishes unit/native, live pinned-NATS, hosted CI, disposable-target and owner-host evidence. The merged CRL stack includes protected CRL write serialization, production-path Master CRL validation, new-session revoked-Master denial and Agent broker CRL negatives; it does not include active-session termination. Keep negative/auth/replay/restart/boundary cases visible; never relabel compile-only or skipped cases as passes.

**Acceptance evidence:** Current #108 matrix retained and refreshed as source heads change; named review/owner gaps remain open. No maturity inflation or automatic issue closure.

**Following task:** Continue W1 → #22 using the current-main Setup candidate. The later Agent package gate is #97/DEC-086; independent reviews cover #90/#91; #107 still needs numeric Server freshness approval and implementation/test evidence for already-approved active-session semantics. Then #53. Preserve the 30 Windows overlap skips as skips.

## Pending-work classification

This is a decision/dependency map, not acceptance history. Each numbered task above supplies owner, paths, action, validation, evidence and successor.

| Tasks | Classification / execution constraint |
|---|---|
| 1.1–1.3 | Approved disposable alpha; owner-operated, in strict workstation → #22 → #53 order. No host accessible to this session. |
| 1.4–1.5 | Independent post-alpha source review and production runbook approval; external reviewers/owner, not self-approval or pre-alpha circular gates. |
| 2.1 | Approved Gate 0 inventory/defensive implementation verification; owner dispositions and host evidence still required. |
| 2.2 | Existing paired telemetry source work may be reviewed independently; installed Gate 1 acceptance blocked on Gate 0/#22/#53. |
| 2.3 | Approved NATS-only cleanup; continue #194/#87, preserve shared handlers and resolve overlap. Separate authorization before publication/merge. |
| 2.4 | CRL consumer validation and protected-write serialization are merged; implement and test termination of already-established sessions at each consumer. Only numeric Server-side maximum age/refresh cadence remains an owner decision. |
| 2.5 | High-level recovery behavior is owner-approved; independent credential, protection/fallback, action allowlist and protocol/threat model still require explicit design. |
| 2.6 | Existing alternate activation protocol requires security disposition against main; no duplicate/replacement protocol assumed. |
| 3.1 | Compliant authoritative license evidence/owner disposition and complete alternative-scanner design missing. Approved native CI is available; no policy relaxation. |
| 3.1a–3.1b | Agent PRs #90/#91 exact-head checks 6/6 each pass; independent reviews and #87 semantic overlap resolution remain required before authorized integration. |
| 3.2–3.3 | Product direction approved; schema/key, field/freshness/privacy/contract decisions precede the next bounded code slice. |
| 3.4–3.5 | Owner language/execution/signing/RBAC/idempotency/patch decisions before dependent implementation. |
| 4.1 | Approved platform qualification work, gated by #22 and actual per-image hosts/support matrix. |
| 4.2–4.3 | Backup/retention goal approved; data-at-rest/key/retention custody decisions and restore safety precede new implementation. |
| 4.4 | Approved durable-messaging target, not implemented capability; stream/retention/replication contract must be approved first. |
| 4.5 | Future architecture #171/#187; no selectable remote SQL/Storage API, multi-NATS/Master, SNI dispatcher or HA support. |
| 4.6 | Future measured capacity work; owner workload/SLO/resource decisions first, no >1M endpoint claim. |
| 4.7 | Approved regression evidence maintenance; update issue #108 with merged CRL source/test state and keep host/review maturity distinct. |

---

# 5. Owner decisions required before dependent implementation

These are decisions to obtain, not engineering assumptions to invent:

| Decision | Required resolution | Blocks |
|---|---|---|
| CRL freshness settings | Numeric Server-side maximum age and refresh cadence. Confirmed-revocation, certificate-expiry and freshness-deadline session termination semantics are already owner-confirmed. | #107 implementation/qualification |
| Recovery protocol | Independent credential/proof, OS/hardware protection/fallback, rotation/revocation, emergency recovery, fixed actions and authorization isolation | #182 |
| Policy engine | Language/runtime, signing, triggers, execution identity, conflicts, validation/remediation and rollback | Policy evaluation/execution |
| Instruction signing | Key custody, issuance approval, rotation/recovery and offline verification | Signed instruction/update lifecycle |
| Bootstrap credential | Reuse/scope, rotation/overlap, rate limits, abuse controls and quotas | Enrollment hardening |
| Action approval/RBAC/identity | Per-capability permissions, second-person approval, MFA step-up, waiver, SSO/directory integration | Privileged action/admin |
| Data at rest | Server SQLite/backup encryption, key custody, volume/database encryption and restore | Sensitive deployment |
| Configuration format | Agent XML schema/versioning/migration from JSON | Installer/config compatibility |
| External database | Vendor/version, driver/license, dialect/schema/transaction/backup | Remote SQL/#171 |
| Group reconciliation | Default refresh, retry, stale/unknown semantics | Group refresh |
| Location/GPS | Default collection, consent/privacy and local-vs-remote precedence | Location feature |
| Assurance/SLOs | Formal assurance profile, module validation, numeric availability/performance SLOs | Release assurance/capacity |

Do not turn an unresolved row into a default without owner approval.

---

# 6. Non-negotiable constraints

- Current selectable Server profile is one host: Master + local SQLite + mandatory NATS. Unsupported separated roles, multi-NATS, multi-Master, clustering and HA stay disabled in Setup.
- Agent management is outbound per-device NATS WSS/TLS on TCP 443. No Agent HTTPS enrollment/management fallback. Agents never use SSH.
- SSH is only workstation Setup → Server infrastructure installation/maintenance. Require hybrid ML-KEM/X25519 KEX and composite ML-DSA/Ed25519 host/user signatures; reject classical-only fallback.
- Require TLS 1.3 with approved standardized hybrid key establishment on every Euryphos TLS leg, including private/inter-server links. No downgrade, silent fallback or unapproved termination.
- TCP4 preferred. NATS WSS uses dedicated ingress IPv4/TCP 443. Master and NATS share TCP 443 only on distinct local IPs; one-NIC layouts use distinct IP aliases or a distinct Master port.
- Private keys stay on destination hosts. Never copy private keys between workstations/server nodes.
- No live CA/device/NKEY/JWT/XKey identity migration without reviewed interoperability and rollback.
- Agent Linux service identity is root; Windows is SYSTEM. Agent operational data is encrypted locally; encryption does not protect against a privileged local administrator.
- Do not execute Policy definitions until policy semantics and execution security are approved.
- No general remote shell, arbitrary relay/proxy or broad software distribution without explicit approval.
- No FIPS, FedRAMP, NIST, CNSA 2.0, zero-downtime or endpoint-capacity claim without the corresponding independent evidence.
- macOS Agent support remains deferred.

## Supporting records

- [Project Handoff](PROJECT_HANDOFF.md): exact live branch/PR snapshot and one next action.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact TLS/SSH algorithms, trust inventory and PQC closure criteria.
- [Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md): existing disposable-alpha procedure; independent production approval remains pending. This update does not change its approval state.
- Server issues: [#22](https://github.com/gitarman94/Euryphos/issues/22), [#53](https://github.com/gitarman94/Euryphos/issues/53), [#107](https://github.com/gitarman94/Euryphos/issues/107), [#108](https://github.com/gitarman94/Euryphos/issues/108), [#171](https://github.com/gitarman94/Euryphos/issues/171), [#173](https://github.com/gitarman94/Euryphos/issues/173), [#182](https://github.com/gitarman94/Euryphos/issues/182), [#183](https://github.com/gitarman94/Euryphos/issues/183).
- Agent repository: [Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent), including PR #86 for its scanner-license gate.
