# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-18  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first — mandatory continuation rule

Before doing any work, read [AGENTS.md](../AGENTS.md), this file and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Then verify live GitHub branch, PR, issue and CI state. The backlog contains only unfinished work. Start with its first pending item. Do not repeat completed work, write progress diaries, ask the owner to repeat documented decisions, or advance a dependent phase around a blocker.

**Delivery priority:** where no runnable installer exists, produce an exact-source, downloadable, checksum-verifiable candidate before doing more status reporting.

## Current dependency state

- Server main: 1fe400ef0c945fd66d00d23e394598c2abd5dd7f.
- PR #190 (pqc-gate0-implementation): open/draft; current head after merging main and fixing the bootstrap-proof permission test is 9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7.
- PR #192 (p0a-installer-serialization): open/draft, based on the current PR #190 head above. Its synchronized merge head is a4b1c16202929e5a90f45c2197039f25c5d78588; later documentation-only commits may advance its branch head. Verify live GitHub before continuing.
- The PR stack now includes main's privileged root-owned Setup bootstrap-proof implementation. PR #192 retains the stronger implementation and tests: directory locking, exact-operation expired-proof replacement, read-only proof verification, same-operation proof reissue, hard-link/permission checks and concurrent-consumer/replacement regressions.
- A Go 1.27.5 runner exposed a portability failure in the new #190 test: os.FileInfo.Sys() did not match the *unix.Stat_t assertion. The test now uses unix.Lstat directly for the directory and proof file, including no-follow/type checks. Fresh exact-head validation is required on #190 and #192 before review.
- No independent maintainer review is recorded for either PR. Do not self-approve or invent a reviewer.
- Issue #22 remains the full-system Debian 13/systemd/SELinux-Enforcing gate. Agent enrollment #53 remains blocked behind #22.

## Runnable Setup test candidate

A downloadable Setup test candidate has been built and verified:
- GitHub artifact: [euryphos-setup-test-candidate, artifact 17183584722](https://github.com/gitarman94/Euryphos/actions/runs/50201502716/artifacts/17183584722).
- Local copy: Euryphos-Setup-Test-Candidate-2d4648a.zip.
- Archive SHA-256: b5c9ced828173f193e6166ebd1de0961b27af5f495cfc75949f8115c182a2fa9.
- Contents: Linux amd64, Windows amd64, macOS arm64, BUILD-INFO.txt, SHA256SUMS.
- Embedded installer source SHA: 2d4648ab1dba25277b4a4b43d8f9eb9338e5f0fc.
- A direct Git comparison from that candidate commit to synchronized merge head a4b1c16 shows only three documentation files differ; the executable, installer and PKI source files are unchanged.
- All internal checksums passed; file types were verified; Linux -h and a local HTTPS Setup UI smoke test passed. The smoke test verified loopback-only binding, HTTPS using the generated temporary root CA, and PEM removal after SIGTERM.
- Linux requires glibc. Windows/macOS are cross-compiled only and need native runtime qualification.

This is an unsigned test candidate, not a signed release and not production approval. It is suitable for controlled testing on disposable targets after the independent review/runbook gates. Do not run it against production hosts.

The PR workflow links the exact source commit into Setup with -X main.setupInstallerSourceCommit=<SHA>; the target plan and installer source are pinned rather than fetched from moving main. The tagged-release workflow now builds Setup binaries for Linux/Windows/macOS, checksums them and verifies provenance before publication.

## Next action

The first backlog item is independent maintainer review of PR #190, followed by PR #192 on its synchronized base. The current exact-head Go and live-NATS workflows must pass first. No reviewer is assigned and no CODEOWNERS mapping exists; request a real independent Server maintainer rather than treating this as an assistant-only approval.

Then follow the backlog order: explicit runbook approval, owner-workstation trust import/removal and Setup restart/reconnect, full-system issue #22, then Agent enrollment #53.

## Architecture constraints to retain

- Current selectable deployment is Master + local SQLite + mandatory co-located NATS. Do not expose remote database/broker, multiple NATS, multi-Master or HA choices yet.
- Agent management is outbound per-device NATS WSS/TLS TCP 443. No Agent HTTPS fallback. Agents never use SSH.
- SSH is only workstation Setup → Server infrastructure installation/maintenance. Require hybrid ML-KEM/X25519 KEX and composite ML-DSA/Ed25519 host/user signatures; reject classical-only negotiation.
- Require TLS 1.3 with approved standardized hybrid key establishment on every Euryphos TLS leg, including private links. No downgrade or unapproved MITM/termination.
- TCP4 preferred; NATS WSS on dedicated ingress IPv4/TCP 443. Master and NATS share port 443 only on distinct local IPs.
- Private keys stay on destination hosts. No live CA/device/NKEY/JWT/XKey identity migration without explicit interoperability and rollback evidence.
- Agent Linux service runs as root and Windows service as SYSTEM; Agent operational data is encrypted locally.
- Do not execute Policy snapshots until the owner approves language, triggers, execution identity, conflicts, signing and rollback semantics.
- No unsupported production, FIPS, NIST, FedRAMP, CNSA 2.0 or million-endpoint capacity claim.

## Where to continue

- [AGENTS.md](../AGENTS.md): mandatory session continuity and delivery rules.
- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): pending actions only, ordered by dependency.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): workstation/host procedure; DRAFT pending independent approval.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact algorithm/trust policy.
- Issues #22, #53, #107, #108, #171, #173, #182 and #183 contain their owning acceptance criteria.

At the end of each increment, verify live GitHub state, remove completed tasks from the backlog, update the owning issue/PR with evidence, and leave this handoff with one precise next action.