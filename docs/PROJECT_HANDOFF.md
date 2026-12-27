# Euryphos — Project Handoff

**Updated:** 2026-12-27  
**Reviewed Server code baseline:** `38106330d6cbf999dea4b786b35f8c7e9e2ebe89`  
**Reviewed Agent code baseline:** `cac3b073c716fa82346a267fe6e4a4790ab4a3e4`  
The Setup bundle below was built from Server main commit `f04e00dc75bcdccbddb37f90a93ec5b6026ab890`, with reviewed Server product-code baseline `38106330d6cbf999dea4b786b35f8c7e9e2ebe89`. The Agent product-code baseline remains `cac3b073c716fa82346a267fe6e4a4790ab4a3e4`; later commits in both repositories update workflow/handoff documentation only.

## Setup remote-workstation correction — retest required

- The first VM attempt exposed that the old candidate bound Setup to `127.0.0.1` and rejected remote browser clients. The old candidate is not suitable for a browser on a separate workstation.
- Working branch: [`fix/setup-remote-workstation`](https://github.com/gitarman94/Euryphos/tree/fix/setup-remote-workstation). It adds explicit `--remote` mode, numbered IPv4 interface selection before listener startup when multiple interfaces are present, and `--ipv4 VM_IP` for non-interactive selection.
- Remote Setup binds only the selected IPv4, generates a temporary ML-DSA TLS identity with that IP SAN, validates Host/origin, and requires a 256-bit URL-fragment session token that is not embedded in served HTML.
- The default remains loopback-only. Remote mode must be restricted by the VM/network firewall to the administrator workstation. The operator must transfer the temporary public root PEM over verified SSH, verify its fingerprint, and remove the browser trust entry when Setup exits.
- Do not retry the previous artifact. Use a new artifact built from this branch after exact-head CI succeeds. No full VM install or remote-browser test is claimed yet.

## Current install-test candidate

- [Setup test candidate](https://github.com/gitarman94/Euryphos/actions/runs/52133968961/artifacts/17986247314) — exact live-main source f04e00dc75bcdccbddb37f90a93ec5b6026ab890.
- [Exact-main Go/installer validation](https://github.com/gitarman94/Euryphos/actions/runs/52133968961) — passed, including the disposable Debian 13/systemd installer integration.
- [Paired Agent/NATS integration](https://github.com/gitarman94/Euryphos/actions/runs/52133968957) — passed on the same Server main head.
- [Agent Go validation](https://github.com/gitarman94/Euryphos-Agent/actions/runs/52133973379) — passed on Agent main 7edad852a9ee781b086d6d5cb51ecdfe0aebe812.
- Setup bundle SHA-256: `f15047b48548677dd031c0f59cc779b20c4d411b2ed5deb3eeb5fcc2c2463383`; Linux amd64 executable SHA-256: `9c2245bd3af00d3b382a7d9d3deeee7989dd3f44de07edd878d06e52fc44971c`.
- Debian 13 integration evidence: [systemd installer](https://github.com/gitarman94/Euryphos/actions/runs/52133968961/artifacts/17985574691), [Setup over SSH](https://github.com/gitarman94/Euryphos/actions/runs/52133968961/artifacts/17985891651), [SSH-loss recovery](https://github.com/gitarman94/Euryphos/actions/runs/52133968961/artifacts/17986017067).
- This is an unsigned disposable alpha candidate. The Debian 13/systemd job is a hosted container test, not a full-system VM/bare-metal installation. Owner-workstation trust/restart and full-system Debian 13 with SELinux Enforcing and actual reboot/recovery remain unqualified.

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

- [Server README](../README.md) — quick-start instructions for the current disposable Debian 13 Setup alpha candidate.
- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) — unfinished work and dependency order.
- [Development Workflow](DEVELOPMENT_WORKFLOW.md) — owner-required delivery process and comment style.
- [Alpha Test Plan](ALPHA_TEST_PLAN.md) and [Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md) — owner test procedures.
- [Crypto Transport Profile](CRYPTO_TRANSPORT_PROFILE.md) — TLS/PQC/SSH requirements.
- [Server #107](https://github.com/gitarman94/Euryphos/issues/107) — CRL freshness and established-session enforcement.
