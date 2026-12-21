# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-21  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first

Read [AGENTS.md](../AGENTS.md), this handoff and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Verify live GitHub branch, PR, issue and CI state before continuing. Preserve project decisions and dependency order. Keep all code, artifacts, evidence and documentation in GitHub.

## Current repository state

- Server main includes PR #190, merged with commit `b01436660bb398701aef135eeb3dd0265e383f25`. The merged PR head was `cbc7787c677a9cdd26fe32a6c0e547de2d62b781`; exact-head push Go [#50877890242](https://github.com/gitarman94/Euryphos/actions/runs/50877890242), PR Go [#50877902415](https://github.com/gitarman94/Euryphos/actions/runs/50877902415), and paired live NATS [#50877902480](https://github.com/gitarman94/Euryphos/actions/runs/50877902480) all passed.
- PR [#192](https://github.com/gitarman94/Euryphos/pull/192) is the remaining P0-A integration change. It now targets `main`; the application/source checkpoint is `fb829a5a1760c7d841981454899b30e2b79f3f39`. The exact branch tip before this documentation-policy correction was `73932674dfb5f70c837529e7b79eaa6008f439a7`; see the live PR for the new documentation-only tip and current checks.
- That PR #192 tip passed exact-head push Go [#50878086767](https://github.com/gitarman94/Euryphos/actions/runs/50878086767), PR Go [#50878094315](https://github.com/gitarman94/Euryphos/actions/runs/50878094315), and paired live NATS [#50878094063](https://github.com/gitarman94/Euryphos/actions/runs/50878094063). The branch correction in this commit changes documentation only; no installer/runtime source is changed.
- The exact-source Setup alpha candidate remains artifact [17453811376](https://github.com/gitarman94/Euryphos/actions/runs/50835907829/artifacts/17453811376) from PR run [#50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829), source-pinned to `fb829a5a1760c7d841981454899b30e2b79f3f39`. Archive digest: `sha256:b8b8d9e61b302f22e84f5f0b6c2dd093bd7cce6bd540f145c5d42cb2066582cc`; verify the binaries using the artifact's internal `SHA256SUMS`. Linux amd64 is native; Windows/macOS are cross-compiled only.
- Agent PR [#88](https://github.com/gitarman94/Euryphos-Agent/pull/88) is a docs-only handoff synchronization; its exact-head push and PR validation passed. No Agent runtime source changed.

## Next action — merge P0-A, then run the owner alpha

The owner has directed that a CI-green development candidate be merged so that the integrated deployment can be tested. Do not create a circular gate by requiring owner-host deployment results before merging the code needed to run those tests. PR #192 should be merged after its current exact-head CI is green. This integration merge is not a production deployment or release approval.

After merge, follow [docs/ALPHA_TEST_PLAN.md](ALPHA_TEST_PLAN.md) and the [Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md). First use the immutable Setup candidate above on the intended Linux workstation to qualify temporary browser-root trust import/removal and hybrid/composite SSH. Then install Master + local SQLite + mandatory co-located NATS on one disposable full Debian 13 systemd VM or bare-metal host with SELinux Enforcing under issue [#22](https://github.com/gitarman94/Euryphos/issues/22). Only after #22 passes, qualify DNS/firewall/routing and one, then five, separate Agents against the same NATS service under [#53](https://github.com/gitarman94/Euryphos/issues/53).

Hosted CI/container runs are not full-system host evidence. No owner-workstation, full-system VM/bare-metal, SELinux-Enforcing or separate-host Agent result is recorded yet.

## Alpha boundaries and downstream work

- One Server is the intended small-fleet layout: Master + local SQLite + one co-located NATS service. PR #192 implements direct Agent WSS binding to the selected local IPv4:443; native NATS TLS remains on loopback. One NIC/IP is sufficient when Master HTTPS uses another port (for example 8443). Test one Agent, then five, against the same broker. No separate NATS host/cluster is needed for this profile; multi-node/HA remains under #171.
- Issue #22 is an owner-run disposable-host qualification gate after merge, not a merge prerequisite. Issue #53 remains dependent on #22.
- Independent review of the merged #190/#192 source and explicit production runbook approval are deferred until after alpha; they remain release/production gates, not blockers to merging the controlled alpha candidate.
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
