# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-21  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first

Read [AGENTS.md](../AGENTS.md), this handoff and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Verify live GitHub branch, PR, issue and CI state before continuing. Preserve project decisions and dependency order. Keep all code, artifacts, evidence and documentation in GitHub.

## Current repository state

- Server main: `1fe400ef0c945fd66d00d23e394598c2abd5dd7f`.
- PR [#190](https://github.com/gitarman94/Euryphos/pull/190): open, Ready for review, unmerged; current head `cbc7787c677a9cdd26fe32a6c0e547de2d62b781`. This adds numeric TCP-port normalization and a same-IP/same-port collision regression to the previously validated prerequisite code; exact-head CI for this increment is pending. Earlier source checkpoint `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7` and its exact-head CI passed.
- PR [#192](https://github.com/gitarman94/Euryphos/pull/192): open, draft, unmerged; branch `p0a-installer-serialization`; synchronized to PR #190 head `cbc7787c677a9cdd26fe32a6c0e547de2d62b781`. Its installer/source-and-test checkpoint remains `fb829a5a1760c7d841981454899b30e2b79f3f39`; the current head also contains prerequisite-base synchronization and documentation updates. Use the live PR for the current branch head.
- #192 source-head automation passed: push Go [#50835896804](https://github.com/gitarman94/Euryphos/actions/runs/50835896804), PR Go [#50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829), paired live NATS [#50835907796](https://github.com/gitarman94/Euryphos/actions/runs/50835907796). The pre-documentation-sync branch tip `7c4e00763e6034ea81d4aa5b99dce18d1365293e` also passed push Go [#50868874445](https://github.com/gitarman94/Euryphos/actions/runs/50868874445), PR Go [#50868886487](https://github.com/gitarman94/Euryphos/actions/runs/50868886487) and paired live NATS [#50868886288](https://github.com/gitarman94/Euryphos/actions/runs/50868886288). Coverage includes Go tests/vet, builds, source-pinned Linux Setup candidate, supply chain, OpenSSH hybrid/composite interop, seven minimal-image lock jobs, Debian 13/systemd container first install, Setup-over-SSH and SSH-loss recovery. These runs do not replace the owner-run full-system alpha.
- Exact-source Setup candidate: GitHub Actions artifact [17453811376](https://github.com/gitarman94/Euryphos/actions/runs/50835907829/artifacts/17453811376), from PR run #50835907829. Archive digest `sha256:b8b8d9e61b302f22e84f5f0b6c2dd093bd7cce6bd540f145c5d42cb2066582cc`; verify each executable using the artifact's internal `SHA256SUMS`. Linux amd64 is built natively; Windows/macOS are cross-compiled only.
- PR #192 now records the alpha plan and owner-directed sequencing. Independent review is deferred as an alpha prerequisite but remains a merge/release/production gate.

## Next action — run the P0-A server-only alpha

Follow [docs/ALPHA_TEST_PLAN.md](ALPHA_TEST_PLAN.md) and the synchronized [Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md).

The supported alpha starts with one disposable full Debian 13 systemd VM or bare-metal host running Master + local SQLite + mandatory co-located NATS. That same broker is intended to serve multiple remote Agents. The Setup code in #192 directly binds Agent WSS to the selected local IPv4:443; one NIC/IP is sufficient when Master HTTPS uses another port such as 8443. Use the exact candidate from run #50835907829. Verify the owner workstation's temporary Setup-root trust lifecycle and hybrid/composite SSH. After the Server activation/host gate passes, qualify external DNS/firewall/routing and enroll one Agent, then five Agents, against that same NATS service. See [the Alpha Test Plan](ALPHA_TEST_PLAN.md).

Hosted container CI does not prove full-system or separate-host reachability. Alpha use is not production authorization.

## Alpha boundaries and downstream work

- One Server is the intended small-fleet layout: Master + local SQLite + one co-located NATS service. PR #192 already implements direct Agent WSS binding to a selected local IPv4:443; native NATS TLS remains on loopback. One NIC/IP is sufficient when Master HTTPS uses another port (for example 8443). External DNS/firewall/routing and separate-host Agent qualification remain under #53 after #22. Test one Agent, then five, against the same broker. No separate NATS host/cluster is needed for this profile; multi-node/HA remains under #171.
- Issue [#22](https://github.com/gitarman94/Euryphos/issues/22) remains open for full-system Debian 13/systemd + SELinux-Enforcing install, activation, failure/rollback/interruption and reboot/recovery.
- Independent review of #190 then #192 and explicit production runbook approval are deferred until after the first alpha feedback cycle.
- PQC Gate 0 remains open and Gate 1 blocked. Do not claim production readiness, external Agent connectivity, multi-node/HA support, FIPS/NIST/FedRAMP/CNSA claims or million-endpoint capacity.
- Agent PR [#86](https://github.com/gitarman94/Euryphos-Agent/pull/86) remains separately blocked by DEC-086 supply-chain scanner license findings. Do not weaken license policy or add unapproved exceptions.

## Architecture constraints to retain

- Current selectable deployment: Master + local SQLite + mandatory co-located NATS only.
- Agents use outbound NATS WSS/TLS on TCP 443; no Agent HTTPS fallback. Agents never use SSH.
- SSH is only workstation Setup → Server installation/maintenance, using hybrid ML-KEM/X25519 KEX and composite ML-DSA/Ed25519 host/user signatures; no classical fallback.
- TLS 1.3 with approved standardized hybrid key establishment on every Euryphos TLS leg, including private links.
- TCP4 preferred. NATS WSS uses dedicated ingress IPv4/TCP 443. Master and NATS can share port 443 only on distinct local IPs.
- Private keys stay on destination hosts. No live CA/device/NKEY/JWT/XKey identity migration without interoperability and rollback evidence.
- Do not execute Policy snapshots until the owner approves language, triggers, execution identity, conflicts, signing and rollback semantics.

## Core references

- [AGENTS.md](../AGENTS.md)
- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md)
- [P0-A Alpha Test Plan](ALPHA_TEST_PLAN.md)
- [Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md)
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md)
- [Setup Candidate Archive Register](SETUP_TEST_CANDIDATE_ARCHIVE.md)
- Issues #22, #53, #107, #108, #171, #173, #182 and #183 contain their owning acceptance criteria.
