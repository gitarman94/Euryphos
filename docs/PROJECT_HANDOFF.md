# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-20  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first — mandatory continuation rule

Before doing any work, read [AGENTS.md](../AGENTS.md), this file and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Then verify live GitHub branch, PR, issue and CI state. The backlog contains only unfinished work. Start with its first pending item. Do not repeat completed work, write progress diaries, ask the owner to repeat documented decisions, or advance a dependent phase around a blocker.

**Delivery priority:** where no runnable installer exists, produce an exact-source, downloadable, checksum-verifiable candidate before doing more status reporting.

## Current dependency state

- Server main remains `1fe400ef0c945fd66d00d23e394598c2abd5dd7f`.
- PR #190 remains open/draft at `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, based on main. It has no independent submitted review and no reviewer requested.
- PR #192 remains open/draft and mergeable, stacked on the exact #190 head above. The last installer application/source-and-test head is `d3d0e4510a9c0d06ae71681de00880dcc922bdae`; current live PR head is `ad493e791f228f1d316ceec158a7663b81fd7342` after documentation-only continuation commits. Current-head Server Go push [#50646884926](https://github.com/gitarman94/Euryphos/actions/runs/50646884926), PR Go [#50646892250](https://github.com/gitarman94/Euryphos/actions/runs/50646892250), and paired live NATS lifecycle [#50646892254](https://github.com/gitarman94/Euryphos/actions/runs/50646892254) all passed. Neither #190 nor #192 has an independent submitted review; no reviewer is requested.
- Current source-pinned Setup candidate: artifact [17374437923](https://github.com/gitarman94/Euryphos/actions/runs/50646892250/artifacts/17374437923), source `ad493e791f228f1d316ceec158a7663b81fd7342`, ZIP SHA-256 `f1cc9a551be48f40bf4821b7a94740bf396f3e9e3b4060f9929e56e3c79faea8`. I independently downloaded it, matched the ZIP digest, verified all embedded binary hashes, confirmed Linux ELF/Windows PE32+/macOS arm64 Mach-O formats, and ran Linux `-h` successfully. BUILD-INFO marks it TEST CANDIDATE ONLY. Linux uses glibc; Windows/macOS are cross-compiled only.
- The operator runbook remains DRAFT. No owner-workstation trust/reconnect test or full-system Debian 13/systemd VM/bare-metal qualification has been performed. The first host test is server-only: Master + local SQLite + co-located NATS on one full Debian 13 systemd host, under issue #22.
- A separate Agent cannot currently connect from an external host: the current NATS WSS listener is loopback-only. The minimal one-node public WSS ingress on TCP4/443, DNS/SAN, firewall/routing, TLS 1.3 hybrid and one-NIC behavior must be implemented/qualified under the relevant slice of issue #171 before separate-host Agent enrollment issue #53. Multi-node/HA scope of #171 is not required for that first-client milestone.
- Server's paired lifecycle workflow remains pinned to Agent source commit `1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec`; current Agent main changes are handoff/documentation-only, so the paired runtime pin is source-equivalent.
- Agent PR #86 remains open/draft at `54125083ad02e4e5b452beadc358f6ec18d5e38f`. Exact-head run [#50647401124](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50647401124): Agent validation and Windows process-tree passed; strict DEC-086 supply-chain failed. Product graph is 29/29 allowed; govulncheck 6/6 allowed; Syft scanner graph 297 packages / 286 allowed / 11 denied; Grant 268 / 257 allowed / the same 11 denied. Denied set remains ten MPL-2.0 modules and `howett.net/plist@v1.0.1` BSD-2-Clause-Views. No license exceptions or ignores were added.
- Agent PR #86 diagnostic go-licenses candidate was extended to generate 39 explicit third-party module package patterns. Its fail-closed unit tests and syntax checks pass, but the scan itself remains incomplete: package loading reports that `go.mod` updates are needed and stops during the Agent Linux scan. Artifact [17374093246](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50647401124/artifacts/17374093246) contains only partial reports. It is not a compliant replacement and cannot override Syft/Grant or DEC-086.
- Do not proceed to Gate 0/Gate 1 or advertise remote Agent enrollment until the ordered P0-A server review, runbook/workstation/host gates and public WSS prerequisite are satisfied.

## Next action — controlled P0-A alpha

The owner has directed that independent review and unrelated Gate 0 work must not block the installer alpha. Start with the controlled server-only alpha in [docs/ALPHA_TEST_PLAN.md](ALPHA_TEST_PLAN.md).

- Installer PR [#192](https://github.com/gitarman94/Euryphos/pull/192), branch `p0a-installer-serialization`, exact source head `fb829a5a1760c7d841981454899b30e2b79f3f39`, is an alpha candidate. Exact-head push Go [#50835896804](https://github.com/gitarman94/Euryphos/actions/runs/50835896804), PR Go [#50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829), and paired live NATS [#50835907796](https://github.com/gitarman94/Euryphos/actions/runs/50835907796) passed.
- Use the Setup candidate retained by PR run #50835907829, artifact [17453811376](https://github.com/gitarman94/Euryphos/actions/runs/50835907829/artifacts/17453811376). Linux amd64 is the native build; Windows/macOS remain cross-compiled only.
- Alpha target: one disposable full Debian 13 systemd host, Master + local SQLite + mandatory co-located NATS, no external Agent. Verify the owner workstation's temporary browser trust and hybrid/composite SSH behavior as part of this alpha.
- Record the first-host results and fix functional failures before expanding to Agent/public-WSS or additional topology work.

Review and production/release qualification remain later gates; they are not prerequisites for this alpha. Do not claim production readiness, external Agent reachability, multi-node support, or Gate 0 closure. Keep the Agent enrollment work behind the public WSS and full-host dependencies.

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

At the end of each increment, verify live GitHub state, remove completed tasks from the backlog, update the owning issue/PR with evidence, and leave this handoff with one precise next action## Runnable Setup test candidate

Current exact-head test candidate: artifact [17374437923](https://github.com/gitarman94/Euryphos/actions/runs/50646892250/artifacts/17374437923), from successful PR validation [#50646892250](https://github.com/gitarman94/Euryphos/actions/runs/50646892250). It is pinned to source/Go VCS revision `ad493e791f228f1d316ceec158a7663b81fd7342`, archive size 25,587,136 bytes and ZIP SHA-256 `f1cc9a551be48f40bf4821b7a94740bf396f3e9e3b4060f9929e56e3c79faea8`. Internal `SHA256SUMS` file SHA-256 is `86768e9c836ca4808f8b34a803e8f0863c7fdb1ac577e400904d5f0bf9e45379`. Embedded Linux amd64, Windows amd64 and macOS arm64 hashes were independently verified; file formats were checked and Linux `-h` exits 0. It is unsigned and marked TEST CANDIDATE ONLY. Windows/macOS are cross-compiled only.

Exact-head Server push [#50646884926](https://github.com/gitarman94/Euryphos/actions/runs/50646884926), PR [#50646892250](https://github.com/gitarman94/Euryphos/actions/runs/50646892250), and paired NATS [#50646892254](https://github.com/gitarman94/Euryphos/actions/runs/50646892254) passed hosted CI including Debian 13/systemd container first-install/readiness, real Setup-over-hybrid-SSH and SSH-loss/recovery. No actual full-system owner host has been qualified.

The first real target is one full Debian 13 systemd host running Master + local SQLite + NATS. The one-remote-client test is a later stage: current NATS WSS is loopback-only and requires the minimal public WSS ingress work in #171 before Agent enrollment #53.
## Next action

Obtain an independent Server maintainer review of #190 at `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, then review the full current #192 diff against that exact base. The last installer application/source-and-test head is `d3d0e4510a9c0d06ae71681de00880dcc922bdae`; the later continuation commits on the PR branch update documentation only. No independent review is recorded and no reviewer is requested. Do not self-approve or equate hosted CI with review.

After review, follow the backlog in order: explicit runbook approval, owner-workstation trust import/removal and Setup restart/reconnect, full-system issue #22, then Agent enrollment #53. Container CI clears none of the owner-workstation/full-system gates. Keep Gate 0 and Gate 1 blocked until their stated dependencies pass.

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