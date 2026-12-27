# Euryphos — Project Handoff

**Updated:** 2026-12-27  
**Reviewed Server code baseline:** `38106330d6cbf999dea4b786b35f8c7e9e2ebe89`  
**Reviewed Agent code baseline:** `cac3b073c716fa82346a267fe6e4a4790ab4a3e4`  
The latest main commits also include documentation-only workflow updates (Server PR #206 and Agent PR #103). Verify live main heads before development.

## Current install-test candidate

- [Setup test candidate](https://github.com/gitarman94/Euryphos/actions/runs/51447244572/artifacts/17710003444)
- [Exact-main validation](https://github.com/gitarman94/Euryphos/actions/runs/51447244572) — passed on the reviewed Server code baseline.
- [Paired Agent/NATS integration](https://github.com/gitarman94/Euryphos/actions/runs/51447244544) — passed on the same Server code baseline.
- Artifact SHA-256: `962af8a1be5144763123e387b1b797c94100a1fbff3952928b8073e7c8990abd`.
- This is an unsigned disposable alpha candidate. CI/container success is not owner-workstation or full-system host acceptance.

## Delivery order

1. Get the current candidate through the actual Setup and single-node installation on a disposable Debian 13 system. Record the first real failure or usability issue and fix it before expanding scope. Follow the [Alpha Test Plan](ALPHA_TEST_PLAN.md) and [Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md).
2. Complete Server issue [#22](https://github.com/gitarman94/Euryphos/issues/22): full Debian 13/systemd host, SELinux Enforcing, installation, activation/readiness, recovery and actual reboot.
3. Only after #22, qualify one then five separate Agents under [#53](https://github.com/gitarman94/Euryphos/issues/53).

## Live blockers and boundaries

- Server [PR #202](https://github.com/gitarman94/Euryphos/pull/202) remains open/draft. Its certificate-expiry correction and review dependency must be respected before the dependent registry/KICK work.
- PQC Gate 0 remains open and Gate 1 blocked under [#183](https://github.com/gitarman94/Euryphos/issues/183).
- Agent [PR #97](https://github.com/gitarman94/Euryphos-Agent/pull/97) remains open/draft with the Agent package license disposition unresolved. This does not block the Server-only alpha; it blocks accepting an Agent package for #53/release.
- Single-node topology: Master + local SQLite + one required co-located NATS. Agent WSS terminates directly in NATS on the selected local IPv4/TCP 443; native Master-to-NATS TCP/TLS remains loopback-only.
- Agent remains SSH-free, outbound NATS WSS only, with no inbound management listener or HTTPS management fallback. SSH is for workstation-to-Server administration only.
- Multi-node/multi-NATS/HA remains [#171](https://github.com/gitarman94/Euryphos/issues/171), after the single-node product path.

## Canonical references

- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) — unfinished work and dependency order.
- [Development Workflow](DEVELOPMENT_WORKFLOW.md) — owner-required delivery process and comment style.
- [Alpha Test Plan](ALPHA_TEST_PLAN.md) and [Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md) — owner test procedures.
- [Crypto Transport Profile](CRYPTO_TRANSPORT_PROFILE.md) — TLS/PQC/SSH requirements.
- [Server #107](https://github.com/gitarman94/Euryphos/issues/107) — CRL freshness and established-session enforcement.
