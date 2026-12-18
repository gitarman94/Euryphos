# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-18  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first — mandatory continuation rule

Before doing any work, read [AGENTS.md](../AGENTS.md), this file and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Then verify live GitHub branch, PR, issue and CI state. The backlog is only unfinished work, not a completed-work report. Start with its first pending task. Do not repeat completed work, re-list what is done, write a status diary, ask the owner to repeat recorded decisions, or move to a dependent phase to work around a blocker.

**Delivery priority:** produce a usable, exact-source, downloadable installer/test candidate whenever the repository does not yet provide one. Prefer implementation and test evidence over planning and narration.

## Live repository checkpoint

- Server main: `fe0c8fa7780825d388dce4709ad147bd80c99f69` (re-check live).
- PR #190: open/draft/unmerged; head `d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e`.
- PR #192: open/draft/unmerged; branch `p0a-installer-serialization`; verify latest head live. Base is #190 above. Do not trust an old SHA from a prior chat.
- No independent maintainer review of #190/#192 is recorded. Do not self-approve or invent a reviewer.
- Issue #22 is open and requires full-system Debian 13/systemd/SELinux-Enforcing qualification. Issue #53 remains blocked by #22.
- No signed GitHub Release currently exists. A CI artifact is not a signed release or production-approved installer.

## Immediate work — create something the owner can run

A source-pinned Setup test-candidate bundle is being added to `.github/workflows/go.yml`. It is intended to contain Linux amd64, Windows amd64 and macOS arm64 Setup binaries, `BUILD-INFO.txt`, `SHA256SUMS`, and a Linux `-h` startup smoke test.

The binary must be linked with `-X main.setupInstallerSourceCommit=<exact commit SHA>`. For pull-request builds this must be the PR head SHA; for push builds it must be the pushed SHA. Otherwise Setup may resolve installer source from moving `main`, and the binary is not an exact-source candidate.

**Next action:** inspect current PR #192 head and its Go workflow; verify the `euryphos-setup-test-candidate` artifact exists; download it; confirm the embedded source SHA; verify `sha256sum --check SHA256SUMS`; check the Linux binary with `file`; and run `./euryphos-setup-linux-amd64 -h`. Fix a build or packaging failure rather than just narrating it.

The candidate is for controlled testing only. It is unsigned, not a tagged release and not production-approved. The target installer builds Server and PKI from the exact source commit pinned into the Setup binary. Full host execution remains subject to independent PR/runbook review and the acceptance sequence below.

## Blocking order

1. Verify and deliver the exact-source Setup test artifact.
2. Obtain independent maintainer review/approval for PRs #190 and #192.
3. Obtain explicit independent approval of the DRAFT installer operator runbook.
4. Qualify browser trust import/removal and Setup restart/reconnect on the actual owner workstation.
5. Complete issue #22 on full Debian 13/systemd VM or bare metal with SELinux Enforcing, failure/rollback/interruption and actual reboot/recovery.
6. Only after #22 passes, proceed to Agent installer/enrollment and external WSS qualification in #53.

Do not skip dependencies. Exact host test matrix and evidence requirements are in #22 and [INSTALLER_OPERATOR_RUNBOOK.md](INSTALLER_OPERATOR_RUNBOOK.md).

## Architecture constraints to retain

- Selectable deployment remains Master + local SQLite + mandatory co-located NATS. Do not expose remote DB/broker, multiple NATS, multi-Master or HA choices yet.
- Agent management is outbound per-device NATS WSS/TLS TCP 443. No Agent HTTPS fallback. Agents never use SSH.
- SSH is only workstation Setup → Server infrastructure installation/maintenance. Require hybrid ML-KEM/X25519 KEX and composite ML-DSA/Ed25519 host/user signatures; reject classical-only negotiation.
- Require TLS 1.3 with approved standardized hybrid key establishment on every Euryphos TLS leg, including private links. No downgrade or unapproved MITM/termination.
- TCP4 preferred; NATS WSS on dedicated ingress IPv4/TCP 443. Master and NATS share port 443 only on distinct local IPs.
- Private keys stay on destination hosts. No live CA/device/NKEY/JWT/XKey identity migration without explicit interoperability and rollback evidence.
- Agent Linux service is root and Windows service is SYSTEM; Agent operational data is encrypted locally.
- Do not execute Policy snapshots until the owner approves language, triggers, execution identity, conflicts, signing and rollback semantics.
- No unsupported production, FIPS, NIST, FedRAMP, CNSA 2.0 or million-endpoint capacity claim.

## Where to continue

- [AGENTS.md](../AGENTS.md): mandatory session continuity and delivery rules.
- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): pending tasks only, ordered by dependency.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): host/workstation procedures and approval register; remains DRAFT.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact algorithm/trust policy.
- Issues #22, #53, #107, #108, #171, #173, #182 and #183 contain their owning acceptance criteria.

At the end of each increment, verify live GitHub state, remove completed tasks from the backlog, update the owning issue/PR with evidence, and leave this handoff with one precise next action.