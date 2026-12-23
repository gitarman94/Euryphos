# Euryphos — Pending Work Queue

**Status date:** 2026-12-23

**Purpose:** This document contains only unfinished work. It is not a progress report, implementation inventory or CI diary. Completed tasks are removed from this queue; durable evidence belongs on the owning GitHub issue/PR. The current repository snapshot and the one next action belong in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md).

**Required reading:** [AGENTS.md](../AGENTS.md), [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md), then the owning issue/PR and referenced architecture document. At the beginning of every session, verify GitHub's live branch and PR state before selecting the first pending task.

## Execution rules

Every task must state: **Next action**, **Missing**, **Dependencies/owner**, **Relevant locations**, **Validation**, **Acceptance evidence**, and **Next task**. Do not add completed/implemented lists, historical CI runs, past commit narratives or status tables. Remove a task once its acceptance criteria are met. Do not ask the owner to repeat documented requirements. Do not advance a dependent phase to work around a blocker.

---

## 0. ZIP-preserved changes — validate before integration

**Next action:** Obtain an explicit owner license disposition for Agent PR [#97](https://github.com/gitarman94/Euryphos-Agent/pull/97)'s complete Go-module scan and independent reviews of the #90/#91 security/test changes before separately authorized integration. The current PR head is documentation-only commit `0a894cc157995ae300a247bc1c457bf6fe3d502f`, over code head `d133882c635eb4d3cc60307713d99116b85bc828`. No license policy or acceptance gate is changed.

**Missing:** Agent #97 exact-head push [#51308350356](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51308350356) and PR [#51308362993](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51308362993) completed on code head `d133882c635eb4d3cc60307713d99116b85bc828`: both `validate` and `windows-process-tree` passed; `supply-chain` failed only at the strict Grant policy check after all scanner assertions passed. Syft discovered all 356 pinned Go modules and 356 unique Go PURLs; exact package name/version parity is 356/356. Root-only evidence was staged without recursive local/remote module-cache searches: 308 modules have one root evidence file, 43 have two, one has three and four have none. Syft reports 22 unique license expressions. Grant evaluated all 356 packages: 329 allowed, 27 denied, four unlicensed. Denials include ten MPL-2.0 packages, `howett.net/plist@v1.0.1` (BSD-2-Clause-Views), and additional unknown/LicenseRef or other denied expressions. The four unlicensed modules are `github.com/jinzhu/copier@v0.4.0`, `github.com/sorairolake/lzip-go@v0.3.8`, `github.com/vbauerster/cupwriter@v0.0.5` and `github.com/vbauerster/mpb/v8@v8.16.2`; their module IDs exactly match Syft's four `NOASSERTION` Go-module records. Govulncheck exited 0. Exact artifact [#17652775959](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51308350356/artifacts/17652775959) SHA-256: `ab631b5de79c109248fd064203d981a7f8d4083bffea06bb1419122945b6dde7`; downloaded bytes match GitHub's digest and the artifact's 356-row source map, SPDX, expected/discovered version lists and expected/discovered unlicensed-ID lists match. Owner disposition remains missing for all denials/unlicensed modules; do not infer unknown LicenseRefs or relax DEC-086. The original preservation register still lists 132 evidence files, nine tools/overlay records, 18 source snapshots, complete Windows handoff/manifest and sanitized archive as uncommitted gaps.

**Dependencies/owner:** The owner must provide an explicit license disposition for every denied or unlicensed module before the scanner gate can be accepted. Keep DEC-086 strict; do not filter module patterns, ignore packages, alter dependencies, infer unknown licenses or add exceptions. Agent #96 is a validation-only draft and not a replacement for #87/#90/#91 or external review. Retain #87/#90/#91/#93/#94 as source/evidence history and #97 as the scanner correction. Independent security review of #90 and test-maintainer review of #91 remain required. Server #196 / Agent #89 and stacked Server #197 implementation and exact-head validation are complete as candidate work; independent review of their CRL/authentication and protected-write behavior, plus the owner decisions under Server #107 on CRL freshness and established-session behavior, are still required before integration. Do not merge any candidate or bypass owner/reviewer gates.

**Relevant locations:** Agent [#87](https://github.com/gitarman94/Euryphos-Agent/pull/87), [#90](https://github.com/gitarman94/Euryphos-Agent/pull/90), [#91](https://github.com/gitarman94/Euryphos-Agent/pull/91), [#93](https://github.com/gitarman94/Euryphos-Agent/pull/93), [#94](https://github.com/gitarman94/Euryphos-Agent/pull/94), combined validation [#96](https://github.com/gitarman94/Euryphos-Agent/pull/96), SBOM correction [#97](https://github.com/gitarman94/Euryphos-Agent/pull/97); Server [#195](https://github.com/gitarman94/Euryphos/pull/195); [preservation gap register](reconciliation/2026-12-22/PRESERVATION-GAP-REGISTER.md).

**Validation:**
1. PR #97 exact-head Linux Go validation and Windows process-tree checks pass on tested code head `d133882c...`. The supply-chain job is red only because Grant enforces the denied/unlicensed findings; that failure is a policy result and must remain fatal.
2. Verify all 356 source-map rows have exact Syft package name/version matches; root-only evidence staging is bounded to each module root; zero-evidence module IDs match Syft's `NOASSERTION` Go-module IDs; inspect Grant's full denied/unlicensed report and exit status. Retain artifact SHA-256 and govulncheck output.
3. Combined Agent #96 at `ccd9533985433c5f95841610fe0e95ca3f3eb765` passed exact-head push/PR Go and actionlint checks, including full `go test ./...`, NATS-only source guard, pinned-NATS bootstrap, vet, Linux packaging, Windows/macOS cross-builds, native Windows DACL/state-key tests, process-tree, and heartbeat regression x100. Its original supply-chain green is not acceptable because its scan was empty; #97 supersedes that evidence only.
4. Keep Windows TLS/CRL/mTLS skipped scenarios explicit; qualify them on an appropriate Windows runner/host before claiming full coverage. Record independent review of #90 security boundaries, #91 heartbeat behavior, #97 scanner source/evidence selection, and Server #196/#197 with Agent #89. Record the owner disposition for #107 CRL freshness and established-session semantics; test results do not decide that policy.
5. Reconcile remaining raw preservation archive and exact source snapshots under the preservation-gap register.

**Acceptance evidence:** Exact-head Go/Windows checks pass; the scan demonstrably covers all 356 pinned module/version pairs and all staged root-level license evidence; missing evidence and all policy denials remain fatal; DEC-086 receives an explicit approved disposition without policy weakening; original transfer evidence is preserved or remaining omissions are explicitly accepted; independent reviews of Agent #90/#91/#97 and Server #196/#197 plus Agent #89 are recorded; Server #107 owner CRL freshness/session semantics are documented. No merge, production/host qualification or release is implied by CI.

**Next:** After the Agent DEC-086 owner disposition and independent Agent #90/#91/#97 reviews, obtain independent review of the already-implemented Server #196 / Agent #89 CRL-consumer pair and stacked Server #197 protected-write changes; record the separate Server #107 owner decision on CRL freshness and established sessions. Only then consider separately authorized integration. Owner W1/W2 → Server #22 → Agent #53 remains a separate qualification sequence.

---

# 1. P0-A — Make the installer usable and qualify it

The remaining alpha work is owner workstation trust/restart → full Debian 13/systemd/SELinux-Enforcing Server #22 → one, then five separate Linux Agents #53 → independent source review → production runbook approval. Do not start #53 before complete #22 acceptance. Direct WSS implementation is integrated; this queue requests host qualification, not another broker. Follow the executable checklist in [ALPHA_TEST_PLAN.md](ALPHA_TEST_PLAN.md). Publication, merges and policy/dependency changes need separate authorization.

## 1.1 Owner-workstation Setup trust and restart/reconnect

**Next action:** Run Setup trust lifecycle on the actual owner workstation/browser with the source-pinned candidate.

**Missing:** No owner-workstation record exists. Headless Chromium CI does not prove the real browser/OS trust manager, local PEM cleanup, SSH agent or restart behavior.

**Validation:** Import only temporary public Setup root after matching DER SHA-256 fingerprint; verify TLS 1.3 hybrid/ML-DSA; verify loopback-only listener; test PEM cleanup on normal and forced exit; remove trust entry and verify it no longer validates; connect to disposable Debian 13 using approved hybrid/composite SSH and exact host fingerprint; interrupt/restart Setup in initial-CRL journal flow; verify fresh proof rotation, no bearer persistence, same-host/account/fingerprint reconnect, correct reconciliation and no blind install replay.

**Dependencies/owner:** Merged PR #192 and exact-source Setup candidate; actual owner workstation/browser; disposable target for the restart/reconnect portion. Independent review and production runbook approval are not alpha prerequisites.

**Acceptance evidence:** Redacted OS/browser versions, Setup binary/source SHA, fingerprints, trust import/removal, restart/reconnect logs and pass/fail record on owning issue.

**Next:** Full-system Server qualification #22.

**Relevant locations:** Server #22, `cmd/euryphos-setup/{main,ssh,initial_install_recovery}.go`, initial-CRL audit journal/workflow, runbook §4/owner-workstation acceptance and alpha rows W1/W2.

## 1.2 Full-system Server qualification — issue #22

**Next action:** Execute the approved server-only runbook on one disposable **full Debian 13 systemd VM or bare-metal host** with SELinux Enforcing. This is the first owner test target: Master + local SQLite + mandatory co-located NATS, without a separate Agent. Containers, Proxmox LXC and isolated systemd fixtures are not substitutes.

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

**Dependencies/owner:** #22 accepted full-system Server evidence; direct WSS code from PR #192; DNS A record and firewall/routing; separate Agent test host(s); Agent installer/operator access.

**Validation:** Source-pinned standard install using current restricted shared bootstrap credential and hidden prompt; it is reusable, not an approved one-time design. Agent creates private key locally; Server assigns UUID/cert; outbound per-device NATS WSS/TLS TCP 443; per-device ACL; wrong bootstrap credential and copied/cross-device identity rejection; retry/duplicate/disconnect/restart/renewal/revocation recovery; no Agent SSH or HTTPS fallback. Proxmox LXC and AWS/Azure Debian VM results are separate target classes.

**Acceptance evidence:** #53 includes package/host identity, exact Server/Agent SHAs, WSS/TLS negotiation, enrollment/audit records, negative/retry/recovery outcomes and connectivity from outside Server host.

**Relevant locations:** Server #53/#22, Agent `scripts/{install,test-installer}.sh`, `cmd/euryphos-agent/{nats_enrollment,nats_transport}.go`; runbook §7 and alpha A1/A5. Select an exact-source policy-accepted Agent package before execution; no moving-main download or dirty #86 binary.

**Following task:** Alpha feedback, then independent #190/#192 source review and production runbook approval; PQC gates remain separate.


## 1.4 Independent maintainer review of PR #190 and PR #192

**Next action:** Deferred until after the first alpha feedback cycle. Independently review the merged #190 security/transport changes and the merged #192 installer/PKI/recovery changes at their exact merge/source SHAs before any release or production use. This review is not a prerequisite for merging the CI-green development candidate or running the owner-authorized disposable alpha.

**Missing:** No independent review is recorded. This does not block integration merge or owner-directed alpha. Complete it before release/production approval; do not self-approve or infer approval from green CI.

**Review scope:** #190 TLS 1.3/hybrid PQC enforcement, TLS consumer inventory, OpenSSH hybrid KEX/composite host-user signature restrictions and downgrade rejection, plus direct NATS WSS ingress identity/bind validation and numeric Master/NATS IP:port collision checks. #192 installer lock/mutation, package bootstrap, SSH host-key verification, source/installer digest pinning, privileged PKI proof custody/redemption, initial-CRL journal, restart/replay/tamper behavior, bearer framing/tmpfs storage, activation/rollback, active-installer inspection/recovery and clean-source Setup build provenance.

**Dependencies/owner:** Independent Server maintainer with repository access; owner must arrange review before release/production use. Do not invent a reviewer.

**Relevant locations:** Merged #190/#192 source, [ALPHA_TEST_PLAN.md](ALPHA_TEST_PLAN.md), [INSTALLER_OPERATOR_RUNBOOK.md](INSTALLER_OPERATOR_RUNBOOK.md) and source/candidate evidence in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md). Existing docs PR #195 owns the host-task ordering/continuation refresh; reconcile these local additions there before future publication.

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

## 2.4 CRL freshness and established-session policy — issue #107

**Next action:** Obtain independent review in dependency order: Server #196 / Agent #89, then rebased Server #197, before separately authorized integration. Obtain explicit owner decisions on CRL freshness and established-session behavior, and complete owner-host acceptance. #196 full Go/Setup validation passed; #197 exact-head PR Go workflow, live NATS integration, and native paired CRL diagnostic all passed on head `18ea6f7a35d1407c2660f23fcd093d39d6a755fc`. The corresponding #197 push Go workflow [#51313460040](https://github.com/gitarman94/Euryphos/actions/runs/51313460040) has now passed all jobs, including its final disposable Debian 13/systemd SSH-loss/read-only recovery qualification. Do not merge drafts or infer integration approval from native tests.

**Missing:** Independent security review/authorized integration of #196/#197, owner-host acceptance, and exact CRL freshness/established-session policy. The #196 production disk-backed Master authenticator coverage remains in the stack and passes on both exact paired native runs. The rebased #197 exact native run [#51313459846](https://github.com/gitarman94/Euryphos/actions/runs/51313459846) passed on head `18ea6f7a35d1407c2660f23fcd093d39d6a755fc`: six protected-store tests x10, production `authenticateNATSMaster` test x10, Master/device/Agent CRL consumers x10, focused/full Server/Agent suites, both vets, pinned NATS 2.15.3 Agent/Server live tests, source integrity, explicit `RevokedMasterNewSession` PASS, and no skips in targeted CRL/live logs. Artifact [#17654292286](https://github.com/gitarman94/Euryphos/actions/runs/51313459846/artifacts/17654292286) SHA-256 `e457c91563e1f4f09bde51bbff3ee32b051f25e52e026f821407a6fc38221987`; 114/114 EVIDENCE.sha256 entries verify. The first rebase diagnostic failed only in its final grep expression, after all commands passed; it is superseded by the fixed-string assertion at the current head. The broader Go push [#51313460040](https://github.com/gitarman94/Euryphos/actions/runs/51313460040) and PR [#51313469867](https://github.com/gitarman94/Euryphos/actions/runs/51313469867) are still running Setup/SSH and workstation qualification jobs. Source publication is not acceptance. Do not invent a 24-hour cutoff or equate retrieval failure with revocation.

**Dependencies/owner:** Server/Agent maintainers may port existing approved fail-closed tests/serialization independently. Independent review and separately authorized integration required; owner/security decision and #183 inventory precede policy implementation. Reuse approved native CI for changed source.

**Relevant locations:** Server `internal/pki/protected_crl_linux{,_test}.go`, `nats_auth.go`, `nats_crl_test.go`, `nats_pki_test.go`, `nats_e2e_test.go`, `internal/natsclient/{client,crl}_test.go`; Agent `nats_crl_test.go`; #196/Agent #89, stacked #197, source-reference #170/#181/#78 and downstream #194/#87.

**Validation:** #196 exact native diagnostic [#51310903371](https://github.com/gitarman94/Euryphos/actions/runs/51310903371) passed on Server `9802c0fc...` with Agent #89 pinned; full Server/Agent suites, vets, live NATS and production disk-backed Master auth test x10 passed. The broader #196 Go/Setup workflow [#51310903330](https://github.com/gitarman94/Euryphos/actions/runs/51310903330) also passed. Rebasing #197 onto that exact dependency produced head `18ea6f7a35d1407c2660f23fcd093d39d6a755fc`. Native diagnostic [#51313459846](https://github.com/gitarman94/Euryphos/actions/runs/51313459846) passed: six protected-store tests x10 via `go test ./internal/pki -run 'TestProtectedStore.*CRL' -count=10 -timeout=5m`, production `authenticateNATSMaster` x10, Master/device/Agent CRL consumers x10, both focused/full suites and vets, source integrity, pinned NATS 2.15.3 live Agent/Server lifecycle, explicit `RevokedMasterNewSession` PASS and no skips in targeted CRL/live logs. Artifact #17654292286 SHA-256 `e457c91563e1f4f09bde51bbff3ee32b051f25e52e026f821407a6fc38221987`; 114/114 EVIDENCE.sha256 entries verify. Rebased #197 PR Go workflow [#51313469867](https://github.com/gitarman94/Euryphos/actions/runs/51313469867) passed all jobs, including Go validation, supply-chain, OpenSSH hybrid/composite interoperability, distro prerequisite matrix, and Debian 13/systemd production Setup-over-SSH qualification; live NATS PR integration [#51313469687](https://github.com/gitarman94/Euryphos/actions/runs/51313469687) passed. The corresponding push Go workflow [#51313460040](https://github.com/gitarman94/Euryphos/actions/runs/51313460040) passed all jobs, including validate, supply-chain, OpenSSH interop, the distro prerequisite matrix, and production Debian 13/systemd install, actual Setup-over-hybrid/composite SSH and SSH-loss/read-only recovery. Preserve receipt/restart tests; revalidate any changed exact pair.

**Validation after decision:** Injected-clock boundary tests; fresh/stale/expired/unavailable/malformed/new CRL cases; active-session termination/reconnect; restart/reboot/recovery.

**Acceptance evidence:** Owner decision, cross-repository tests, live NATS tests and disposable-host results.

**Following task:** Implement approved policy boundaries, then #182 recovery/session integration and Gate 0 evidence.

## 2.5 Certificate Recovery Safe Mode — issue #182

**Next action:** Complete protocol/threat-model design before implementing the recovery channel.

**Missing decisions:** Independent recovery credential; OS/hardware protection/fallback; rotation/revocation/emergency recovery; fixed permitted recovery actions; disabled/quarantined behavior; stale-CRL reporting; server freshness/session behavior coordinated with #107.

**Dependencies/owner:** Owner decisions and security review. Behavior is approved; mechanism is not.

**Validation after decision:** Separate recovery authentication; persistent Normal → Safe Mode → Recovery Pending → certificate installed/proved → Normal; no ordinary jobs/policies in Safe Mode; replay/duplicate/race/restart/offline-week tests; Linux root/Windows SYSTEM storage.

**Acceptance evidence:** Reviewed protocol/threat model, adversarial cross-repository tests and native platform qualification. No remote shell or policy/job bypass.

**Relevant locations:** Server #182/#107/#183, `cmd/euryphos-server/nats_auth.go`, device/certificate APIs and UI; Agent device identity/rotation, encrypted state and NATS dispatch. Exact new files follow the approved design, not an assumed protocol.

**Following task:** Implement the first approved persistent state/authorization slice and its no-normal-work regression.

## 2.6 Certificate activation protocol reconciliation — Server #179 / Agent #76

**Next action:** Compare the alternate staged-key activation proof/request/ACK with current signed NATS rotation controls from #178/#75. Obtain security disposition: retain current protocol, port a demonstrated gap, or explicitly approve a replacement. Do not enable parallel protocols implicitly.

**Missing:** Independent semantic/replay/correlation/transaction/overlap review of the two implementations; old drafts are not source-identical to main and cannot be called superseded without disposition.

**Dependencies/owner:** Server/Agent maintainers and independent security reviewer; approved contract before runtime change, separate authorization before publication. Do not restore HTTPS rollback/finalization from the old Agent branch or remove current CRL dispatch.

**Relevant locations:** Server `device_certificate_rotation_activation.go`, `nats_device_certificate_rotation.go`, draft `nats_device_certificate_activation{,_test}.go`, `nats_delivery.go`; Agent activation/renewal/rotation equivalents; [source overlap](LOCAL_SCOPE_RECONCILIATION.md).

**Validation:** Server `GOFLAGS=-mod=readonly go test ./cmd/euryphos-server -run 'Test.*(CertificateRotation|CertificateActivation)' -count=1 -timeout=5m`; Agent `GOFLAGS=-mod=readonly go test ./cmd/euryphos-agent -run 'Test.*(CertificateRotation|CertificateActivation)' -count=1 -timeout=5m`; native Linux paired pinned-NATS stage/activate/rollback/finalize, wrong key/device/rotation, replay/lost ACK, crash/restart and overlap expiry. Preserve existing CRL and NATS-only assertions.

**Acceptance evidence:** Explicit protocol disposition and exact-source paired tests/review; any port validated without legacy transport regressions.

**Following task:** Integrate only accepted gaps with #194/#87 and host lifecycle qualification.

---

# 3. Agent and product work

## 3.1 Agent software supply-chain license gate — Agent PR #86

**Next action:** Obtain explicit owner license disposition or approval/review of an isolated complete metadata-scanning design preserving exact module/version coverage. Use the per-pattern failure artifacts linked by [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md) to distinguish missing checksum metadata, readonly module updates and dependency-test imports absent from the selected root graph. Do not modify DEC-086, omit patterns or change selected dependencies to manufacture acceptance.

**Missing:** Complete real license reports and compliant scanner/toolchain validation or explicit owner disposition. Readonly expansion cannot resolve dependency tests outside the selected root graph or missing checksum/module metadata. Agent PR #86 remains open/draft with failed authoritative supply-chain checks; diagnostic branches cannot replace the gate.

**Unresolved license findings:** Both current scanner graphs contain ten MPL-2.0 dependencies and `howett.net/plist@v1.0.1` with BSD-2-Clause-Views. No new license allowance, package ignore or policy exception is approved. Keep diagnostic output outside the product source tree, scan the scanner dependencies as well as the Agent graph, and reject missing module/license results rather than counting partial reports as acceptance.

**Dependencies/owner:** Agent PR #86; owner license disposition or an independently validated, checksum/provenance-verified compliant scanner/toolchain. This item does not supersede P0-A or unblock Agent enrollment #53.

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

**Next action:** Maintain the compact requirement → source/test/workflow → evidence-maturity map in issue #108 as PR/source heads change. A current cross-repository matrix was posted on 2026-12-23; do not create another architecture document.

**Missing:** Independent reviews of Agent #90/#91 and Server #196/#197; owner DEC-086 license dispositions; Server #107 CRL freshness/established-session policy; owner workstation/full-host #22 and separate Agent-host #53 acceptance. Agent #87/#90/#91 integration review still records 30 Windows overlap skips; these are not passes. CI is not installed-host acceptance.

**Dependencies/owner:** Server/Agent maintainers own the source/test mapping; independent reviewers provide review evidence; owner supplies license, CRL policy, workstation and host records. Maintain W1/W2 → #22 → #53 order.

**Relevant locations:** #108; Agent PRs #87, #89–#91 and #86/#93/#96/#97; Server PRs #196/#197 and issues #22/#53/#107/#173/#182/#183/#195; [LOCAL_SCOPE_RECONCILIATION.md](LOCAL_SCOPE_RECONCILIATION.md); alpha W1/W2/S1–S3/A1/A5.

**Validation:** Issue #108's 2026-12-23 matrix links exact PR/source heads, exact-head push/PR/native runs, artifacts/digests and result maturity for current CRL and Agent security/supply-chain surfaces. It explicitly distinguishes unit/native, live pinned-NATS, hosted CI, disposable-target, and owner-host evidence. Keep negative/auth/replay/restart/boundary cases visible; never relabel compile-only or skipped cases as passes.

**Acceptance evidence:** Current #108 matrix retained and refreshed as source heads change; named review/owner gaps remain open. No maturity inflation or automatic issue closure.

**Following task:** Obtain owner/reviewer disposition for the open #97/#90/#91/#107/#196/#197 gates, then continue W1/W2 → #22 → #53 without bypassing dependencies.

## Pending-work classification

This is a decision/dependency map, not acceptance history. Each numbered task above supplies owner, paths, action, validation, evidence and successor.

| Tasks | Classification / execution constraint |
|---|---|
| 1.1–1.3 | Approved disposable alpha; owner-operated, in strict workstation → #22 → #53 order. No host accessible to this session. |
| 1.4–1.5 | Independent post-alpha source review and production runbook approval; external reviewers/owner, not self-approval or pre-alpha circular gates. |
| 2.1 | Approved Gate 0 inventory/defensive implementation verification; owner dispositions and host evidence still required. |
| 2.2 | Existing paired telemetry source work may be reviewed independently; installed Gate 1 acceptance blocked on Gate 0/#22/#53. |
| 2.3 | Approved NATS-only cleanup; continue #194/#87, preserve shared handlers and resolve overlap. Separate authorization before publication/merge. |
| 2.4 | Existing serialization/negative-test ports are independent engineering; numeric freshness/established-session behavior is an owner decision before new policy code. |
| 2.5 | Recovery behavior approved; mechanism/threat model is an owner/security decision, not permission to invent recovery identity or channels. |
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
| 4.7 | Approved regression evidence maintenance; publication remains separately authorized. |

---

# 5. Owner decisions required before dependent implementation

These are decisions to obtain, not engineering assumptions to invent:

| Decision | Required resolution | Blocks |
|---|---|---|
| CRL freshness/session policy | Max accepted CRL age/refresh; established-session response to revocation/CRL change | #107, PQC Gate 0, Safe Mode |
| Recovery identity | Independent credential, OS/hardware protection, rotation/revocation, emergency recovery and fixed actions | #182 |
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
