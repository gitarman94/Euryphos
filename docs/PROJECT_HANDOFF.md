# Euryphos — Continuation Handoff

## Active CRL regression continuation — 2026-12-22

Main baselines: Server `3afa20d6990912974ea238c84631ff9496ef8629`;
Agent `23658c320f33d19acd055c323b9b533d9aa73e99`. The isolated
`fix/crl-consumer-regressions-20261222` pair ports the missing #181 / Agent #78
consumer regressions, not their stale workflow/dependency changes. Shared fixtures
and device authorization tests move out of `device_mtls_test.go` into NATS-named
files so #194 cannot silently delete them. The presented-Master validation is
extracted without changing runtime decisions; Master/auth-responder TLS tests
cover construction and later handshakes. No new age/session rule is inferred.

**Single next action:** run/review the exact-source native Linux pair: CRL tests
x10, both readonly full suites/vet, and checksum-pinned NATS integration. Record
exact heads, failures and skips on the paired PRs and #107. Shared natsclient tests
pass locally; the Server command is Linux-only and cannot compile on Windows.
Existing CRL serialization / Agent runtime / heartbeat diagnostic candidates are
separate, unintegrated and still need independent review.

Preserve W1/W2 -> #22 acceptance -> accepted Agent package + A1 -> A5 -> independent
source review -> production approval. Owner-workstation/full-system hosts and W2
procedure approval remain unavailable; CI cannot replace them. #86 scanner-license
disposition, independent review and #107 freshness/session decisions remain open.
Gate 0 OPEN; Gate 1 BLOCKED. No merge, deployment, trust change or release approval.
The earlier snapshots below are historical; refresh live GitHub before continuing.

**Snapshot:** 2026-12-21  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first

Read [AGENTS.md](../AGENTS.md), this handoff and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Verify live GitHub branch, PR, issue and CI state before continuing. Preserve project decisions and dependency order. Keep all code, artifacts, evidence and documentation in GitHub.

## Current repository state

- Server main documentation snapshot: `6aed9fe9c3672b58ca09cb9c8ad7cba371af072d`; P0-A integration merge commit: `ac9dc419aca4eb577fabba177a8d456b46a95dcc`.
- PR [#190](https://github.com/gitarman94/Euryphos/pull/190) merged as `b01436660bb398701aef135eeb3dd0265e383f25`; exact-head push Go [#50877890242](https://github.com/gitarman94/Euryphos/actions/runs/50877890242), PR Go [#50877902415](https://github.com/gitarman94/Euryphos/actions/runs/50877902415), and paired live NATS [#50877902480](https://github.com/gitarman94/Euryphos/actions/runs/50877902480) all passed.
- P0-A PR [#192](https://github.com/gitarman94/Euryphos/pull/192) merged as `ac9dc419aca4eb577fabba177a8d456b46a95dcc`; the exact merged tree is `a1e8480472b91bf5c2c409717abf019e015a3221`, identical to the fully validated PR head `cab0e433726fbc6137106346d9d468f0af6cba42`. Immutable Setup installer/source checkpoint: `fb829a5a1760c7d841981454899b30e2b79f3f39`. Exact-head push [#50887950269](https://github.com/gitarman94/Euryphos/actions/runs/50887950269) and PR [#50887958188](https://github.com/gitarman94/Euryphos/actions/runs/50887958188) passed all jobs, including Go, seven minimal images, supply chain, OpenSSH hybrid/composite, and Debian 13/systemd Setup-over-SSH; paired live NATS [#50887958533](https://github.com/gitarman94/Euryphos/actions/runs/50887958533) passed. Post-merge checks on `ac9dc419` passed validate, supply chain, seven image jobs and paired NATS [#50888924722](https://github.com/gitarman94/Euryphos/actions/runs/50888924722); OpenSSH and Setup container jobs were cancelled when the documentation-only follow-up was pushed. The application tree did not change. The current docs-only main snapshot `6aed9fe9` passed paired NATS [#50889258069](https://github.com/gitarman94/Euryphos/actions/runs/50889258069); its other duplicate jobs were cancelled. Do not conflate these CI cancellations with source test failures.
- Exact-source Setup alpha candidate: artifact [17453811376](https://github.com/gitarman94/Euryphos/actions/runs/50835907829/artifacts/17453811376), from PR run [#50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829), source-pinned to `fb829a5a1760c7d841981454899b30e2b79f3f39`. Archive digest: `sha256:b8b8d9e61b302f22e84f5f0b6c2dd093bd7cce6bd540f145c5d42cb2066582cc`; verify binaries using internal `SHA256SUMS`. Linux amd64 is native; Windows/macOS are cross-compiled only.
- Agent PR [#88](https://github.com/gitarman94/Euryphos-Agent/pull/88) is merged as `23658c320f33d19acd055c323b9b533d9aa73e99`; its docs-only head `756b620e0e13cbab9f7f32f9f1e28362c25a2b51` passed push and PR Go validation, supply-chain, and Windows process-tree checks. No Agent runtime source changed. Agent post-merge push validation is still running; Windows process-tree passed, supply-chain and Go validation were pending at the last check.

## Next action — owner-run P0-A alpha on the merged integration

The development implementation is now merged so the integrated deployment can be tested. Do not reintroduce the circular dependency by requiring owner-host deployment results before merge.

Follow [docs/ALPHA_TEST_PLAN.md](ALPHA_TEST_PLAN.md) and [the Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md). First complete the actual Linux workstation temporary browser-root trust import/removal and Setup restart/reconnect/hybrid SSH checks. Then install Master + local SQLite + mandatory co-located NATS on one disposable full Debian 13 systemd VM or bare-metal host with SELinux Enforcing under issue [#22](https://github.com/gitarman94/Euryphos/issues/22). Only after #22 is accepted, qualify DNS/SAN, firewall/routing and one, then five, separate Agents against that same NATS service under [#53](https://github.com/gitarman94/Euryphos/issues/53).

Hosted CI/container runs are not full-system host evidence. No owner-workstation, full-system VM/bare-metal, SELinux-Enforcing or separate-host Agent result is recorded yet. The owner must execute those real-host steps; do not claim them complete from CI.

## Alpha boundaries and downstream work

- One Server is the intended small-fleet layout: Master + local SQLite + one co-located NATS service. The merged PR #192 implementation binds Agent WSS directly to the selected local IPv4:443; native NATS TLS remains on loopback. One NIC/IP is sufficient when Master HTTPS uses another port (for example 8443). Test one Agent, then five, against the same broker. No separate NATS host/cluster is needed for this profile; multi-node/HA remains under #171.
- Issue #22 is the owner-run disposable-host qualification gate after merge. Issue #53 remains dependent on #22.
- Independent review of the merged #190/#192 source and explicit production runbook approval are post-alpha release/production gates, not prerequisites for the integration merge or disposable alpha.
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
