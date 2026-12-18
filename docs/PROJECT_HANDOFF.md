# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-18  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first — mandatory continuation rule

Before doing any work, read [AGENTS.md](../AGENTS.md), this file and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Then verify live GitHub branch, PR, issue and CI state. The backlog contains only unfinished work. Start with its first pending item. Do not repeat completed work, write progress diaries, ask the owner to repeat recorded decisions, or advance a dependent phase around a blocker.

**Delivery priority:** where no runnable installer exists, produce an exact-source, downloadable, checksum-verifiable candidate before doing more status reporting.

## Live repository checkpoint

- Server main: `1fe400ef0c945fd66d00d23e394598c2abd5dd7f`.
- PR #190 (`pqc-gate0-implementation`): open/draft; head `99e260eada628f388c56b050ab8d881a76288383`; base is current main `1fe400ef0c945fd66d00d23e394598c2abd5dd7f`.
- PR #192 (`p0a-installer-serialization`): open/draft; head `f0b096d768d4eeee63077c83fc003738c8b55217`; based on the updated PR #190 head above. Git comparison reports zero commits behind and GitHub reports mergeable.
- The two PRs are now synchronized with the privileged Setup bootstrap-proof work on main. PR #192 retains its stricter proof implementation (locked expiry replacement, read-only verification, reissue and race-safe consumption).
- No independent maintainer review is recorded for either PR. Do not self-approve or invent a reviewer.
- Issue #22 remains the full-system Debian 13/systemd/SELinux-Enforcing gate. Agent enrollment #53 remains blocked behind #22.

## Runnable Setup test candidate

A downloadable Setup test candidate exists:
- GitHub artifact: [`euryphos-setup-test-candidate`, artifact 17183584722](https://github.com/gitarman94/Euryphos/actions/runs/50201502716/artifacts/17183584722).
- Local copy from the verified artifact: `Euryphos-Setup-Test-Candidate-2d4648a.zip`.
- Archive SHA-256: `b5c9ced828173f193e6166ebd1de0961b27af5f495cfc75949f8115c182a2fa9`.
- Contents: Linux amd64, Windows amd64, macOS arm64, `BUILD-INFO.txt`, `SHA256SUMS`.
- Embedded installer source SHA: `2d4648ab1dba25277b4a4b43d8f9eb9338e5f0fc`.
- Its source tree is `abcf5da1fe9a74ab1058d9891408d49fa24f052c`, identical to current PR #192 head `f0b096d` tree. The later PR merge commit changes ancestry, not source contents.
- All internal checksums passed; file types were verified; Linux `-h` and a local HTTPS Setup UI smoke test passed. The local smoke test verified loopback-only binding, served HTTPS with the generated temporary root CA and removed the PEM after SIGTERM.
- Linux requires glibc. Windows/macOS binaries are cross-compiled only and need native runtime qualification.

This is an **unsigned test candidate**, not a signed release and not production approval. It may be used for controlled owner-workstation testing only after the independent review/runbook approval gates and with disposable targets. Do not run it against production hosts.

The PR workflow also builds Setup with `-X main.setupInstallerSourceCommit=<exact source SHA>`; the target plan/installer source is pinned rather than fetched from moving `main`. The tagged-release workflow now includes source-pinned Setup binaries, checksum manifests and provenance verification.

## Next action

Start with the first item in [IMPLEMENTATION_BACKLOG.md](IMPLEMENTATION_BACKLOG.md): arrange independent Server-maintainer review of PR #190, then PR #192 against its synchronized base. There are no submitted reviews and no CODEOWNERS mapping. Do not manufacture an approval.

After review, follow the backlog order: explicit runbook approval, owner-workstation trust import/removal and Setup restart/reconnect, full-system issue #22, then Agent enrollment #53.

## Architecture constraints to retain

- Current selectable deployment remains Master + local SQLite + mandatory co-located NATS. Do not expose remote database/broker, multiple NATS, multi-Master or HA choices yet.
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