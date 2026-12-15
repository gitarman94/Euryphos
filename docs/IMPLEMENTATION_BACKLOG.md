# Euryphos — Implementation Backlog

**Purpose:** Consolidated inventory of work required to deliver Euryphos. This backlog is both the long-range work inventory and the source of truth for selecting the next dependency-ready milestone. Execution follows the milestone operating model below.

**Status date:** 2026-12-15
**Server repository:** `gitarman94/Euryphos`
**Agent repository:** `gitarman94/Euryphos-Agent`

## Quick read

| Area | Current status |
|---|---|
| **Product** | Early development; not production-ready |
| **Core foundations** | Fleet inventory, groups, typed jobs, audit, local SQLite and PKI foundations; PQC-first architecture is owner-approved and tracked as P0/#183 |
| **HTTPS** | Mandatory HTTPS-only ingress and first-run TLS are committed to `main`; all Server CI checks passed in run [47198769868](https://github.com/gitarman94/Euryphos/actions/runs/47198769868). Debian 13 clean-install/upgrade and recovery qualification remain |
| **Agent messaging** | Bootstrap/enrollment, device presence, claims, acceptance/start, inventory upload/history, Policy snapshot/wake, work receipts, Force Cancel, progress/results/lease heartbeats, claim resolution and endpoint certificate renewal/activation/rollback/finalization use authenticated per-device NATS. Signed Server CRL bootstrap/refresh is also migrated to authenticated NATS in paired Server #180 / Agent #77; the HTTPS CRL route/client are removed. The rotation lifecycle uses detached ECDSA P-256 proof-of-possession with the staged, previous and active keys; the Agent keeps protected local identity backups and reconciles interrupted activation/rollback/finalization. Server PR-head Go/supply-chain and live NATS checks passed, and post-merge Server main Go + live NATS passed in #48858009069 / #48858009193. Agent merged PR main passed in #48857199785. Agent main `14013ebe` subsequently removed the AgentAPIURL gate around rotation, changed normal certificate verification to local protected-file validation with fail-closed missing-certificate behavior, and added `TestAgentCycleReconcilesCertificateRotationWithoutAgentAPIURL`; its latest validation #48859869708 passed Go/vet, Linux/Windows/macOS builds, supply-chain and Windows process-tree. Remaining #173 work is legacy ServerURL/AgentAPIURL/HTTP client/request configuration cleanup, retirement of old device-mTLS Server listener/routes after shared handler dependencies are removed, installer/config cleanup and final source audit. There is no accepted Agent HTTPS fallback; browser/admin/Setup HTTPS remains. |
| **Device identity** | Reusable shared package bootstrap is owner-approved; Server-issued per-device certificates, staged renewal and operator-approved retirement of finalized endpoint certificates are implemented. Bootstrap credential scope and abuse controls, plus CRL freshness/session policy and host qualification, remain open under their respective work items |
| **Agent synchronization** | Versioned per-device Policy assignment snapshots are fetched over NATS during routine cycles after cancellation and persisted-job recovery. The Agent validates the bounded envelope and SHA-256 digest, stores the opaque revision-pinned snapshot in its encrypted SQLite journal and retains the last good snapshot on failure. Assignment/withdrawal wake notifications are merged in Server PR #162 (`b0530599`) and Agent PR #67 (`bcbec41`). A durable Server outbox wakes each frozen assignment target on assignment/withdrawal; the Agent validates and stores the event in its encrypted inbox before acknowledging and waking the existing Policy snapshot sync cycle. The authoritative revision-pinned snapshot remains the existing NATS request/reply. Broader typed Question/query evaluators remain P0.4 work on the shared instruction/Job/NATS lifecycle; there is no separate information-request transport. Staggering and rollout pacing remain part of the design.
| **Policy engine** | Owner-approved requirement: server-authored code policies can target individual devices or optional groups and enforce desired state through periodic/event-triggered evaluation; runtime and signing are open |
| **Administrator access** | Fine-grained per-capability RBAC for individuals and groups is required; Active Directory compatibility is required; exact integration is open |
| **Setup** | Must manage certificates, services, settings, upgrades and reboots across the Server stack; first-run completion requires verified NATS mTLS activation before primary-admin creation; Debian 13 host qualification remains open |
| **Agent privilege and data** | Linux root / Windows SYSTEM service without user prompts; collected/exchanged Agent data stored in encrypted local database file(s) |
| **Endpoint platforms** | Windows 10+, Windows Server 2016+, Debian/Arch/Fedora families and derivatives; macOS deferred |
| **Scale** | Small co-located deployments through more than one million endpoints; measurable capacity and latency targets still require testing |
| **Deployment topology** | Master, SQL and NATS are independent components and may be co-located or separated in any supported combination; optional external SNI-aware L4 load balancing uses NATS TLS passthrough. Current Setup supports the Master + local SQLite + co-located NATS reference profile; controlled broker/Master-mTLS activation is required before a deployment is Ready, while remote broker/database placement remains unsupported |
| **Next major engineering outcome** | Keep P0-A first; Gate 0 remains open and Gate 1 blocked. Server PR #190 remains draft/open at workflow head `646a11f95613fd813a62a49f04cd1cad5f65fea8` (Setup source/test candidate `d36ca5f23c51598fe17c495600f05ac8f23b20f9`). The branch adds fail-closed NSS identity inventory, service-group isolation, shutdown cleanup, and a real headless Chrome/NSS trust-lifecycle regression. Exact-head push CI passed Go tests/vet, installer/systemd/SELinux/RHEL checks, Linux packaging, Server/PKI/Setup builds and cross-compilation, Chrome 159.0.8154.59 + Playwright 1.66.0 trust lifecycle, OpenSSH 10.6p1 hybrid/composite interoperability, and supply-chain scans in [#49509378580](https://github.com/gitarman94/Euryphos/actions/runs/49509378580); paired pinned-NATS lifecycle passed in [#49509389524](https://github.com/gitarman94/Euryphos/actions/runs/49509389524). The browser setup action is pinned to verified signed release commit `48ad923757ca74d66703209fe939badbdf80f2f4`. P0-A still requires runbook maintainer approval, owner-workstation/profile qualification and a disposable full Debian 13/systemd/SELinux-Enforcing install/activation/rollback/recovery. Agent runtime remains SSH-free; no host qualification or production-readiness claim is made. |

**How to use this backlog:** the checkpoint and P-sections define status, scope, dependencies and acceptance. GitHub PRs/commits hold implementation history; the [Project Handoff](PROJECT_HANDOFF.md) holds only current source-level boundaries and continuation notes.

**Backlog authority:** the quick read, P-sections and Current Work Queue define active work. Completed implementation detail belongs in GitHub history, not this file. Never treat a historical status snapshot as a current task.

## Change accounting — required on every increment

This backlog is the canonical active to-do list across the Server and Agent repositories. Keep it synchronized with code and GitHub as work proceeds.

1. Every implementation PR updates the quick read, its owning P-section and the current active work queue in the same change. For cross-repository work, update both repositories' handoff documentation and link the paired PRs.
2. Keep only unfinished acceptance criteria in the active queue. Once a feature is merged and its required tests pass, remove it from the active to-do list and record it in the concise implemented baseline/current checkpoint with the merge PR, commit and evidence level. Do not leave completed items labelled remaining or current.
3. A PR being open, draft, or CI-in-progress is not completion. State exactly what has passed, what is still running, and what evidence is still required. Merge-dependent items remain active until all paired changes are on main.
4. Distinguish CI evidence from disposable Debian 13/systemd/Proxmox and native Windows host qualification. Never move a host-qualification item to completed based on hosted CI alone.
5. Before ending each work increment, update the related GitHub issue with changed scope, PR/commit links, validation results, open gaps and the next concrete task. Update the regression inventory (#108) when a new regression boundary is added.
6. Keep docs/PROJECT_HANDOFF.md limited to current architecture boundaries, actual main/PR state and the next work order. The backlog owns the long-running to-do list; do not create competing TODO documents.

## Current execution checkpoint — 2026-12-15

- **P0-A installer readiness — first priority; operator handoff still blocked.** PR #190 remains draft/open. Setup source/test candidate is `d36ca5f23c51598fe17c495600f05ac8f23b20f9`; current workflow head is `646a11f95613fd813a62a49f04cd1cad5f65fea8`. The scanner treats only `getent` status 2 as an absent passwd/group key and aborts on other NSS failures; service-group isolation uses the verified lookups. Durable inspection-only recovery and workstation cleanup regressions remain in place. New Playwright/Chrome coverage now exercises the real local Setup TLS trust lifecycle: before/after root import, after root removal, and after Setup restart with a fresh root. Exact-head push validation passed Go tests/vet, installer/systemd/SELinux/RHEL checks, Linux packaging, Server/PKI/Setup build and cross-build, browser trust lifecycle on Chrome for Testing 159.0.8154.59 + Playwright 1.66.0, OpenSSH 10.6p1 hybrid/composite interoperability and supply-chain checks in [#49509378580](https://github.com/gitarman94/Euryphos/actions/runs/49509378580); paired pinned-NATS lifecycle passed in [#49509389524](https://github.com/gitarman94/Euryphos/actions/runs/49509389524). The action is pinned to verified signed release commit `48ad923757ca74d66703209fe939badbdf80f2f4`. This does not qualify the owner workstation or a deployed target. Remaining gates are DRAFT runbook maintainer review, actual workstation/profile restart/reconnect and exact trust-anchor removal, then a disposable full Debian 13/systemd/SELinux-Enforcing install, NATS/Master mTLS readiness, external Agent WSS/TCP 443, rollback and reboot/interruption recovery. Owner-host execution remains unauthorized.
- **P0.3.1 / #95 — complete.** TTL expiry boundaries and pinned-NATS lost-receipt, restart and replay acceptance are merged.
- **Reference-host qualification remains:** Debian 13 device identity, instruction code-signing trust and Server-side TTL/acceptance paths are qualified under #22/#53. This is separate from the retired delivery-expiry signer lifecycle.
- **P0.3.2 / #96 — removed by owner decision.** The separate ML-DSA delivery-expiry signing key, signer registry, Agent trust snapshot and Setup lifecycle have been removed. No offline signer-age policy or signer-host qualification remains; instruction TTL stays a Server-owned timestamp enforced by the Server clock.
- **#22 / #53 — host qualification open.** NATS-only Linux enrollment and Setup-controlled Master mTLS activation are on main. Merged Server PR #168 (`f58f9f69`) adds injected-effect transaction regressions for successful activation ordering, exact rollback after restart/readiness/probe/environment-verification failures, and fail-closed journal retention on incomplete rollback. PR-head Go/vet, packaging/deployment guards and SBOM/license/vulnerability checks passed in [#48655754114](https://github.com/gitarman94/Euryphos/actions/runs/48655754114); post-merge main Go/supply-chain validation [#48656373615](https://github.com/gitarman94/Euryphos/actions/runs/48656373615) and live pinned-NATS integration [#48656373095](https://github.com/gitarman94/Euryphos/actions/runs/48656373095) are tracked separately. These tests do not access systemd, protected host files or a live broker. Disposable Debian 13 install, activation, interruption, rollback and recovery qualification remain open.
- **#107 — broker-side Master certificate CRL enforcement implemented and CI-qualified; policy/host gates open.** Protected CRL storage/distribution, Server/Agent enforcement and Agent authorization-callout validation against the installed direct issuer/current CRL are implemented. Merged PR #128 adds Setup typed approval and root-only CRL mutation for finalized retired endpoint identities. Pinned-NATS Server+Agent integration rejects CRL-revoked Agents on new sessions; PR #129 adds focused callback regressions. Merged PR #130 validates the Master client certificate and broker leaf against the current protected CRL on each Master TLS handshake/reconnect. Merged PR #135 adds the purpose-bound client-only `nats-auth` identity and role-specific TLS validation. **Merged PR #136** moves the auth-callout responder to a dedicated `EURYPHOS_AUTH` account and separate mTLS connection, protects an immutable responder XKey, encrypts callback requests/responses, removes the operational Master from the `auth_users` bypass, validates the Master against its exact active identity/direct issuer/current CRL, keeps device authorization on its own UUID/current-CRL path, and gates readiness on both NATS connections and subscriptions. Pinned NATS Server 2.15.3 integration, Go tests/vet, Linux packaging, config/security guards, builds/cross-builds and supply-chain CI passed in [run #5188](https://github.com/gitarman94/Euryphos/actions/runs/48351670553). Post-merge main verification also passed in [Go validation #5193](https://github.com/gitarman94/Euryphos/actions/runs/48352902605) and [NATS Agent bootstrap integration #397](https://github.com/gitarman94/Euryphos/actions/runs/48352902831) on main commit `fa25b5910ebce9f18ba262f52bdcafaa7ea4cb5f`. **Remaining:** owner decisions on stale-CRL freshness and already-established-session behavior, complete Server/Agent TLS and NATS client-auth consumer inventory, and disposable Debian 13/systemd CRL replacement/distribution/restart/reboot/recovery qualification. Issue #107 remains open until these independent policy and host-qualification gates pass.
- **P0.4 — in progress; Task, read-only Action, inventory Question Deployment activation, Deployment-level Force Cancel, broker-outage Force Cancel replay and indeterminate-target retry are merged.** First-class Instructions, Actions catalog, immutable Question/Policy/Task revisions and planned revision-pinned Deployments remain on main. PR #141 adds non-enforcing Policy assignment plans (schema v30); PR #142 adds bounded inventory Question dispatch and immutable answers (schema v31); PR #144 adds durable per-device Task runs and Task Deployment activation (schema v32); PR #145 adds immutable Task Action payloads including `service.control` on Task steps (schema v33); PR #146 adds Action Deployment activation for parameter-free read-only `inventory.refresh` and `patch.scan` (schema v34); PR #147 adds inventory Question Deployment activation (schema v35). **PR #148** adds Deployment-level Force Cancel; **PR #149** proves its durable NATS control replay through broker outage; **PR #150** adds administrator-authorized retry for one known-stopped indeterminate Job target and the exact interrupted Task step. **PR #151 (Server) plus Agent PRs #59/#60 move routine device presence check-in to the authenticated NATS request/reply path.** The Agent requires its device NATS session to be ready before entering the routine cycle and fails closed without HTTPS heartbeat fallback. A real pinned-NATS Server/Agent test confirms `last_seen`, `first_connected_at` and `last_connected_at` update in SQLite while the HTTPS heartbeat route is not registered. This migration adds no schema. Job claim acquisition is merged on both mains (Server PR #160 `2d44a851`; Agent PR #65 `cab86f5`); inventory upload/history is merged on both mains (Server PR #161 `6438235`; Agent PR #66 `f227688`): bounded gzip+base64 NATS request/reply, encrypted Agent snapshot journal, stable message IDs, digest/correlation validation, atomic Server receipt/history updates, stale-snapshot rejection and 1,000-row history/receipt retention; execution-start acknowledgement is merged on both mains (Server PR #159, commit `bbd4069`; Agent PR #64, commit `d71da83`). Durable acceptance is now merged on both mains by Server PR #158 (`ba12b124`) and Agent PR #61 (`93d81db`); paired post-merge live-NATS, Go, vet, build and supply-chain workflows passed. PR #151 Go tests/vet, Linux release packaging, installer/platform checks, Server/PKI/Setup builds/cross-compilation, SBOM/license/vulnerability scans and the final paired NATS integration passed. Question kinds other than bounded inventory remain unsupported; `service.control` remains blocked in Action Deployments pending typed plan payloads; `patch.install` remains blocked pending per-Action approval policy. **Merged PR #153 (schema v36)** adds immutable Policy assignment records on top of Policy assignment plans, with idempotent assignment, a frozen per-device target/provenance snapshot, an audited one-way withdrawal, and list/detail APIs. It creates no Jobs and does not evaluate or enforce Policy definitions. **Merged PR #154** adds administrator-only read-only recovery inspection for Task, Action and Question Deployments. It reports offline queued work waiting for existing NATS outbox delivery, active execution, terminal outcomes, safe indeterminate targets that can use the existing exact-claim/stopped-confirmation retry endpoint, Force Cancel conflicts, and manual-review outcomes. It does not automatically replay or create work and adds no schema. **Merged PR #156 (issue #54 closed):** freezes active Policy assignment membership, extends recovery inspection to every original Deployment target and merged identities, assigns stable manual-review codes, and adds authorization, membership-change and device merge/removal regressions. **Still outstanding as separate P0.4 work:** Policy language/evaluator and execution semantics remain owner-deferred; migrate remaining PKI/renewal control paths to NATS; finish normalization of typed authoring and revision-validation contracts across distinct Question, Action and Task objects. Merged Server PR #165 (`83a47b52`, schema v38) adds the immutable per-device execution registry and shared admin Results API across generic Instructions, direct Questions, Action/Question Deployments, Task steps and legacy direct Job invocations classified as Action instructions. It backfills historical work idempotently and preserves original-device plus canonical-device identity through merge. The current execution/status/result source remains Jobs/job_targets. Go tests/vet, Linux packaging/deployment guards, NATS mTLS/subject authorization, Server/PKI/Setup builds/cross-builds and SBOM/license/vulnerability scans passed in [PR validation #48627310789](https://github.com/gitarman94/Euryphos/actions/runs/48627310789) and [push validation #48627292876](https://github.com/gitarman94/Euryphos/actions/runs/48627292876); live pinned-NATS Agent enrollment passed in [#48627310669](https://github.com/gitarman94/Euryphos/actions/runs/48627310669). It does not replace Jobs/job_targets or normalize every authoring/materialization endpoint. Merged Server PR #166 (`ddae9aa1`) extracts the shared transactional Job/target/provenance/common-index materializer across generic Instruction, direct Question, Action/Question Deployment, Task-step and legacy direct Job paths. Typed revision validation, authoring links, Question answer capture, Task progression, audit and NATS outbox insertion remain at the owning callers. Exact-head PR Go validation [#48632824381](https://github.com/gitarman94/Euryphos/actions/runs/48632824381), push validation [#48632813890](https://github.com/gitarman94/Euryphos/actions/runs/48632813890), and live pinned-NATS enrollment [#48632824356](https://github.com/gitarman94/Euryphos/actions/runs/48632824356) passed. The revision-pinned Policy snapshot sync remains authoritative; immediate assignment/withdrawal events only wake its existing sync cycle. Broaden typed Question evaluators and Console authoring/results; further Action payload/approval contracts; independent durable per-device Results/history; package/signing delivery and custom Action authoring/approval remain follow-on work. Jobs remain the current execution substrate.
- **P7.4 — complete; Server issue #54 closed.** The shared direct/group resolver and immutable inclusion provenance cover generic Jobs and supported Question, Task and Action Deployments. PR #141 applies the same resolution to Policy assignment plans, pinning exact Policy revisions and snapshotting deduplicated device targets, inclusion sources and group names. Server PR #153 adds idempotent revision-pinned Policy assignments and audited one-way withdrawal (schema v36); Server PR #155 and Agent PR #63 add versioned per-device NATS snapshot sync with strict identity/digest checks and encrypted Agent caching. Merged PR #156 defines active assignment membership semantics: targets remain frozen; group membership changes affect future plans only; changing an active target set requires audited withdrawal and a newly resolved plan. PR #156 also completes plan-level recovery inspection across original/canonical device identities and the focused authorization, membership-change, device merge/removal and cross-device regression coverage. AD/LDAP and Linux-compatible directory-derived attributes are implemented by Server PR #152 and Agent PR #62. Policy language/evaluation/execution remains owner-deferred and is separate from the completed group-targeting contract.
- **Readiness:** early development, not production-ready. Implementation history and CI logs belong in GitHub, not this checkpoint.

## P0-A — Installer / first-install readiness (PROMOTED TO TOP PRIORITY; BLOCKS HOST QUALIFICATION)

**2026-12-14 clean-target recovery correction — implemented and exact-code-head CI-qualified:** Server PR #190 source candidate `a7f52fcac4f0ec8771a46e8d9f6179deeafedf69` and documentation-synchronized head `e9c690342fe2ea2587b0cc7856de62e3a9d39cb8` are validated. The latest docs head passed full Go validation, packaging/build/cross-build, supply-chain, OpenSSH and paired NATS CI in [#49357285875](https://github.com/gitarman94/Euryphos/actions/runs/49357285875) and [#49357296480](https://github.com/gitarman94/Euryphos/actions/runs/49357296480). The source candidate now returns `__EURYPHOS_INITIAL_INSTALL_ARTIFACTS__=none` and exits immediately after a genuinely empty read-only inventory, before requiring `/etc/euryphos/nats` or `/var/lib/nats`. This removes the false partial-install failure on clean machines without weakening the checks for any non-empty footprint. `TestInitialInstallArtifactInspectionScriptAcceptsCleanTarget` executes the real scanner with every production path mapped into an isolated temporary filesystem and a deterministic `getent` stub. Exact commit Go validation/tests/vet, packaging, Server/PKI/Setup builds and Setup cross-compilation, supply-chain scan and OpenSSH 10.6p1 interop passed in [#49356157296](https://github.com/gitarman94/Euryphos/actions/runs/49356157296); paired pinned-NATS Server/Agent lifecycle passed in [#49356174917](https://github.com/gitarman94/Euryphos/actions/runs/49356174917). The runbook is still DRAFT; manual workstation/browser and disposable Debian host gates remain open.

**2026-12-15 Setup workstation lifecycle and browser trust regression — implementation CI-qualified; owner/host gates remain open:** Setup source/test candidate `d36ca5f23c51598fe17c495600f05ac8f23b20f9`; current PR #190 workflow head `646a11f95613fd813a62a49f04cd1cad5f65fea8` (draft/open). The first-install scanner treats only `getent` status 2 as an absent passwd/group key and fails closed on other NSS errors; service-group isolation reuses the verified identities. Setup closes pending SSH authentication material and sessions on graceful or unexpected server exit; its temporary public ML-DSA root PEM is mode 0600, removed at shutdown, and any removal failure is reported with the exact path. New Playwright/Chrome regression exercises untrusted rejection, exact-root trust, rejection after trust removal, and a fresh root after Setup restart. It passed with Playwright 1.66.0 and Chrome for Testing 159.0.8154.59; the setup action is pinned to verified signed release commit `48ad923757ca74d66703209fe939badbdf80f2f4`. Exact-head push Go validation/tests/vet, installer/systemd/SELinux/RHEL checks, Linux packaging, Server/PKI/Setup builds and cross-builds, browser lifecycle, OpenSSH 10.6p1 hybrid/composite interop and supply-chain checks passed in [#49509378580](https://github.com/gitarman94/Euryphos/actions/runs/49509378580); paired pinned-NATS Server/Agent lifecycle passed in [#49509389524](https://github.com/gitarman94/Euryphos/actions/runs/49509389524). Agent remains SSH-free; its documentation-only PR #84 validation passed in [#49381946817](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49381946817). Still outstanding: maintainer approval of the DRAFT operator runbook; same-workstation/profile restart/reconnect and exact browser trust removal; then full Debian 13/systemd/SELinux-Enforcing installation, NATS/Master mTLS readiness, external Agent WSS/TCP 443, retry/rollback and reboot/interruption recovery (#22 before #53). Hosted CI does not satisfy either external qualification. Owner-host execution remains unauthorized.

**2026-12-14 recovery increment — implemented and exact-head CI-qualified:** The recovery flow was introduced in Server PR #190 and hardened through tested source head `dd006b5a0fa1b2bc7c8ff8b09ba6edb5b464e40c`. Exact-head Go validation [#49320080054](https://github.com/gitarman94/Euryphos/actions/runs/49320080054) and paired Server/Agent NATS lifecycle [#49320080207](https://github.com/gitarman94/Euryphos/actions/runs/49320080207) passed. The consumed plan cannot be replayed. The operator must reconnect to the exact SSH host, port, account and verified host-key fingerprint. Read-only inspection checks install/config/data paths, Master/NATS systemd units, service identities and group separation, NATS configuration/data directory ownership and modes, root-owned systemd unit files, and pinned NATS v2.15.3 runtime metadata, architecture-specific archive digest and exact upstream URL, non-symlink metadata, ownership, modes and runtime version. An artifact-free target can be marked `inspected_clean`, after which only a new reviewed/approved plan may be created. A complete footprint can restore base-install state only after the protected manifest, supported single-node SQLite profile, enabled/active Master service, running release identity, explicit management-IP TLS health and SQLite integrity all pass. Partial or ambiguous state remains blocked. NATS mTLS activation and first-administrator readiness are not bypassed. The read-only health probe no longer assumes loopback or a wildcard default.

Recovery tests cover journal reopen, clean/partial/installed outcomes, exact SSH identity, new-plan blocking, malformed artifact responses, both supported NATS architectures, NATS metadata symlink rejection and Bash syntax. The exact-head CI passed Go tests/vet, systemd and installer/deployment checks, Linux packaging, Server/PKI/Setup builds/cross-compilation, OpenSSH 10.6p1 interoperability, supply-chain checks and pinned-NATS integration. These are hosted/fixture results only; no Debian host evidence is claimed and operator action remains none.

**Operator procedure:** [Installer / First-Install Qualification Runbook](INSTALLER_OPERATOR_RUNBOOK.md) — still DRAFT; not authorized for owner execution.

**Recovery integrity hardening — implemented and exact-source-head CI-qualified:** The read-only recovery scanner checks the installer-created /opt/euryphos, releases, components/nats, /etc/euryphos, /var/lib/euryphos, deployment and backups parent directories as real non-symlink directories with exact installer ownership/modes. It checks the root-only euryphos.env, constrains the resolved current release symlink to one direct child of the protected releases directory, and validates active release ownership/modes plus Server/PKI executable files. Manifest retrieval verifies both protected data directories and the manifest's euryphos:euryphos ownership with mode 0600. Regression cases cover valid installed paths, a symlinked configuration parent, incorrect protected-directory metadata and an active release pointer escaping the releases tree. These changes are in tested code head `2303409021886385fdf75dee8b74090a62017662`; the complete push-triggered Go/package/build/cross-build, OpenSSH 10.6p1 hybrid/composite interoperability and supply-chain matrix passed in [#49370120750](https://github.com/gitarman94/Euryphos/actions/runs/49370120750). Paired pinned-NATS Server/Agent lifecycle integration passed in [#49370131478](https://github.com/gitarman94/Euryphos/actions/runs/49370131478). This is source/fixture/CI evidence only; the runbook and real-host/operator gates remain open.

**Status: CI-QUALIFIED IMPLEMENTATION SLICE; NOT READY FOR OPERATOR HANDOFF.** Installer readiness remains first in the dependency order because Gate 0/#22/#53 host testing depends on an installed, Ready deployment. The PR remains draft/open; no owner-host execution is requested.

**Implemented on Server PR #190 tested code head `dd006b5a0fa1b2bc7c8ff8b09ba6edb5b464e40c`:**
- Workstation Setup remains a loopback-only HTTPS application built from source with the pinned Go 1.27.5 toolchain. It connects to the target Server over SSH; hybrid KEX `mlkem768x25519-sha256` and composite host/user signatures `ssh-mldsa44-ed25519` are mandatory. Classical-only peers fail closed.
- The clean-install plan pins the Server source SHA and exact target installer-script SHA-256. The target source-builds Server. This is a development/qualification workflow, not a signed downloadable release; no published signed Server release/Setup package exists at the 2026-12-14 check.
- The target installer treats distribution Go 1.23+ as a bootstrap toolchain, then uses `GOTOOLCHAIN=auto` to select the version pinned in the source `go.mod` (Go 1.27.5 on this branch). Toolchain selection and both builds share an isolated temporary Go module/build cache. The installer does not disable Go checksum verification. A CI regression script checks all three module-aware invocations and prevents reintroduction of executable `GOTOOLCHAIN=local`.
- The reviewed clean-install plan spells out Master + embedded SQLite + required local NATS v2.15.3 and the mandatory identity/configuration, fingerprint-confirmed NATS activation, fingerprint-confirmed Master mTLS activation and first-admin readiness order. The prior “optional NATS” UI wording is corrected.
- After target install, Setup validates the protected service-owned euryphos:euryphos mode-0600 deployment manifest and post-install health over the verified SSH connection. It checks the supported single-node SQLite profile and exposes only generated deployment and Master node IDs. A verified fresh-install target is now marked as an existing Euryphos installation only after the protected manifest passes; this fixes the transition that previously caused every subsequent PKI/NATS action to reject the just-installed target. Failed or unverified installs do not receive that state.
- `cmd/euryphos-setup/first_install_acceptance_test.go` drives the actual Setup HTTP handlers against a local hybrid-SSH fixture. It covers fresh base install, exact installer-byte transfer, post-install health and manifest verification, PKI eligibility, NATS configuration remaining stopped, missing broker, bad NATS/Master fingerprints, denied mTLS probes, inactive-service receipts, both NATS recovery handlers, first-admin refusal while inspection is pending/malformed and success after readiness, failed remote installer and dropped SSH session with durable `needs_inspection` plus replay rejection. The test does not run a real Debian host, systemd service or live target broker.
- The README continues to distinguish its direct source-build shell example from a completed Ready deployment. The draft operator runbook now documents Debian/OpenSSH prerequisites, DNS/IP/firewall layout, the Go module proxy/checksum egress requirement, Setup invocation, PKI/NATS sequence, external Agent test and evidence capture.

**Exact-head CI evidence — code head `a02d20c548272970fee98fac94e89dc4efd9a926`:**
- [Go validation #49303477781](https://github.com/gitarman94/Euryphos/actions/runs/49303477781) passed: module tidiness, the installer Go toolchain guard, Gate 0 collector input validation, `go test ./...` (including the new Setup acceptance tests), `go vet ./...`, Linux installer/deployment shell syntax, isolated Master NATS systemd pre-start recovery, package-manager adapters, SELinux policies, RHEL fail-closed/deployment guards, Linux release packaging, live NATS mTLS/subject authorization, pinned NATS runtime/protected config, provenance checks, Server/PKI/Setup builds and Setup cross-compilation.
- The same workflow's supply-chain job passed SBOM generation, FOSS license policy and Go vulnerability scanning.
- The same workflow's OpenSSH job passed checksum-pinned OpenSSH 10.6p1 hybrid/composite interoperability.
- Paired Server/Agent NATS Agent and certificate lifecycle integration passed in [#49303502598](https://github.com/gitarman94/Euryphos/actions/runs/49303502598).
- Agent main remains unchanged on Go 1.27.5; Agent Go validation passed in [#49268733216](https://github.com/gitarman94/Euryphos-Agent/actions/runs/49268733216).
- CI evidence is source-level and fixture-based. It does not prove the workstation's complete operator experience or target installation under Debian 13, OpenSSH backports, systemd, protected host files, SELinux Enforcing, external TCP 443, reboot or power-loss recovery.

**Remaining work, in dependency order:**
1. Finish runbook maintainer review against the exact pinned code head. Confirm workstation requirements, target composite-key/host-key prerequisites, firewall/DNS/IP layout, Go proxy/checksum egress, PKI ownership, safe stop conditions and evidence collection. Keep the runbook DRAFT until approved.
2. Source-head CI for the first-install recovery hardening passed on `2303409021886385fdf75dee8b74090a62017662` ([Go/package/build/OpenSSH/supply-chain #49370120750](https://github.com/gitarman94/Euryphos/actions/runs/49370120750); [pinned-NATS Server/Agent integration #49370131478](https://github.com/gitarman94/Euryphos/actions/runs/49370131478)). Review the operator runbook and retain the exact SSH journal/target binding and fail-closed artifact checks. The SSH-fixture tests reopen the durable journal and exercise recovery HTTP handlers, but they do not constitute an end-user workstation restart/GUI qualification or real target restart/reboot evidence.
3. Only after those checks and runbook review pass, publish one exact pinned operator command/build revision with the approved runbook. Until then, **operator action is none**.
4. Then run one disposable full Debian 13/systemd VM with SELinux Enforcing and the required OpenSSH 10.6+ hybrid/composite peer. Use real Setup; complete Master/SQLite/NATS installation, both mTLS activations and first-admin readiness; enroll one external Agent over direct NATS WSS/TLS TCP 443; test rollback, restart, reboot and interrupted recovery. This primary run supplies overlapping #22/#53 host evidence. Proxmox LXC and cloud profiles remain separate.
5. After P0-A's installed deployment is repeatable, finish the remaining Gate 0 host tests: observed hybrid TLS negotiation and TLS 1.2/classical-only rejection on real listeners, external DNS/firewall/routing and Agent reachability, installed NATS binary provenance, runtime/trust inventory and outstanding owner decisions including #107.

**Acceptance:** a first-time operator follows the approved procedure from a clean workstation and disposable supported Debian 13 host; the single-node deployment reaches Ready only after local NATS and Master mTLS probes pass; first administrator creation is readiness-gated; an external Agent connects over direct WSS/TLS TCP 443 with the approved hybrid TLS profile; retry, interruption and reboot recovery pass; evidence is captured without exporting private keys or secrets. Hosted CI does not close this host-qualification gate.
## Active work queue — 2026-12-15

Use this as the short, ordered to-do list. Detailed acceptance criteria and subsystem requirements remain in their owning P-sections; closed issues and merged implementations are not active tasks.

1. **P0-A — installer / first-install readiness.** Server PR #190 is draft/open at workflow head `646a11f95613fd813a62a49f04cd1cad5f65fea8` (Setup source/test candidate `d36ca5f23c51598fe17c495600f05ac8f23b20f9`). Exact-head push Go validation, tests/vet, installer/systemd/SELinux/RHEL guards, Linux packaging, builds/cross-build, real Chrome/NSS browser trust lifecycle, OpenSSH 10.6p1 hybrid/composite interoperability and supply-chain checks passed in [#49509378580](https://github.com/gitarman94/Euryphos/actions/runs/49509378580); paired NATS Server/Agent lifecycle passed in [#49509389524](https://github.com/gitarman94/Euryphos/actions/runs/49509389524). Agent runtime remains unchanged and SSH-free. Next dependencies remain DRAFT runbook maintainer review, actual owner-workstation/profile restart/reconnect and trust removal, then disposable full Debian 13/systemd/SELinux-Enforcing installation, NATS/Master mTLS readiness, external Agent WSS/TCP 443, retry/rollback and reboot/interruption recovery. No owner-host action is authorized before runbook approval.
2. **P0.0 / PQC mandatory foundation — Server #183.** Gate 0 remains open and Gate 1 stays blocked. Continue the source/runtime/exception inventory. Defer host-based Gate 0 collector execution until P0-A provides a repeatable installed deployment. After P0-A, qualify installed hybrid/composite SSH peers and key migration/rollback; run hybrid TLS positive and downgrade-negative tests on the real NATS listeners; verify external Agent, public TCP 443, binary provenance, reboot/interrupted recovery and obtain #107 owner decisions. Follow #183; do not change live identity hierarchies or claim production readiness.
3. **#22 → #53: disposable Debian 13 qualification.** Once P0-A is met, use the same primary full Debian 13/systemd VM run to cover clean Setup install, Master/NATS activation/readiness, first-admin creation, installer retry, NATS-only enrollment, failure/rollback, Setup/SSH interruption and reboot/pre-start recovery. Merged PR #168 supplies injected-effect CI coverage but not host evidence. Proxmox LXC remains a separate compact-profile qualification and cannot substitute for the full-system result. Keep #22 open until the primary host evidence is recorded; #53 depends on it.
4. **P3.1.1e / Server #173: final Agent HTTPS compatibility retirement — RELEASE BLOCKER.** Owner direction is NATS 100% or nothing. Paired Server #175 / Agent #72 move Force Cancel, work receipts, progress/results, running-claim heartbeat and claim/tombstone resolution to authenticated NATS; Server #177 / Agent #74 move renewal staging to NATS; Server #178 / Agent #75 move activation/rollback/finalization to NATS with detached P-256 proof-of-possession; Server #180 / Agent #77 move signed CRL bootstrap and refresh to NATS. The CRL HTTPS endpoint/client are removed. Remaining work is remove Agent ServerURL/AgentAPIURL and unused HTTP request/client compatibility, retire Server device-mTLS listener/routes once shared handler dependencies are removed, align installer/config/README, then complete the final source audit. No Agent HTTPS primary or fallback is approved; browser/admin/Setup HTTPS stays unchanged.
5. **#107: CRL lifecycle policy and qualification.** Obtain owner decisions for stale-CRL freshness and already-established-session behavior, complete the Server/Agent TLS/NATS auth-consumer inventory, and qualify CRL replacement/distribution/restart/reboot/recovery on the disposable Debian 13 reference host.
6. **P0.4 lifecycle breadth.** Broaden typed Question evaluators and Console authoring/results; add further Action payloads only with approved parameters and per-operation safety policy. Policy language/evaluator/execution remains owner-deferred.
7. **#108 and release evidence.** Maintain the single cross-repository regression/readiness inventory. Complete native Windows installer/service/DPAPI qualification, other supported Linux distribution runtime qualification and repeatable fleet-load/failure baselines. Cross-compilation and hosted CI do not close host-level gates.


## P0 — Continuous source/spec audit and safe corrections (parallel workstream)

**Purpose:** Reconcile the Server and Agent repositories with current owner-approved requirements one subsystem at a time. Preserve sound tested foundations and correct specific mismatches with focused regression tests.

This is not a full-rewrite authorization and is no longer a hard gate in front of dependency-ready feature work. Keep the audit moving in small slices (one subsystem or boundary per change); do not block the NATS enrollment dependency chain on an exhaustive inventory of unrelated UI, installer or worker code.

### P0.0 — Mandatory PQC foundation (owner requirement; Server #183)

**Status: GATE 0 IN PROGRESS — initial source inventory recorded; Gate 0 is NOT closed.** Source/CI work can continue, but real-host Gate 0 execution is blocked until P0-A installer/operator readiness provides a repeatable installed deployment and instructions. The cross-repository findings and exact remaining closure items are in the [Server continuation handoff](PROJECT_HANDOFF.md#gate-0-initial-cross-repository-inventory-2026-12-11). PQC remains an immediate development prerequisite, not a future enhancement. Follow the ordered gates in [Server issue #183](https://github.com/gitarman94/Euryphos/issues/183).

- **Gate 0 — inventory/profile (IN PROGRESS; OPEN):** The canonical source/algorithm inventory and exception register are in [CRYPTO_TRANSPORT_PROFILE.md](CRYPTO_TRANSPORT_PROFILE.md). Owner policy requires TLS 1.3 with the assigned hybrid group on every Euryphos TLS leg, including inter-server/NATS links and private networks; no classical TLS fallback or downgrade is allowed. Current endpoint groups remain `SecP384r1MLKEM1024` on Agent↔NATS and Server↔NATS, and `X25519MLKEM768` on browser/admin and local Setup HTTPS. The local Setup HTTPS identity uses an ephemeral ML-DSA-44 root CA signing a separate ML-DSA-44 localhost leaf; only the public root PEM is written temporarily, and no ECDSA certificate fallback is allowed. The headless Chrome/NSS trust-lifecycle regression passes on Chrome 159.0.8154.59 and Playwright 1.66.0 at Server PR #190 head `646a11f95613fd813a62a49f04cd1cad5f65fea8`; owner-workstation/profile qualification remains open.
- **Gate 1 — transport baseline (blocked until Gate 0 closes):** after all Gate 0 owner, source/runtime, trust/exception and disposable-host acceptance criteria pass, prove negotiated hybrid ML-KEM TLS 1.3 on Agent-to-NATS WSS and every deployed Server/NATS leg. The current generated single-node broker has no cluster/leaf-node/gateway routes; any future broker or Server interconnection must use TLS 1.3 and an approved hybrid group even on private networks. Keep endpoint-specific groups: `SecP384r1MLKEM1024` on Agent↔NATS WSS and Server↔NATS TCP, and `X25519MLKEM768` on browser/admin and local Setup HTTPS. Capture actual negotiated TLS version/group and authenticated peer identity with secret-safe diagnostics; reject classical-only peers against the real pinned broker. Verify reconnect, broker restart/rotation and performance. A TLS handshake on Windows can be tested independently, but production certificate-authenticated Windows Agent sessions remain blocked until Gate 2 defines and implements PQ-ready device key storage and identity support; do not add a new ECDSA-only Windows identity path. Gate 1 must not be merged or deployed ahead of Gate 0 closure.
- **Gate 2 — signatures and identity:** implement/evaluate ML-DSA certificates and signatures for device/Server/recovery PKI, CRL, updates/packages and recovery artifacts; resolve NATS NKEY/JWT Ed25519 compatibility through a supported ecosystem design. This gate precedes expanding identity, PKI, recovery, trust and signing features.
- **Gate 3 — qualification:** complete end-to-end lifecycle, downgrade/replay/rollback, recovery, performance, supported-platform and applicable FIPS 140-3/government-profile evidence before production.
- No silent downgrade, automatic classical-only fallback, proprietary cryptography or unowned indefinite classical exception. Do not rotate existing live hierarchies until the corresponding proof and rollback are complete.
- Independent product work may continue only where it does not deepen classical-only assumptions. New cryptographic interfaces must be crypto-agile and align with the approved profile.

### P0.1 — Full source and specification audit
**Status: IN PROGRESS.** Initial repository/source map and major requirement mismatches are identified; the file-level audit and dependency/test matrix are not yet complete.
- Inventory every source package, executable, API route, database table/index, background worker, NATS integration, UI view, installer, test, build workflow and documentation file in both repositories.
- Cross-check each against the Owner Decision Register, Owner Working Agreement, Product Manual, this backlog and the latest owner discussions.
- Produce a file-level matrix: aligned/preserve, modify, replace, remove, missing, security concern, test gap, documentation mismatch.
- Record dependencies and migration/compatibility risks before changing persistent data or public contracts.

### P0.2 — Correct existing architecture and boundaries

**Implemented foundations:** HTTPS-only Server ingress; protected Master/NATS identity and controlled activation/recovery; restricted NATS enrollment; UUID-bound device certificates; outbound device-mTLS WSS and per-device ACLs; durable SQL outbox/encrypted Agent inbox; acceptance, Server-enforced TTL, results/progress and Force Cancel.

**Remaining:** NATS-only Agent transport migration (#173); full Debian 13 VM/bare-metal Setup and installer qualification (#22/#53); qualify public WSS only after Setup provisions DNS/SAN, trust and ingress; complete supported Windows and Linux distribution qualification. Durable acceptance, device presence and Policy snapshot synchronization are on both mains. The supported reference profile remains Master + local SQLite + local NATS.

### P0.3 — Plain Server-owned instruction TTL and durable acceptance

**Implemented:** durable claim acceptance; optional `jobs.delivery_ttl_seconds`; persisted Server-owned claim deadlines; Server-clock enforcement at first acceptance; encrypted Agent persistence; and idempotent retry after a lost acceptance acknowledgement. A first acceptance after the deadline is rejected. An acceptance already recorded before expiry remains valid after the deadline.

**P0.3.1 / #95 — COMPLETE:** deterministic TTL-boundary tests and paired pinned-NATS lost-acknowledgement, restart and replay qualification passed; #95 is closed.

**P0.3.2 / #96 — removed by owner decision:** do not add a separate ML-DSA-87 key, signer registry, signed TTL manifest, Agent trust snapshot or Setup signer lifecycle. Those mechanisms were unnecessary for a time-based TTL and have been removed from the implementation. No offline signer-age policy or Debian signer-host qualification is required. Instruction code-signing certificates remain a separate P0.4 requirement.

The Server remains authoritative for TTL. The Agent persists received work before requesting acceptance and clears an unaccepted local claim only after the Server returns `410 delivery_expired`. Force Cancel host/race qualification remains separate.

### P0.4 — Rework existing data model and operator interface

- Keep `jobs/job_targets/job_alerts` as the transitional execution substrate. First-class objects must link to it until a tested replacement preserves delivery expiry, acceptance, results/progress and Force Cancel.
- **Implemented:** first-class Instructions with numbered revisions, explicit dispatch, immutable target provenance, audit history and a Console workspace. PR #131 adds the built-in Actions catalog: eight operation descriptors, current Agent executor/platform coverage, immutable metadata revisions and exact Action revision links on Instruction revisions. PR #132 validates both Instruction and legacy generic Job dispatch using the pinned/current Action revision and refuses unimplemented operations or targets whose recorded OS family is unsupported/unknown, before creating execution jobs. Historical `darwin` metadata is normalized to the Agent's `macos` enrollment value without rewriting prior revisions. Existing generic Jobs remain the execution substrate.
- **Partially advanced:** Per-device execution results are exposed over the existing `job_targets` records. Merged Server PR #165 (schema v38) adds immutable per-device source/revision execution records and a common administrator-only paginated Results API across Instructions, Questions, Actions, Task steps and direct Job invocations, with migration backfill. Merged Server PR #166 centralizes creation of the underlying Job, target/provenance and common execution-index records in the caller's SQLite transaction. The Job target remains the current result/status source; this is a common index/materializer, not yet an independent durable Results lifecycle or a replacement for Jobs/job_targets.
- **Implemented by merged PR #139:** first-class Question definitions with immutable revisions; persistent Policy definitions with immutable revisions and no delivery TTL; Task workflows with immutable ordered revisions that pin exact Question/Action revisions and store the owner-approved failure mode; and planned Deployments for exact Question/Task/Action revisions. Deployment creation applies the shared direct/group target resolver and stores immutable deduplicated device targets, all inclusion-source provenance and group-name snapshots. Task/Action plans reuse fail-closed Action implementation/platform checks. Administrator APIs and additive SQLite schema v29 are on main. Planned Deployments do **not** enqueue or execute work; they expose the next integration boundary without duplicating Jobs.
- **Implemented by merged PR #142:** a bounded `kind=inventory` Question evaluator pins the selected immutable Question revision, resolves direct/group targets and creates the existing `inventory.refresh` Job per target. Successful Job results atomically snapshot only allow-listed device inventory fields into immutable per-device Question answers; failed/expired/cancelled targets receive no answer. The implementation reuses existing Job delivery expiry, acceptance, progress, cancellation, NATS outbox and result handling. Unsupported Question kinds/fields fail closed. Additive SQLite schema v31 records dispatch/Job/Question/Action-revision pins and immutable answers. All Go tests/vet, Linux packaging, pinned-NATS integration, installer provenance, Server/PKI/Setup builds/cross-compilation, and SBOM/license/vulnerability checks passed in PR CI. Post-merge main validation remains separate.
- **Implemented by merged PR #144 (2026-12-09; squash commit `f4324bd054bb871d4f79e6d0cdcb955ea0c880c6`):** adds schema v32 for durable Task runs, per-device targets and ordered step history; activates planned Task Deployments; queues one existing Job per device per step through the durable NATS outbox; captures Question steps through the existing inventory Question dispatch; and advances each device through exact pinned steps from Job result/expiry/Force Cancel/administrator-indeterminate outcomes. The stored `stop_on_error` / `continue_on_failure` mode is applied per device. Activation validates all pinned steps and target eligibility before creating work. Task-run list/detail APIs expose per-device progress, step pins, linked Question dispatches and target provenance. Regression tests cover sequential execution, idempotency, both failure modes, expiry, indeterminate resolution, and Deployment execution-state visibility. Go tests/vet, platform/installer checks, Linux release packaging, server/PKI/Setup builds and cross-compilation, SBOM/license/vulnerability scanning, and live Agent-to-Server NATS mTLS enrollment passed in PR CI. PR and post-merge main validation passed.
- **Implemented by merged PR #145 (2026-12-09; squash commit `55af6c3c921582de90e8638fbb4abf4df96f3eba`):** adds additive SQLite schema v33 with immutable `action_payload_json` on Task revision steps. Task Action authoring accepts a typed `payload`; `service.control` uses the existing Job contract (`service_name`, `operation`) with strict unknown-field rejection and the existing service-name/operation validation. The immutable payload is visible in Task revision and run detail APIs and is forwarded into the existing Job payload for Agent execution. Existing revisions upgrade with `{}`; Question steps cannot carry Action payloads, and Actions without a defined payload contract reject non-empty parameters. Regression tests cover invalid/missing/unknown parameters, revision immutability, Task-to-Job-to-Agent delivery, and v32-to-v33 additive migration. Go tests/vet, platform/installer checks, Linux release packaging, Server/PKI/Setup builds and cross-compilation, SBOM/license/vulnerability scanning, and live Agent-to-Server NATS mTLS enrollment passed in PR CI. Post-merge main validation remains separate.
- **Implemented by merged PR #146 (2026-12-09; squash commit `8d63ace5527724307b906f035db6b07680f7875a`):** activates planned Action Deployments for the parameter-free, read-only built-ins `inventory.refresh` and `patch.scan`. Schema v34 adds an immutable dispatch record pinned to the exact Action revision and Job. The generic Deployment activation route now dispatches Task and Action plans; Action activation validates revision/platform eligibility and any explicit `approval_required` metadata, creates one multi-target Job, copies immutable direct/group target provenance, and queues the existing NATS outbox in the same transaction. Repeated activation returns the same dispatch/Job, and Deployment list/detail expose execution state. `service.control` remains blocked in Action Deployments until a typed Deployment payload exists; `patch.install` remains blocked pending the owner-approved per-Action approval policy. Question Deployment activation and cancellation/retry/recovery are not implemented by this slice. PR CI passed: Go tests/vet, Linux packaging, NATS mTLS/subject-authorization integration, Server/PKI/Setup builds/cross-compilation, installer/platform checks and SBOM/license/vulnerability scan. Post-merge main validation is running separately.
- **Implemented by merged PR #147 (2026-12-09; squash commit `2a914b8c957479380dd84e503e7ef745117c7c9f`):** activates planned Question Deployments for the existing bounded `kind=inventory` evaluator. Additive SQLite schema v35 adds an immutable link from the Deployment to its normal Question dispatch. Activation uses the Deployment's frozen device/group/provenance snapshot rather than re-resolving membership, validates the current `inventory.refresh` Action revision against every target, creates a multi-target Job, and enqueues the existing NATS outbox in the same transaction. The normal `question_dispatches` record is created, so successful Job results reuse the existing atomic immutable-answer capture and dispatch/results APIs. Deployment list/detail expose Question dispatch and Job state; repeated activation is idempotent. Unsupported Question kinds fail closed. PR CI passed Go tests/vet, Linux packaging, NATS enrollment, platform/installer guards, Server/PKI/Setup builds and cross-compilation, and SBOM/license/vulnerability scanning. Post-merge main validation passed.
- **Implemented by merged PR #150 (2026-12-10; squash commit `3c6c252df2b3c1262c0317b7aad45688adeba401`):** adds `POST /api/v1/jobs/{job}/targets/{device}/retry` for one Job target in `indeterminate` state. The administrator must provide the exact previous claim ID, a reason and explicit confirmation that the previous execution stopped. It reuses the existing `safeJobRetry` allowlist (read-only `inventory.refresh` and repeatable `service.control` desired-state operations), blocks any existing Force Cancel target record, clears the old claim and acceptance state, recalculates the Job aggregate and inserts a targeted device-scoped NATS work-available outbox message in one transaction. The retry audit record is also used by claim resolution to authorize retirement of that exact old Agent journal; late results from that claim are rejected. For Task Jobs, only the matching indeterminate step/target is reopened; no later step or successful peer is replayed, and the existing Task progression resumes only after the retried step succeeds. Regression tests cover mixed peer outcomes, per-device outbox delivery, old-claim retirement/fresh claim/late-result rejection, Task step recovery, unsafe-action rejection, missing stopped confirmation and Force Cancel conflict. No schema or Agent protocol change. PR push/pull Go validation #5389/#5390, supply-chain scans and pinned-NATS integration #471 passed. Post-merge main validation remains separate.
- **Merged PR #156:** adds plan-level recovery inspection for partial Deployments and offline, unstarted or unavailable targets, carries Task step history through merged device identities, and exposes manual-review outcomes without automatic replay. **Remaining:** durable Job acceptance (#61/#158), execution-start acknowledgement (#64/#159), Job claim acquisition (#65/#160) and inventory upload/history (#161/#66) are merged on both mains. Broaden the typed Question/query evaluator catalog beyond bounded inventory, and add the Console authoring/results workspace on the same instruction lifecycle; define typed payload contracts for additional Actions only as their parameters are approved; custom Action/script package authoring and manifest/signing contract; authoring subsequent Action revisions; owner-defined per-Action approval policy and enforcement; owner-defined Policy language/evaluation/execution semantics; independent durable per-device Results and history; revision restoration/rollback; broader Console restructuring. Policy language/runtime remains owner-deferred.
- Server schema initialization remains in Go. PR #139 adds first-class object and Deployment tables (schema v29); PR #141 adds immutable Policy assignment plans (schema v30); PR #142 adds immutable Question dispatch/answer tables and triggers (schema v31); merged PR #144 adds Task run lifecycle tables (schema v32); merged PR #145 adds Task Action payload storage (schema v33); merged PR #146 adds Action Deployment dispatch records (schema v34); merged PR #147 adds Question Deployment dispatch links (schema v35); merged PR #153 adds Policy assignment lifecycle tables and one-way withdrawal triggers (schema v36); PR #162 adds the durable per-device Policy wake outbox and indexes (schema v37). Merged PR #155 adds the versioned Policy snapshot NATS contract without a schema change; paired Agent PR #63 stores snapshots in the encrypted local journal. PRs #148, #149, #150 and #154 reuse existing Force Cancel, audit, Job target and NATS outbox infrastructure; none adds a schema version. Preserve the additive upgrade path and existing data; no separate migration SQL file.

### P0.5 — Correct PKI and certificate lifecycle defaults

**Implemented:** purpose-bound certificate validation, protected CA/key custody, Setup issuance and staged endpoint renewal. Endpoint leaves default to 365 days with a configurable 90-day renewal window; internal service leaf defaults remain separate.

**Implemented:** staged-key proof-of-possession activation, persisted 30-minute previous-identity overlap, Server rollback/finalize transitions, protected Agent key backups, local cutover, replacement-identity NATS reauthentication and interrupted-operation recovery. The Agent does not finalize until the replacement NATS session is ready.

**Server groundwork implemented:** an administrator-only, paginated `GET /api/v1/maintenance/retired-device-certificates` inventory exposes the previous public certificate chain and bound serial/fingerprint only for finalized rotations; staged and rolled-back rotations are excluded. The Maintenance Certificates view exposes the same read-only inventory. No CRL mutation occurs in the Server.

**Implemented in merged PR #128:** Setup consumes the separate short-lived read-only retired-device inventory capability, pages finalized rotation records, and creates a typed approval bound to the device UUID, rotation UUID and exact public chain digest. The root-only PKI helper independently verifies the exact certificate against the installed intermediate and Master SQLite rotation record, rejects current/rolled-back/changed identities, and appends the approved serial to the protected signed CRL. Setup verifies the newer CRL and supports interrupted/uncertain-result reconciliation. The Server application does not receive CA private-key access.

**Remaining:** obtain the CRL freshness and already-established-session policy decisions; complete the Server/Agent TLS/NATS client-auth consumer inventory; qualify CRL replacement, distribution, restart/reboot and Agent recovery on disposable Debian 13 (#107); complete Windows-native DPAPI key protection and mTLS qualification. Broker-side Master CRL authorization through the isolated NATS callout is implemented and CI-qualified by PR #136.

Staging must never replace or revoke the active endpoint identity. Keep endpoint, browser and internal-service certificate profiles separate.

### P0.6 — Correct enrollment, authorization, grouping and transport security

**Implemented foundations:** restricted NATS enrollment, UUID-bound device identity, outbound device-mTLS WSS/ACLs, mandatory HTTPS ingress, optional static/dynamic groups and shared direct/group resolution for generic Jobs. Installed-software inventory remains separate from OS patch management.

**Remaining:** Question/Task/Action planned targeting is on main, and the revision-pinned Policy assignment/one-way withdrawal lifecycle is implemented by Server PR #153; versioned per-device Policy snapshot sync is implemented by Server PR #155 and Agent PR #63. Policy language/evaluation/execution remains owner-deferred; active Policy assignment membership semantics are defined by the frozen-target contract (changes apply to future plans; existing targets change through withdrawal/new assignment). Focused operation-level authorization, cross-device credential denial and device merge/removal coverage are merged by PR #156; granular operator RBAC remains. AD/LDAP and Linux directory attributes have implementation coverage (Server PR #152 / Agent PR #62); Debian 13 NATS installer/Setup qualification (#22/#53), NATS-only Agent transport migration (#173), and public WSS after Setup trust/recovery qualification remain.

**Acceptance:** prove direct targeting without group membership, overlapping/empty groups, membership changes, RBAC denial, cross-device denial, installer bootstrap and disconnect/restart recovery.

### P0.7 — Documentation and sequencing — COMPLETE FOR THIS PASS

Active status and remaining work are kept here. Merged implementation and CI history stays in GitHub; current source boundaries and continuation notes stay in Project Handoff. Owner-approved requirements below remain normative and are not removed as completed work.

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
- **Check-in synchronization:** core device facts and queued results are reconciled on check-in. The versioned Policy snapshot contract (Server PR #155 / Agent PR #63) fetches the device's active, exact-revision assignment set over NATS, uses a SHA-256 digest for unchanged responses, validates before replacing the encrypted local snapshot, and never evaluates or executes definitions. Routine-cycle sync is implemented, and assignment/withdrawal changes now trigger an immediate device-scoped wake (Server PR #162 / Agent PR #67). Administrator Questions/queries are typed one-time instructions on the shared Job/NATS execution path, not a separate request contract. Do not activate or execute Policies until the owner approves the language, evaluator, triggers and execution-context semantics.
- **Policy triggers and context:** policies have service-start and/or system-event triggers, may skip service-start execution, and can run as the Agent service identity or logged-in user. Exact context selection and event catalogue remain open.
- **Local storage:** encrypted local SQLite holds Agent execution state. The current PendingJob journal uses AES-256-GCM; Unix key files are owner-only and Windows key material uses DPAPI. Extending this protection and schema to policy, result and collected/exchanged data remains open.

**Important:** the backlog still contains implementation and qualification work for much of this scope. Owner approval of a requirement must never be reported as implementation, test completion or production qualification.

- **Component-independent deployment (DEC-087):** Master, SQL database and NATS are independently deployable roles. Any supported combination of co-location and separation is valid; all three may run together, each may run separately, or two may share a host while the third is remote. The deployment environment determines placement. This is one product architecture, not separate small/enterprise editions. The current embedded SQLite implementation remains local-only; remote SQL requires a supported client/server backend and is not yet implemented. An external SNI-aware L4 load balancer is optional and can distribute new Agent TLS connections across a NATS pool using TLS passthrough.

## Authority and product workflow

Owner decisions and unresolved questions are recorded once in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md). Do not duplicate the decision register here.

The operator workflow is install, secure, connect, manage and maintain:
- **Setup:** install, repair and upgrade the supported deployment.
- **Maintenance:** accounts, certificates, service health, settings, database operations, backups and audit.
- **Main Console:** fleet inventory, groups, Questions, Actions, Tasks, Policies, Deployments and Results.
- Browser, administrator API and Setup use HTTPS. Agent management uses outbound NATS over WSS/TLS on TCP 443; private broker links use NATS/TLS.
- No plaintext fallback or second manual approval after valid authorized enrollment.

## Milestone operating model

- Deliver one small, independently verifiable outcome per PR; avoid unrelated refactoring and file-by-file fragmentation.
- Keep production changes, focused success/failure tests, required CI and necessary documentation together.
- Separate automated/CI evidence from disposable-host qualification. Never substitute mocks or CI builds for real-host evidence.
- Record unavailable environments or owner decisions explicitly. Continue dependency-ready work without claiming the missing qualification.
- Validate the final PR head, fix failures, then update the backlog and Project Handoff with current status, evidence and the next dependency-ready task.
- Distinguish implemented, tested, CI-passed, host-qualified and production-ready.
- Preserve project constraints: Go-first, SQLite, Debian 13 Proxmox reference deployment, separate Agent repository, no required Docker Compose/PostgreSQL, no unapproved live/destructive changes and explicit recovery.

## Implemented baseline — concise reference

Server and Agent main branches already contain the following foundations; do not recreate them:
- HTTPS-only Server UI/API/Setup ingress; PKI identities, protected key storage and staged certificate operations.
- Hardened NATS service, restricted bootstrap, outbound device-certificate WSS, per-device ACLs and pinned-broker tests.
- Fleet inventory/history, static/dynamic groups, administrator/session safeguards, audit and Maintenance.
- SQL outbox, encrypted Agent inbox/journal, durable acceptance, Server-enforced TTL, results/progress/leases and Force Cancel.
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

Current source-level boundaries and code navigation are maintained in [PROJECT_HANDOFF.md](PROJECT_HANDOFF.md) to avoid duplicating the live architecture summary here.

## P1 — Separate Setup, Maintenance and fleet management

### P1.2 Additional topology and deployment-profile support
- Current executable profile: one Master with embedded SQLite and co-located NATS. Controlled broker/Master-mTLS activation is required before a deployment is Ready; dedicated remote SQL/NATS placement is not yet supported and must not be advertised as selectable in Setup.
- Keep Custom and all unimplemented component-placement choices disabled. Enable a choice only after its installer, runtime integration, certificate/trust handling, health checks, update path and rollback behavior are implemented and tested together.
- With local NATS runtime already implemented, add dedicated remote broker placement and a supported external database backend only after their identities, trust, installers, health checks and recovery paths exist.
- Complete multi-node validation for DNS, package-repository and inter-node connectivity, resource capacity, certificate trust and component/version compatibility before any host is mutated.
- Do not silently SSH to remote hosts, copy their private keys or provision them without a separately approved remote-host workflow.
- Acceptance: every selectable deployment profile and component placement has an end-to-end installation, verification and rollback test; unsupported combinations remain disabled or are rejected before mutation.

### P1.4 Main Server → Maintenance

**Remaining:** constrained host service controls with authorization/rollback; scheduled database maintenance, retention and archive/offload; automated restore drills; stronger tamper-evident/off-host audit; and the certificate/CRL qualification gates tracked under P0.5/#107.

**Acceptance:** Maintenance APIs are authorized and CSRF-protected as appropriate; backup/restore preserves integrity and a recovery copy; host recovery does not rely on an unauthenticated browser reset; Setup actions require the single-use handoff and verified SSH host key.

### P1.5 Manifest-driven reconfiguration and update orchestration

**Remaining:** disposable Debian 13 product-update/rollback/backup-restore/reboot/uninstall drill; publish and consume an approved tagged release; complete RHEL-family/SELinux host qualification; add multi-node orchestration only after each role has a tested installer, identity, health, upgrade, rollback and recovery contract.

**Guardrails:** no OS package upgrade or host reboot as part of an Euryphos app update; use verified SSH host keys; keep private credentials out of manifests/journals; reject unsupported platforms/topologies before mutation.

## P2 — Certificate and service trust infrastructure

The P1.6 implementation sequence advances this platform-independent PKI/TLS workstream. Certificate purposes and validation rules must not depend on Debian paths, APT packages or a particular service manager.

### P1.6.1 Purpose-bound X.509 identity validation — IMPLEMENTED

Purpose-specific validation covers browser HTTPS, internal service and endpoint/device identities. Keep identity validation independent of OS paths and service-manager behavior.

### P1.6.2–P1.6.4 — CA custody, Setup issuance and runtime trust

**Implemented:** offline-root/online-intermediate custody, host-generated service keys, protected role-separated storage, Setup issuance/import, staged certificate operations, NATS identities and controlled service activation/recovery.

**Invariants:** private keys stay on destination hosts; the offline root never resides on the Master; the Server process cannot read CA signing keys; mismatched existing identity material is never overwritten; replacement requires explicit approval and health-checked activation.

**Remaining qualification:** Debian 13 filesystem/service ownership, SELinux/RHEL enforcement, interrupted writes, root/intermediate backup recovery, real listener handshakes, endpoint rotation recovery/cutover/rollback on real hosts and CRL policy/host qualification.

## P1.7 — Cross-distribution Linux server deployment

**Implemented:** Debian APT and RHEL-family DNF/RPM packaging, OS support gating, signed artifact/provenance checks and SELinux policy packaging.

**Remaining:** qualify Debian 13 install/upgrade/rollback/backup-restore/reboot/recovery/uninstall; qualify RHEL 9 with enforcing SELinux; then qualify RHEL 10, Rocky 9/10 and AlmaLinux 9/10 separately. Record exact image, architecture, policy version and AVC evidence. Never use permissive mode or broad host upgrades to pass.

## P3 — Modular server deployment and persistent messaging

### P3.1 Internal NATS messaging and broker placement

- **Implemented:** NATS service/packaging, protected Master identity, auth-callout, restricted bootstrap, device mTLS/ACLs, outbox/inbox and live Agent messaging.
- **Remaining:** public WSS/DNS/SAN and external routing; Debian 13 installer/Setup qualification (#22/#53); migrate remaining certificate control paths to NATS; later broker placement and cluster lifecycle. Job claim acquisition (#160/#65), execution-start acknowledgement (#159/#64), durable acceptance (#61/#158), inventory upload/history (#161/#66) and assignment/withdrawal Policy wake (#162/#67) are merged on both mains. Device presence and Policy snapshot sync are already NATS-based.
- SQLite remains the current durable business source of truth. Broker delivery is not proof of receipt or completion; Agents remain outbound-only with unique revocable identities.
- **Messaging maturity gap:** current implemented work delivery uses a Server SQL outbox with Core NATS and the Agent encrypted local journal. The approved target assigns transient events to Core NATS, durable instruction/acknowledgement/result streams to JetStream, and immutable package content to JetStream Object Store. JetStream business consumers/streams and Object Store package delivery are not implemented; do not describe the current Core NATS path as completing that target. Preserve SQL transaction authority and Agent crash/restart recovery while designing and qualifying the JetStream path.
- Agent edge transport is WSS/TLS on TCP 443; private links use NATS/TLS. Complete trust, health, upgrade, rollback and recovery before enabling remote broker placement.

### P3.1.1 — Agent bootstrap, device certificates, NATS push and check-in

**Implemented on main:** restricted NATS enrollment, Server-assigned UUID/device certificates, outbound device-mTLS WSS and ACLs, SQL outbox/Core NATS notifications, encrypted Agent inbox, durable results/progress/job heartbeats/Force Cancel, versioned device-presence heartbeat request/reply, and revision-pinned per-device Policy snapshot sync. Agent PR #59/#60 and Server PR #151 make routine presence NATS-only with no HTTPS heartbeat fallback; Server PR #155 and Agent PR #63 implement Policy snapshot request/reply and encrypted Agent cache. Pinned-NATS integration proves both paths against real Server/Agent processes.

**Completed — durable Job acceptance transport:** Server [PR #158](https://github.com/gitarman94/Euryphos/pull/158) is on main as `ba12b124`; Agent [PR #61](https://github.com/gitarman94/Euryphos-Agent/pull/61) is on main as `93d81db`. The versioned job_acceptance / job_acceptance_ack request/reply contract uses the authenticated per-device .results subject. Server reuses the existing transactional acceptJob handler, preserving Server-clock expiry, exact claim binding, stable acceptance ID/timestamp, idempotent retry and the existing audit record. Agent persists the receipt before sending and production has no HTTPS acceptance fallback. The paired pinned-NATS integration passed before merge and again on Server main; post-merge Server Go validation/supply-chain and Agent Go/vet/build/supply-chain/Windows checks passed.

**P3.1.1e / Server #173 — NATS-only Agent data plane: no Agent HTTPS or fallback**

**Merged paired NATS-only transport increment (Server PR #175 / Agent PR #72):** Force Cancel delivery, encrypted tombstone replay and correlated outcomes; durable work-notification receipt ACK/retry; ordinary Job progress and terminal result delivery; running-claim heartbeat renewal; and old-claim/tombstone retirement/reconciliation now use authenticated per-device NATS without HTTPS fallback. The Server retains authority for `retain`, `retire` and `retire_if_not_started` claim decisions. The Agent persists pending work/progress/results/tombstones in encrypted local state and retires them only after correlated positive NATS acknowledgements. The Agent-facing Force Cancel queue/outcome and old-claim-resolution HTTPS routes are absent with 404 regressions. Exact-head Agent Go/Windows/supply-chain checks and Server Go/supply-chain/live pinned-NATS checks passed before merge. Renewal staging is also merged in paired Server PR [#177](https://github.com/gitarman94/Euryphos/pull/177) / Agent PR [#74](https://github.com/gitarman94/Euryphos-Agent/pull/74), using the existing Server SQL transaction/idempotency and protected Agent key/CSR persistence. Merged paired Server PR [#178](https://github.com/gitarman94/Euryphos/pull/178) / Agent PR [#75](https://github.com/gitarman94/Euryphos-Agent/pull/75) migrate activation/rollback/finalization with P-256 proof-of-possession. Current exact-head Server Go/supply-chain and pinned-NATS checks and Agent Go/platform/Windows/supply-chain checks passed. Paired Server PR #180 (`b9befb01`) / Agent PR #77 (`f0d11547`) are merged. Signed Server CRL bootstrap and correlated refresh now use authenticated per-device NATS; the HTTPS device CRL route and Agent HTTPS CRL client are removed. Exact-head Server Go/vet/build/packaging/supply-chain and live pinned-NATS checks passed; Agent Go/vet/Linux+Windows+macOS builds/supply-chain and pinned-NATS checks passed. #173 now remains for removal of Agent ServerURL/AgentAPIURL and the device-mTLS API after their callers are migrated, followed by the final source audit.

1. **Job claim acquisition — complete.** Server PR #160 (`2d44a851`) and Agent PR #65 (`cab86f5`) move authoritative acquisition to versioned, correlated per-device NATS request/reply. The Server commits the request-ID-to-claim ledger in the same transaction as SQL claim allocation; retries return the original claim while its lease is live; stale/expired request IDs are retired; a delayed replay after Job deletion cannot claim a different Job; and the Agent has no HTTPS fallback. Unit, restart, CI and live pinned-NATS coverage passed. Execution-start acknowledgement is also merged in paired PRs #159/#64.
2. **Inventory upload/history — complete.** Server PR #161 (`6438235`) and Agent PR #66 (`f227688`) move all five current inventory categories to bounded gzip+base64 NATS request/reply. The Agent persists exact snapshots and stable message IDs in encrypted SQLite before publish and retries after restart. The Server commits receipts atomically with inventory/history, deduplicates requests, rejects stale snapshots, and retains 1,000 recent history rows per device/category and 1,000 receipt IDs per device. PR-head Go/vet/build, supply-chain, Windows and live pinned-NATS integration checks passed; post-merge main checks are being verified.
3. **Policy assignment-change wake — complete on both mains.** Server PR #162 (`b0530599`) and Agent PR #67 (`bcbec41`) add a durable per-device outbox event committed in the same SQL transaction as assignment/withdrawal, strict device-scoped validation, encrypted Agent inbox persistence before receipt, replay-safe acknowledgement and immediate wake of the existing Policy snapshot sync cycle. Server schema v37 adds the outbox and indexes. Go/vet/build, supply-chain and real pinned-NATS Agent E2E checks passed; post-merge Server main runs [#48598156841](https://github.com/gitarman94/Euryphos/actions/runs/48598156841) and [#48598157052](https://github.com/gitarman94/Euryphos/actions/runs/48598157052), plus Agent main run [#48597311787](https://github.com/gitarman94/Euryphos-Agent/actions/runs/48597311787), passed. The authoritative revision-pinned snapshot remains the existing NATS request/reply; this feature does not evaluate or enforce Policies.
4. **Certificate renewal staging — complete on both mains.** Server PR [#177](https://github.com/gitarman94/Euryphos/pull/177) and Agent PR [#74](https://github.com/gitarman94/Euryphos-Agent/pull/74) add bounded, correlated NATS request/reply staging on the authenticated device `.results` subject and reuse the existing Server SQL renewal transaction/idempotency. The Agent persists the staged key/CSR and does not use HTTPS for this stage. Exact-head Server Go/supply-chain and live pinned-NATS checks and Agent Go/Windows/supply-chain checks passed before merge. **Certificate activation/rollback/finalization are complete on both mains** in paired Server PR [#178](https://github.com/gitarman94/Euryphos/pull/178) / Agent PR [#75](https://github.com/gitarman94/Euryphos-Agent/pull/75), with strict bounded request/ack contracts and detached P-256 proof-of-possession for staged, previous and active identities. Current exact-head Server Go/vet/package/deployment/build/cross-build/supply-chain and live pinned-NATS checks passed; Agent Go/vet/Linux build/Windows+macOS cross-build/Windows process-tree/installer+transport-guard/supply-chain checks passed. These paired PRs are merged. Paired Server PR #180 / Agent PR #77 now move signed CRL bootstrap and refresh to authenticated per-device NATS while preserving issuer/signature/freshness/monotonic enforcement; the transitional HTTPS CRL endpoint/client are removed. Remaining #173 work is the final Agent HTTPS dependency/source audit. Administrator-initiated Questions/queries remain typed instructions on the shared Job/NATS lifecycle.
6. Define/approve Policy signature/trust and activation behavior before implementing it. The current transport validates device scope, revision identity, bounded JSON object shape and digest, but does not define a signing, evaluator or execution model. Policy language/runtime and execution context remain owner decisions; do not invent semantics.
7. Finalize XML Agent configuration and safe migration from JSON: broker/trust, bootstrap, intervals/jitter, privacy controls and credential handling. Bound downloads, retries, concurrency and queue pressure; pace non-urgent fleet rollouts.
8. Implement and qualify the approved JetStream durability layer for durable instruction, acknowledgement and result streams. Define stream/consumer ownership, per-device isolation, acknowledgement/replay and deduplication, retention, backpressure, restart recovery, upgrade and failure behavior; preserve the existing SQL transactional authority and encrypted Agent journal until the replacement is proven. JetStream Object Store package-content delivery remains tied to the P0.4 package/manifest/signature contract and must include bounded chunking, resumability, digest/signature verification and download backpressure.

**P3.1.1f — scale and failure qualification**
- Measure session count, reconnect waves, event/result throughput, inventory ingestion, queue pressure, resource use and p50/p95/p99 latency.
- Inject Agent, Master, NATS and SQLite restart/loss, duplicate/stale events, lost acknowledgements, offline Agents and slow subscribers.
- Test representative fleet sizes and report recovery time and measured capacity. The >1M objective is not a current capacity claim.

**Topology:** current supported setup remains Master + local SQLite + local NATS. Remote SQL, remote brokers, cluster/gateway/leaf topology and HA require full Setup trust, health, upgrade, rollback and recovery.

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

**Approved model:** one install path for manual, Configuration Manager and non-domain deployment; reusable bootstrap credential is bootstrap-only; Server allocates the UUID; Agent creates its private key locally; normal traffic uses a unique device certificate and per-device NATS permissions. Hardware serial is an attribute, not the cryptographic identity.

**Remaining:** Debian 13 installer/Setup qualification (#22/#53); broker-side rejection of a copied Master auth-callout certificate; complete TLS/NATS revocation-consumer inventory; CRL freshness/session policy and host qualification (#107); Windows DPAPI key protection/mTLS and platform qualification. Staged renewal and proof-of-possession activation/rollback are implemented; never replace the active identity during staging. macOS remains deferred.

### P5.2 Encrypted local SQLite state
- Implement the owner-required local encrypted SQLite database file(s) for Agent policy tables/state and persisted data collected from or exchanged with the Server.
- **Implemented increment:** Agent PR #63 persists the latest validated opaque per-device Policy assignment snapshot in the existing encrypted SQLite journal. The full normalized policy/evaluation tables, Question/query answer state, command/task output, inventory changes, acknowledgements, pending transmissions and durable results remain to be implemented.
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
- **Partial:** NATS device-presence check-in and routine Policy snapshot fetch are implemented. The check-in fetches the requesting device's active, exact-revision Policy assignment snapshot (Server PR #155 / Agent PR #63). Certificate-renewal status, device-originated fact-change events, default facts and queued result reconciliation remain separate NATS contracts/work. Administrator Questions/queries use the shared typed instruction/Job lifecycle, not a separate request transport.
- Assignment/withdrawal NATS wake notifications are merged in Server PR #162 / Agent PR #67 and passed live pinned-NATS qualification. The wake only triggers the authoritative snapshot request/reply; it does not evaluate or enforce Policies. Administrator Questions/queries must execute as typed one-time instructions through the common Job/NATS lifecycle; urgent device-originated events use their own typed NATS event contracts. Periodic snapshot reconciliation remains the fallback for Policy assignment state.
- **Partial:** Agent validates the Policy sync envelope, device/message correlation, assignment/revision identities, bounded JSON object definitions and SHA-256 digest, then stores the opaque full snapshot in the encrypted journal. No policy language validation, signature trust, transactional activation, evaluation or execution is implemented; those require owner-approved semantics.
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

**Tracking:** [Server issue #54](https://github.com/gitarman94/Euryphos/issues/54) — closed as completed on 2026-12-10 by merged PR #156.

- Devices exist as fleet records independently of group membership. Groups are optional target collections, not enrollment states, device status or permission boundaries.
- Operators can target individual devices or groups for policy assignments, information Questions and Tasks/Actions.
- **Group model:** static membership is explicit. Dynamic groups use 1–20 rules over an allowlisted set of device fields: hostname/FQDN, OS family/version/distribution/architecture, directory type/domain/OU/site, manufacturer/model/serial/chassis, Agent version, timezone and CPU model/vendor. Operators are case-insensitive `eq`, `ne`, `contains`, `starts_with` and `ends_with`; `match_operator` is `all` or `any`. Rule values are 1–512 characters. Empty/NULL inventory fields never match, including `ne`. Membership is reconciled after relevant inventory changes, group edits and device merges.
- **Implemented:** shared target resolution deduplicates direct/group selections for generic Jobs and Question/Task/Action Deployments and stores immutable target and inclusion-source history. Policy assignment plans pin exact Policy revisions and snapshots; merged Server PR #153 (schema v36) adds idempotent assignment and one-way withdrawal over that frozen target/provenance snapshot. Server PR #155 and Agent PR #63 add versioned per-device snapshot synchronization on routine cycles, strict identity/digest checks and encrypted Agent caching. A later plan resolves current membership; existing assignments are not silently rewritten when groups or names change. Merged PR #156 makes the rule explicit: active assignments remain bound to their frozen device set; change the set through audited withdrawal and a newly resolved plan. Agent PR #62 and Server PR #152 add Linux/Windows AD/LDAP directory facts and dynamic-group `directory_site` predicate coverage.
- **Explicitly non-enforcing:** assignment state does not evaluate Policy definitions, enqueue Jobs or change device permissions/presence. The versioned snapshot transport synchronizes opaque definitions only; it does not validate policy-language semantics, activate revisions or execute them. Policy language/runtime is owner-deferred.
- **Deployment recovery foundation:** merged PR #154 adds read-only recovery inspection across Task/Action/Question executions. Offline queued targets wait for the existing NATS outbox/reconnect path; safe indeterminate outcomes may use the existing administrator-confirmed retry only when the exact old claim exists and no Force Cancel conflicts; unsafe, failed, expired and otherwise non-retryable outcomes require manual review. No automatic replay or group re-resolution occurs. Merged PR #156 extends the report to every original plan target, including pre-execution targets, carries Task step history through merged device aliases, and assigns stable manual-review reason codes.
- **Post-P7.4 follow-on work:** define/approve Policy language, evaluation, trigger, execution-context, signature/trust and activation semantics; implement broader typed Question/query execution and Console authoring/results on the common instruction lifecycle; extend recovery beyond read-only classification and the existing explicitly authorized per-target retry only where operation semantics permit it. These are separate P0.4/transport work and do not reopen the completed target-selection issue.
- Group membership never grants RBAC permissions or expands Agent identity. The Agent receives device-scoped work and never expands groups.
- **Acceptance:** ungrouped enrolled devices remain visible and directly targetable; membership changes do not alter presence; each operation resolves the intended unique set; cross-device authorization remains denied.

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
- Qualify the Server first on a full Debian 13 systemd VM/bare-metal host; qualify Proxmox LXC separately as an optional compact profile. Qualify each Windows/Linux Agent distribution release and architecture separately. macOS remains deferred.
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
- **Unified instruction execution (owner clarification, 2026-12-10):** every one-time UI-originated endpoint request—whether a Question/query, Action or Task step—must be represented as a typed, revision-pinned, device-scoped instruction and use one execution lifecycle. Product objects remain distinct authoring types: Question collects/evaluates information; Action performs an operation; Task orchestrates ordered Questions/Actions; Policy is a persistent desired-state definition. Deployments pin object revisions and frozen targets; Results capture outputs. The shared lifecycle covers authorization, targeting, delivery/TTL, durable acceptance/start, progress, results, cancellation, audit, retry and recovery. The Agent maps validated action/type identifiers and parameters to registered code handlers; do not accept arbitrary UI-supplied executable code or create a separate information-request transport. Policy assignment/snapshot synchronization remains persistent configuration sync; policy-generated work must use the same instruction lifecycle once Policy semantics are approved.
- **Implementation status:** Merged Server PR #165 (`83a47b52`, schema v38) adds the immutable per-device execution registry and shared admin Results API across generic Instructions, direct Questions, Action/Question Deployments, Task steps and legacy direct Job invocations classified as Action instructions. Merged Server PR #166 (`ddae9aa1`) centralizes transactional Job/target/provenance/execution-index materialization across those paths while retaining typed links, Question answer capture, Task progression, audit and NATS outbox at caller-owned sites. Exact-head PR Go/vet/package/build/supply-chain and live pinned-NATS checks passed (#48632824381, #48632813890, #48632824356). Historical dispatches are backfilled without creating Jobs or NATS messages, and device-merge reporting preserves original plus canonical device identity. Current status/results remain Job-backed. The next step is typed authoring/revision-validation normalization, broader Question evaluators and independent durable Results, not another request protocol.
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
- Manage instruction code-signing certificates in Server Settings > Certificates and persist their public verification material on Agents for offline instruction verification. Each uploaded developer certificate is additive; multiple certificates may remain trusted concurrently. Trust each certificate only within its NotBefore/NotAfter interval. Distribute new certificates promptly to connected Agents without replacing older certificates; explicit revocation overrides validity after an authenticated update. An offline Agent may use a cached certificate only until its own NotAfter.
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

# Messaging architecture and capacity gate

NATS is the approved messaging platform. Agent edge transport is WSS/TLS on TCP 443; private service and broker links use native NATS/TLS. Use Core NATS for transient events, JetStream for durable instructions/acknowledgements/results, and JetStream Object Store for immutable chunked policy/instruction content. Implement durable semantics, per-Agent ACLs, deduplication, backpressure and reconnect recovery before claiming offline delivery. Benchmark realistic steady-state traffic, fan-out, object transfer, reconnect storms and failure recovery; report CPU, memory, throughput, queue growth and p95/p99. Do not benchmark alternatives or claim capacity without measured evidence.

# Cross-cutting implementation constraints

Classify work as **FIX**, **COMPLETE**, **VALIDATE**, **DEVELOP** or **DECISION**. Preserve sound foundations; trace dependencies, data compatibility, security and tests before replacing them. Complete corrections and required qualification before expanding scope.

- Agent check-in intervals are configurable in seconds. Random-stagger default: **600 seconds**; recommend **900 seconds or more** for larger fleets.
- Independently randomize startup, routine check-in and reconnect schedules; use bounded jittered backoff. Keep liveness, inventory and policy sync cadences distinct.
- Urgent work uses the persistent NATS connection and must not wait for periodic check-in.
- Test fleet-wide reconnect distribution and recovery; do not infer scale from broker vendor connection claims.

## P0 — Certificate Recovery Safe Mode (owner-approved requirement; implementation pending)

**Objective:** revoke normal authority immediately when a device certificate is expired or confirmed revoked, while preserving a secure, restricted path for legitimate enrolled devices to recover without onsite reinstallation or permanent orphaning.

### Required behavior

1. The Agent detects certificate expiry, confirmed revocation, or a trust/revocation-status condition that prevents normal authentication and enters a persistent, fail-closed Safe Mode.
2. Normal management authority is disabled: no normal Policy delivery/evaluation, Instructions/Jobs, arbitrary scripts or shell, general-purpose command execution, ordinary device NATS subjects, or cross-device access.
3. The Agent may connect only to a dedicated, narrowly scoped recovery service/subject set. Recovery authentication must be independent of the failed/revoked device certificate (for example, a protected device recovery key or hardware-backed identity); do not assume TPM availability across the supported platform matrix.
4. Recovery permits authenticated device/recovery identity and health reporting, certificate/client diagnostics, replacement certificate delivery, protected persistence, proof-of-possession and a fixed allowlist of recovery actions. Every operation is Server-authorized, bounded, replay-resistant and audited.
5. The Server exposes Safe Mode as a first-class device state, including reason (expired, confirmed revoked, stale/unknown revocation status, invalid identity, recovery/client fault), certificate serial/fingerprint/issuer, Agent version/health, last check-in and certificate update, attempts, last error, automatic remediation status and administrator action required.
6. A revoked certificate is never reinstated. Normal mode resumes only after a valid replacement identity is installed and proven, the Server validates it, and a new normal authenticated session is established.
7. Recovery must not be a general-purpose remote shell or policy/job bypass. Full OS/root compromise is outside the guarantee of Agent-local enforcement; the Server must not grant the failed identity normal authority.
8. Offline duration alone must not orphan an Agent. Do not impose a blanket 24-hour Agent-side cache cutoff. Keep CRL freshness policy, signed nextUpdate, Server local maximum age, and recovery eligibility distinct. CRL retrieval/validation failure is not equivalent to confirmed revocation.

### Implementation sequence

- **A. Protocol and threat model:** define independent recovery credential provisioning, storage/protection per OS, rotation/revocation, bootstrap/recovery subject permissions, replay protection, device-merge/re-enrollment behavior and rate limits. Document fallback when hardware-backed identity is unavailable.
- **B. Server authorization:** add dedicated recovery NATS account/subjects or equivalent isolated endpoint; accept only versioned typed recovery messages; bind credential to canonical device identity; enforce disabled/quarantined device status; authorize fixed operation identifiers and certificate issuance. No ordinary NATS permissions during recovery.
- **C. Agent state machine:** persistent Normal → Safe Mode → Recovery Pending → Certificate Installed/Proof Verified → Normal transitions; fail closed on ambiguous outcomes; prevent normal policy/job handlers from running while Safe Mode is active; journal/retry recovery messages safely.
- **D. Certificate lifecycle:** integrate with existing staged renewal/activation/rollback/finalization and signed CRL distribution. Ensure revoked credentials cannot activate or roll back into normal trust. Define safe handling of server certificate rotation and recovery trust-anchor replacement.
- **E. Fleet visibility/remediation:** expose reason, identity, version, health, last contact, recovery attempts/results, automated remediation and manual intervention flags in device APIs/Console; support filtering and targeting Safe Mode devices.
- **F. Verification:** cross-repository unit, integration and adversarial tests for expired/revoked/stale/unknown states; existing-session termination; recovery authentication independence; prohibited normal commands/policies; certificate issuance and proof-of-possession; replay, duplicate, race, restart and offline-week scenarios; disabled device rejection; credential theft/compromise boundaries; audit completeness; Linux and Windows protected storage/service behavior.

**Dependencies / owner decisions still open:** exact recovery credential and hardware-backed fallback; credential rotation/revocation and emergency recovery; permitted fixed recovery action catalog; whether safe-mode reporting is permitted under stale CRL while Server trust is otherwise unavailable; server-side freshness policy and session termination semantics under #107. These are design gates before implementation of the security-sensitive protocol. The owner has approved the Safe Mode behavior and recovery objective, not these mechanism-level choices. No blanket 24-hour Agent cutoff is approved.

## P0 — Government-grade cryptographic architecture and PQC readiness

**Status: mandatory blueprint; design and implementation not yet complete.** This work is a release/security qualification gate, not a claim that Euryphos is FIPS validated or government authorized.

1. Produce a formal threat model and cryptographic architecture covering normal device PKI, recovery PKI, broker/Server identities, code/package signing, data-at-rest encryption, administrator authentication, Protective Mode and Safe Mode. Include normal intermediate compromise, recovery CA/root compromise, Server/broker compromise, endpoint root compromise, malicious insiders, offline endpoints, supply-chain attacks and quantum threat scenarios.
2. Preserve unique Agent-generated device keys and per-device certificates. Design a separate recovery trust hierarchy independent of the normal issuing intermediate and compromise domain. Specify offline trust-anchor custody, HSM/module validation requirements, dual control/quorum, key ceremonies, issuance constraints, rotation, revocation, emergency replacement, out-of-band trust distribution and recovery if the recovery hierarchy is compromised.
3. Establish NIST/FIPS-aligned algorithm profiles: FIPS 203 ML-KEM for PQ key establishment; FIPS 204 ML-DSA and FIPS 205 SLH-DSA for PQ signatures where supported and appropriate; current NIST key-management/TLS/algorithm-transition guidance; explicit security strengths and deprecation schedule. Add a separate CNSA 2.0 profile only for deployments requiring it.
4. Design crypto-agile hybrid migration for TLS/NATS, PKI, signing, update, enrollment, renewal, CRL, recovery and stored data. Prevent downgrade; no silent classical fallback when PQ is mandatory. Validate protocol and certificate ecosystem support rather than assuming algorithm standardization equals protocol support.
5. Build a complete cryptographic asset inventory and versioned algorithm policy; identify quantum-vulnerable key establishment and long-lived sensitive data. Track migration owners, deadlines, compatibility, evidence and exceptions.
6. Specify FIPS 140-3 validated module boundaries and exact validation evidence where the selected profile requires them. CA keys must remain outside the ordinary Server process. Separate key roles and enforce least privilege, dual control, auditable ceremonies and lifecycle management.
7. Map applicable controls to a deployment-specific NIST SP 800-53 baseline/agency overlay. Define control-to-test-to-evidence requirements. Do not claim FIPS module validation, FedRAMP authorization, NIST 800-53 compliance or CNSA 2.0 compliance from algorithm selection or CI alone.
8. Add acceptance gates: independent cryptographic review; protocol downgrade/interoperability tests; PQ/hybrid negotiation; certificate issuance/renewal/revocation/session tests; normal and recovery hierarchy compromise drills; key storage tests across Windows/Linux and hardware/software paths; signed update anti-rollback; disaster recovery; external assessment and deployment-specific evidence package.

**Acceptance:** architecture and threat model reviewed; current standards register recorded; crypto inventory complete; normal/recovery trust domains and compromise recovery documented; selected compliance profile identified; algorithm negotiation/downgrade behavior tested; platform/module validation evidence captured; no unsupported compliance claim in product documentation.

## P0 — Device Protective Mode

Implement a separate administrator-directed state for lost, stolen or compromised endpoints. It is not Certificate Recovery Safe Mode and must not be triggered merely by certificate expiry/revocation. Design restricted, network-containment and full-lockdown levels; allow only explicitly configured Euryphos endpoints where network containment is enabled; persist containment across restart/reboot; require separately authorized release; audit actor, reason, scope and result. Preserve a restricted recovery channel by default unless an authorized operator explicitly disables it. OS firewall, user-session and firmware/BIOS controls are platform-qualified capabilities, not universal guarantees; define safe rollback and recovery before enabling them.

## P0 — PQC-first implementation gate (owner decision)

PQC is the default architectural target for all new Euryphos cryptographic capabilities. Do not defer PQC to a later modernization phase. Implement standardized FIPS 203 ML-KEM for key establishment and FIPS 204 ML-DSA / FIPS 205 SLH-DSA signatures where the actual protocol, certificate ecosystem, implementation and platform support them. Design all TLS/NATS, device/recovery PKI, enrollment, renewal, revocation, signing, updates and data-key interfaces for PQC from the outset.

Classical RSA/ECC use is an explicit, time-bounded compatibility exception only. Every exception must identify the dependency, risk owner, compensating controls and retirement milestone. No silent downgrade or classical-only fallback. Use standards-based hybrid key establishment only as a downgrade-resistant migration bridge. PQ signature deployment blockers must be tracked individually; do not claim support merely because an algorithm exists as a standard.

Acceptance requires supported-platform interoperability, protocol downgrade rejection, key/certificate lifecycle and emergency rotation tests, signed update verification, measured performance, validated cryptographic module evidence where required, and a complete exception register. The release profile must separately identify NIST/FIPS requirements and CNSA 2.0 requirements where applicable. PQC-first does not itself establish FIPS validation or government authorization.



## Owner-approved MITM / enterprise TLS inspection requirements — 2026-12-11

**Security objective:** Protect Euryphos communications against unauthorized interception, impersonation, certificate substitution, downgrade and covert TLS termination, while allowing a deliberately authorized enterprise inspection deployment only through an explicit, constrained and auditable policy. PQC hybrid key exchange is required but is not, by itself, MITM protection; strict peer identity and trust validation are mandatory.

### Default behavior: reject unapproved interception
- Agent and Server must authenticate the intended Euryphos peer using the configured Euryphos trust policy, validate certificate chain, validity, revocation status and expected service identity/SAN, and enforce the endpoint's approved TLS 1.3 hybrid ML-KEM profile.
- Do not silently inherit every operating-system/browser enterprise root CA as authority to impersonate Euryphos NATS or Server endpoints. Define a dedicated, controlled Euryphos trust policy for managed communications; document any platform trust integration explicitly.
- Browser HTTPS caveat: the user's browser/OS may trust an enterprise inspection CA; Server-side TLS cannot prevent that local trust decision from enabling browser TLS interception. A managed-browser trust control or another explicit browser-side identity mechanism is separately required for a strict no-inspection guarantee. Agent-to-NATS uses a dedicated CA bundle and exact broker identity validation.
- A certificate issued by an otherwise trusted corporate CA must not automatically authorize TLS inspection of Euryphos traffic. Unknown, substituted, wrong-name, expired, revoked or unapproved certificates must fail closed.
- No classical-only negotiation, downgrade, unapproved TLS termination or fallback transport is permitted.

### Explicit enterprise inspection mode (optional; disabled by default)
- Provide a future, policy-controlled way for an organization to authorize a specific TLS inspection deployment for legitimate compliance/security monitoring. This is an explicit trust exception, not a general weakening of certificate validation.
- Authorization must require administrator-controlled enrollment/approval of the inspection CA or proxy identity, scoped to named endpoints and devices/groups, with policy version, owner, reason, activation/expiry, revocation and audit records.
- The Agent must expose the active inspection state and peer identity in diagnostics/audit so inspection cannot be covert or mistaken for direct Euryphos TLS.
- Any inspection proxy that terminates TLS creates two independent TLS sessions. Both legs must use TLS 1.3 and the approved hybrid PQC profile; the proxy must validate the real upstream Euryphos identity and must not downgrade either leg. The proxy becomes a trusted plaintext exposure point.
- Agent device authentication must not be weakened or silently converted to unauthenticated proxy trust. The design must explicitly preserve/bind device identity across the inspected connection, including the NATS WSS client-certificate/mTLS behavior, before this mode can be supported.
- If the enterprise proxy cannot meet these requirements, Euryphos must fail closed or require an explicitly approved alternative deployment; it must not silently accept interception.
- Inspection mode must be independently disableable and immediately revocable. Removing/revoking the inspection authorization must restore direct Euryphos peer validation and reject the proxy certificate.
- Record exactly which data becomes visible to the proxy. Transport TLS inspection exposes message plaintext on that inspected leg; it does not provide end-to-end confidentiality from the proxy.

### Required Gate 0 / Gate 1 work
1. Inventory current Agent, Server and Setup trust-store behavior, custom roots, system-root use, certificate pinning/identity checks, mTLS client-certificate handling and all TLS termination points.
2. Define the default direct-connection trust model and test that an enterprise CA not explicitly enrolled for Euryphos cannot impersonate NATS or Server.
3. Add negative tests for wrong SAN/hostname, untrusted CA, substituted certificate, expired/revoked certificate, classical-only TLS, hybrid downgrade and unexpected TLS terminator.
4. Specify the optional enterprise inspection policy and identity-preservation architecture; do not implement it until the security model and mTLS implications are reviewed.
5. If inspection mode is implemented, test both TLS legs for negotiated hybrid group, upstream identity validation, device identity binding, scope enforcement, audit visibility, expiry/revocation and fail-closed behavior.
6. Document that PQC protects hybrid key establishment against relevant cryptanalytic threats, while authenticated TLS trust and endpoint identity checks protect against MITM. A fully compromised trusted endpoint, trust anchor or explicitly authorized inspection proxy remains inside the trust boundary.

**Ordering:** Add trust-store and MITM inventory to Gate 0 now. Gate 0 cannot close until the default trust model and interception threat tests are specified. Enterprise inspection support is a separate design/implementation item and must not delay direct PQC transport proof; it remains disabled by default until qualified.


## 2026-12-12 direct-ingress implementation review

The Server/Agent direct-WSS PR pair is merged: Server #188 and Agent #82. Final PR-head validation passed. The source code closed the Setup-to-runtime binding gaps identified during review; deployed host qualification remains separate:

1. Master HTTPS Setup now requires an explicit local IPv4:port. The value is part of the immutable plan digest and durable Setup journal, is validated against the target's assigned IPv4 interfaces and exact TCP listener table, and is passed to the installer.
2. Master HTTPS and optional Agent mTLS listeners use the preferred TCP4 network. Master HTTPS IPv6, hostname, wildcard and incomplete bind addresses are rejected for this release.
3. The installer verifies that the chosen IPv4 is assigned locally and that the required `iproute2` tools are present; `iproute2` is now an explicit APT/DNF prerequisite.
4. Post-install health probes connect to the selected management IPv4 while preserving HTTPS server-name and certificate validation.
5. Setup's undefined `port80`/`port8080` renderer references were removed. APT and DNF plan steps are now package-manager-specific.
6. Pinned NATS integration now exercises direct WSS on a real non-loopback interface at an ephemeral port, asserts the live hybrid TLS 1.3 group and rejects a classical-only TLS client. This is broker-level integration evidence but not privileged TCP 443, systemd, SELinux or external network qualification.

Do not treat the merged source or hosted CI as Gate 0 closure. Recheck the final default-branch workflows and complete the actual disposable Debian 13/systemd/enforcing-SELinux and public-network qualification before closing Gate 0. The direct ingress currently supports one selected ingress IP per NATS process only. Multiple NICs/address distribution, multiple independent NATS systems, multi-node topology and topology-aware Setup orchestration remain tracked by issue #171. The disposable Debian 13/systemd/SELinux enforcing host qualification and real external TCP 443 reachability are still mandatory and cannot be claimed from CI.

Other open system work remains independently release-blocking: NATS-only Agent HTTP path retirement (#173), restricted enrollment (#53), explicit CRL freshness/active-session policy and full consumer qualification (#107), Recovery Mode (#182), full-system installation/activation qualification (#22) and the cross-repository regression/readiness inventory (#108). PQC identity/signature modernization and the complete exception register remain Gate 2 work; the current transport increment must not be represented as post-quantum device identity or signing.


## 2026-12-12 merged direct-ingress code increment and open blockers

Merged:
- Server direct-ingress/Setup TCP4 contract: PR #188, merge `1874b617c05d8fcc53f8146e2d03a436711932c0`.
- Agent installer TCP 443 requirement: PR #82, merge `021c74bec888893cb231abb7e1a3bcb69a75bc17`.

Final PR-head validation:
- Server Go/packaging/static policy/supply-chain run #48974186021 passed.
- Server live pinned-NATS integration run #48974186033 passed.
- Agent Go/platform/installer/Windows/supply-chain run #48973395123 passed.

Post-merge main checks, latest observed at update time:
- Server Go run #48974605935 in progress; supply-chain job passed.
- Server live NATS integration #48974605947 passed.
- Agent Go run #48974621869 in progress; Windows process-tree and supply-chain jobs passed.
Recheck these post-merge runs before declaring both default branches green.

The following remain release or design blockers and are not completed by the direct-ingress merge or the Setup SSH source increment:
1. **#171 scale-out:** the current code supports one ingress IPv4 per NATS process and one supported single-node profile. Multi-NIC/address distribution, multiple NATS systems, multiple Masters, shared transactional data, NATS cluster/JetStream/Object Store, topology-aware Setup and distributed recovery are not implemented. Keep unsupported profiles disabled.
2. **#173 NATS-only cleanup:** Agent production call-sites no longer appear to use the legacy `Client.request` method, but its compatibility config (`ServerURL`, `AgentAPIURL`), HTTP clients, device-mTLS transport, and associated obsolete test fixtures remain in source. Server's optional Agent device-mTLS listener/routes remain. Perform an explicit paired retirement and route-absence/source-audit increment; do not abruptly remove handlers still shared by NATS transactional logic.
3. **#53 restricted enrollment:** the NATS bootstrap design is implemented, but full first-install, retry, failed credential, interruption/recovery, package and Windows qualification remain.
4. **#107 CRL lifecycle:** owner decisions are still required for acceptable CRL staleness/refresh cadence and established-session revocation behavior. Complete all TLS consumer inventory and disposable Debian 13/systemd qualification.
5. **#182 Recovery Mode:** independent recovery identity, restricted allowlist/session, recovery-specific fleet state, remediation workflows and audit visibility remain unimplemented.
6. **#22 full-system setup:** perform the primary full Debian 13 VM/bare-metal install, ordered broker/Master activation, failure injection, rollback, reboot and interrupted-activation qualification. Proxmox LXC/cloud checks are separate.
7. **#108 regression readiness:** keep exact source/test/CI/host evidence and distinguish unit, CI, live broker, systemd/SELinux host, Windows-native and load/failure levels.
8. **#183 PQC:** hybrid ML-KEM TLS key establishment is required and now exercised against the pinned broker, but device/service cert and CRL signatures remain ECDSA, NATS NKEY/JWT signatures remain Ed25519, and the optional enterprise TLS inspection trust model is not implemented. Complete the classical exception register and MITM/trust policy. Do not claim PQ identity or signature migration.
9. **At-rest data protection:** Server SQLite currently uses restrictive filesystem permissions/WAL but not SQLCipher/application-level database encryption; document and decide host/volume/backup encryption policy before security-sensitive customer use.

Gate 0 remains open. Do not begin Gate 1 or claim production readiness until the P0.0 Gate 0 acceptance in issue #183 is supported by actual disposable Debian 13 enforcing-SELinux host evidence and external reachability tests.


## 2026-12-12 OpenSSH PQC interoperability investigation

- Server PR #190 qualifies Setup SSH against checksum-pinned OpenSSH 10.6p1, with hybrid `mlkem768x25519-sha256` KEX and composite `ssh-mldsa44-ed25519` host/user signatures only. It remains a draft PR and is not a production-target qualification or a classical SSH exception.
- The hosted effective-daemon configuration check initially failed because OpenSSH prints mixed-case directive names; case-insensitive parsing now verifies exact singleton KEX, host-signature and user-signature allowlists. A separate attempt reached authentication but used an invalid runner OS account. The harness now provisions a unique disposable account with a random password hash, keeps password authentication disabled, installs the generated composite key in the account's owned `.ssh/authorized_keys`, and removes the account during cleanup.
- This corrected harness passed against upstream OpenSSH 10.6p1 at Server PR head `ce15c8870bd07e114f515bc3de9c317f8c090cbc`: Go validation, OpenSSH interoperability and supply-chain checks passed in run [#49002617991](https://github.com/gitarman94/Euryphos/actions/runs/49002617991); pinned-NATS Agent/certificate integration passed in [#49002623805](https://github.com/gitarman94/Euryphos/actions/runs/49002623805). Effective policy was exactly `mlkem768x25519-sha256` for KEX and `ssh-mldsa44-ed25519` for both host and user signatures. The Go Setup client completed a `true` command using public-key-only authentication. This is the first successful upstream interoperability proof for the Setup SSH client.
- Evidence-enhanced commit `017d4c16a12b6313226883200778ad9fc79b9be4` passed exact-head Go validation, supply-chain, and the OpenSSH interoperability job in [run #49003163739](https://github.com/gitarman94/Euryphos/actions/runs/49003163739); pinned-NATS Agent/certificate integration passed in [run #49003168575](https://github.com/gitarman94/Euryphos/actions/runs/49003168575). Retained OpenSSH output records KEX `mlkem768x25519-sha256`, host signature `ssh-mldsa44-ed25519`, both directions using `aes128-gcm@openssh.com`, empty MAC fields because the negotiated cipher is AEAD, and successful public-key authentication using composite signature `ssh-mldsa44-ed25519` followed by the authenticated `true` command. The script diagnostics now use correct newline escaping.
- Next, qualify actual supported target installations: Debian 13 stable OpenSSH 10.0p1 is insufficient; verify a supported OpenSSH 10.6+ build (for example, the documented trixie-backports 10.6p2 package), perform explicit host/user composite-key migration and rollback, and test installed client/server peers. Setup must never replace the target daemon or keys automatically.
- Require retained evidence for negotiated KEX, composite host signature, composite public-key user signature, both ciphers/MACs, and classical-only KEX/host/user peers failing closed. If the Go SSH library cannot meet the required profile on any supported peer, record a hard blocker; do not silently fall back.
- Gate 0 remains open. This upstream test does not qualify Debian 13/systemd/SELinux/TCP 443, and does not close the full crypto inventory, runtime/provider reconciliation or owner approval requirements.

## 2026-12-14 P0-A installer clean-target preflight hardening

**Finding:** The interrupted-install recovery scanner enumerated partial Euryphos/NATS state, but the ordinary clean-install planning route relied on the smaller connection-time complete-install marker. The approved install path also did not repeat the full scanner immediately before approval. A host containing only NATS data/configuration, service identities, or another partial Euryphos artifact could therefore evade the earlier marker; a footprint created after plan review could also escape the planning-time check.

**Implemented on Server PR #190 (branch pqc-gate0-implementation):**
- createPlan now performs the full read-only initial-install artifact inventory before downloading/pinning installer content or creating a plan. Any Euryphos/NATS path, unit, or service identity blocks the clean-install path; inspection failure also blocks planning.
- install repeats the full inventory after the target resource/network preflight and immediately before persisting approval or starting remote changes. A dirty or uninspectable target consumes the reviewed plan, persists needs_inspection / requires_inspection, and routes the operator to the existing exact-host-key read-only recovery inspection. No installer transfer/execution occurs.
- The journal quarantine verifies operation kind, planned state and exact plan digest before mutation. It clears the in-memory plan even if persistence fails, and reports failure closed.
- Added regressions for a partial NATS data directory at plan creation, a new partial footprint after plan review, and malformed scan output. Tests assert no replacement plan, durable inspection blocking, and no installer transfer.

Code commits: 26b9edf9d91f256de81d1e38a76562b293975d32 (journal quarantine helper), b3af254fe53becf67ea843e90b0e01aaa9adb840 (plan and pre-execution scans), 0229ecbc4d704d0e68158ad1d7851fa089b30869 (regressions), and 51ef53369da871b9b685b0fc1f06ab27191aabad (Go formatting). The operator runbook pins the source candidate and remains DRAFT.

**Validation status:** The source implementation is committed to the active PR branch. Exact-head Go validation and paired pinned-NATS integration must pass before this increment is called CI-validated; the current exact-head results are recorded on PR #190. These tests do not provide workstation/browser qualification or a disposable Debian 13/systemd/SELinux host result.

**Cross-repository check:** Agent main remains at 5bfc2f04dc22c61801b1e12381e0eb70fa3a7bae; its Go validation #49002542964 passed. Agent PR #84 is documentation-only at 4db4e8b5086b5529c5f435c9c75a65dbe63beaa, with push #49341086475 and PR #49341106072 passed. Agent runtime remains SSH-free; no Agent runtime code, credentials or trust material were changed by this Server installer increment.

**Still blocking P0-A / Gate 0:** Maintainer review of the DRAFT runbook; manual workstation Setup browser ML-DSA root/leaf trust, TLS 1.3 hybrid handshake, trust removal and process restart/reconnect qualification; and a disposable full Debian 13 systemd VM/bare-metal install with SELinux enforcing, NATS/Master mTLS readiness, first-admin gate, external Agent WSS/TCP 443, interruption and reboot/recovery. #22 full-system activation qualification remains before #53 enrollment qualification. Gate 0 remains open; Gate 1 remains blocked. Do not authorize operator execution or claim production readiness from hosted CI.

### Follow-up: durable plan-creation inspection recovery

The plan-creation gate now has a complete operator recovery path. If no prior reviewed plan exists, Setup records a dedicated initial_install_inspection journal operation with the exact target and verified SSH fingerprint, and without invented plan/source/installer hashes. The Recent Setup operations UI exposes the existing read-only Inspect first-install outcome action for this record. If a reviewed plan for the same in-memory target exists, Setup consumes and quarantines that existing plan rather than adding a duplicate inspection record. A partial read-only result remains blocked; a clean result persists inspected_clean and releases the target for a new plan. The new journal kind is validated and survives restart.

Additional source/test commits: 5472274f2f5856c309e9bf577c5f0fda805e429b (inspection-only operation model), 91439d83514ed45c888289119cd90f91183c00d2 (journal validation), a64090b6fec91779ab48e35427a4f4691c87dc2f (plan scan persistence and response), 1f2ee16a1088157d6a02a4a337db8f1008aab1f7 and 9d6a2e27656ac26aa6d02dc84b4fa73dc3292684 (UI recovery rendering), 69a53c2a9054cf63ebf8bd1a24252e8f8f1c6610 (recoverability regressions), 82e00d42b650dac577e6d98b304547c1489dbf2e (quarantine a superseded same-target plan), 56a73c975f2327a0ebd8654efb44a0f1fec1726f (new and superseded-plan tests), 4892dbaddf154c0735a5a8c055ca5a57b0ea0a8d (formatting), and 3dc2c95d007a8a4695b75c94788ee07de1d1768c (journal restart-persistence regression). The runbook now pins that Setup source candidate.

Exact-head CI for final source candidate 3dc2c95d007a8a4695b75c94788ee07de1d1768c must pass before reporting the increment as CI-validated. No workstation browser/restart qualification or disposable Debian 13/systemd/SELinux host evidence has been produced. The operator runbook remains DRAFT; no operator execution is authorized.

### Final UI recovery visibility and consumed-plan behavior

The Setup browser client refreshes the durable operation list after plan-generation and approval failures. The API preserves structured HTTP status and response data. When the server marks a plan inspection-required, the client clears and disables the stale approval control; the operation history exposes the exact-target read-only recovery action. The second-scan failure response identifies the consumed operation ID and inspection requirement. Regression assertions cover both response fields and UI wiring.

Additional code/test commits: 4c1b7fa6d8961d1a41b6a106582697339b9764e1 (structured second-scan response), 4666e337a0d8d46fc81440495d66b1ba0e4d4f15 (UI structured error and refresh handling), 3fa226fff12183f8af26b6d406ec87ae55b70cc1 (second-scan metadata regressions), and 0b887f51e0838fc535e6949eaaf9aca9c92713ee (UI contract regression assertions). The operator runbook pins this final Setup source candidate.

Exact-head CI for final source candidate 0b887f51e0838fc535e6949eaaf9aca9c92713ee must complete before declaring the final increment validated. The prior branch state had successful Go tests/vet and NATS integration, but that validation preceded this UI refresh increment and must not be substituted. The operator runbook remains DRAFT; workstation/browser qualification and disposable Debian 13/systemd/SELinux host acceptance remain outstanding.

### Final journal lifecycle edge case

Inspection-only operations can represent a previously verified installation that is later interrupted by Setup restart. A subsequent read-only scan may find that the installation has been removed and classify the host as clean. The journal validator now preserves the historical InstalledAt timestamp in that inspected_clean state while clearing the inspection gate; it no longer treats the historical timestamp as unresolved current state. Regression covers installed → interrupted-on-restart → inspected_clean → journal reload.

Final code/test commits: e6940737441089bfa40923bb43dfd04d646b5f18 (journal lifecycle validation) and b61f45231b943356af3867b647fa2d64ad88f36c (restart regression). Final Setup source candidate pinned in the runbook: b61f45231b943356af3867b647fa2d64ad88f36c. Exact-head Go validation and pinned-NATS integration for this candidate are still required before calling the full increment CI-validated.

### Final recovery state reset

When read-only inspection proves the target has no Euryphos footprint, Setup now clears stale in-memory installed/admin-created state, deployment identity, operation ID, plan and the target's existing-installation marker as well as clearing the journal inspection gate. This prevents a removed deployment from remaining visible as installed within the same Setup process. Regression covers this state reset.

Final code/test commits: fb7c82decb64e9f78bc7f89832dc0fb0bfb9b59d (clean-inspection state reset) and e29529281f789421edfcb941a8c201808090ff8c plus 4d56f45493c27df50be747d165a8a9fc14172643 (regression and required test import). Final Setup source candidate pinned in the runbook: 4d56f45493c27df50be747d165a8a9fc14172643. Exact-head tests/vet, packaging, hybrid OpenSSH and pinned-NATS workflows must complete before the source increment is treated as validated.

### 2026-12-14 independent shell first-install guard and mode validation

**Finding:** Setup's full scan and approval-time rescan are necessary but not sufficient when an operator or automation invokes the downloaded remote scripts/install.sh directly. Before this change, the shell entrypoint trusted Setup and could create Euryphos/NATS identities and protected directories on a partially provisioned host.

**Implemented on Server PR #190:**
- Added scripts/first-install-guard.sh as a pinned/bootstrap deployment helper and source dependency.
- The guard checks all corresponding Setup artifact paths: /opt/euryphos and active binaries/NATS runtime; /etc/euryphos and NATS configuration; /var/lib/euryphos, deployment manifest and /var/lib/nats; systemd service units and enablement links under /etc and /usr/lib; and Euryphos/NATS passwd and group identities.
- The shell installer runs the read-only inventory before OS prerequisite/package changes and repeats it immediately before creating Euryphos/NATS service identities or protected application paths. It fails closed if getent is absent or the identity database returns an error other than the documented missing-key result.
- The entrypoint validates caller-facing modes before helper downloads or host probes. Unknown modes and direct upgrade are rejected. The only route to internal upgrade is reinstall --preserve-data; reinstall --purge removes the prior state and then enters guarded clean-install mode. Upgrade/preserve-data behavior is not blocked by the first-install guard.
- Added scripts/test-first-install-guard.sh and Go-validation workflow wiring. Isolated tests accept a clean temporary root and reject every inventoried partial path (including dangling symlinks), all four service identities, and identity-database failures. Static assertions verify both guard invocations bracket prerequisite installation and service identity creation, and validate the mode contract.

Source commits: 2d9ac8516e068390e628920e8ab782b76bae7390 (guard, script, CI integration), 99462ce07a9078ac63b33b741e85f483425853d9 (fix shell variable expansion), 572893144f1bd0f3c67fcf16e082e7d1514c62e1 (guard all non-upgrade install-sequence paths), 3a86f563e02861f5f9e30910cbde77b2a1c1e6fe (mode/guard regressions) and 4124fd8396a60404f264430ea4f4cbc573673d4f (reject unknown and direct upgrade modes). The operator runbook pins 4124fd8396a60404f264430ea4f4cbc573673d4f.

**Validation:** On the immediately preceding Server candidate 99462ce07a9078ac63b33b741e85f483425853d9, exact-head Go validation, Linux packaging/build/cross-compilation, OpenSSH 10.6p1 hybrid/composite interoperability, supply-chain checks and pinned-NATS Agent/certificate lifecycle integration passed (Server runs #49380354704, #49380341787 and #49380354603 respectively). That is not validation of the later mode-hardening commits. Exact-head PR workflows for 4124fd8396a60404f264430ea4f4cbc573673d4f are in progress; require a successful current-head result before calling this increment CI-validated.

**Remaining blockers:** DRAFT runbook maintainer review; manual Setup workstation browser root/leaf trust, TLS 1.3 hybrid handshake, trust removal and process restart/reconnect qualification; and disposable Debian 13 systemd/SELinux-enforcing end-to-end installation, NATS/Master mTLS readiness, first-admin gate, external Agent WSS/TCP 443, interruption and reboot/recovery. P0-A and Gate 0 remain open; #22 remains before #53; Gate 1 remains blocked. Hosted CI is not host qualification; no operator execution is authorized.

### Exact-head mode-validation test correction

The first exact-head Go workflow on source candidate 4124fd8396a60404f264430ea4f4cbc573673d4f failed in the new shell-guard test's static message assertion: the installer diagnostic begins with uppercase “Reinstall”, while the test expected lowercase. The functional fixture checks before that assertion passed, but the workflow is correctly recorded as failed. Commit 4fe52c10b7dce2972b5ccb3f14dee55521326910 corrects the case-sensitive expected string. Exact-head Go, package/build, OpenSSH 10.6p1, supply-chain and pinned-NATS workflows must pass on this updated candidate before marking the increment validated.

