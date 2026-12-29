# Euryphos — Project Handoff

**Updated:** 2026-12-27  
**Server product-code baseline:** `2d99e1c1e5ea855d078ac6c673cbc2bf03acfd09`  
**Reviewed Agent product-code baseline:** `cac3b073c716fa82346a267fe6e4a4790ab4a3e4`

## Setup remote-workstation correction and terminal-copy certificate bootstrap

- The first VM attempt exposed that the previous Setup candidate bound to `127.0.0.1` and rejected remote browser clients. Do not use that old candidate for a separate browser workstation.
- Server PR [#207](https://github.com/gitarman94/Euryphos/pull/207) is merged as `2d99e1c1e5ea855d078ac6c673cbc2bf03acfd09`.
- Default Setup remains loopback-only. `--remote` selects the only active non-loopback IPv4 automatically or presents a numbered interface/address list and waits for an explicit choice before creating the listener. `--ipv4 VM_IP` selects an active local IPv4 non-interactively and implies remote mode.
- Remote Setup binds only to the selected IPv4, generates a temporary ML-DSA-44 TLS identity with that address in its IP SAN, validates Host and HTTPS same-origin requests, and requires a 256-bit session token supplied in the URL fragment. The token is removed from the address bar, stored only in browser-tab session storage, and is not embedded in served HTML.
- The URL token is a bearer credential, distinct from the CA fingerprint: the fingerprint authenticates the HTTPS server; the token authorizes the Setup session. The token is sent only in the `X-Euryphos-Setup-Token` API header; the fragment is not sent in HTTP requests, and Setup sets `Referrer-Policy: no-referrer`. Anyone with the complete URL can control the live session. There is no separate idle/wall-clock expiry today; stopping the Setup process invalidates it. Closing the browser tab alone does not revoke it. Keep both ports restricted to the administrator workstation and never publish the full URL.
- The VM terminal prints the temporary public root PEM as a copyable block and launches a separate HTTP certificate helper on the selected IPv4. The browser workstation pastes the public block into that static helper to create a local PEM download; the pasted text is not posted to the VM, and the helper has no Setup token or API access. Verify the downloaded file's DER SHA-256 locally against the value in the VM terminal before importing only that root for TLS server authentication. Restrict both helper and HTTPS ports to the administrator workstation and remove the browser trust entry when Setup exits. No SSH/SCP or VM file copy is needed for browser trust.
- Manual runtime smoke test on a disposable Linux container verified the selected IPv4 listener, TLS certificate IP SAN, token absence from HTML, 401 without token, 200 for a valid same-origin token, 403 for incorrect Origin/Host, and temporary PEM cleanup. This is not the owner's VM or a separate physical workstation test.

## Previous install-test candidate — superseded for clipboard trust

- [Direct anonymous Setup download](https://nightly.link/gitarman94/Euryphos/suites/141010245099/artifacts/17993746966) — [artifact #17993746966](https://github.com/gitarman94/Euryphos/actions/runs/52153005198/artifacts/17993746966).
- [Exact-source validation run #52153005198](https://github.com/gitarman94/Euryphos/actions/runs/52153005198) — passed Go tests/vet, supply chain, Setup browser trust tests for loopback and remote IPv4, cross-platform Setup builds, OpenSSH hybrid/composite interoperability, Debian 13/systemd container installation, Setup-over-SSH and injected SSH-loss/read-only recovery.
- Candidate build source pin: `ee974d57363b49e8ceb43a1b1e42d86c74d84d16`. The candidate tree is identical to merged Server main `2d99e1c1e5ea855d078ac6c673cbc2bf03acfd09`.
- Setup ZIP SHA-256: `62fb3356d126ae64f193fe2c15cce69155f6f74214355725b40ddfd9ef00b4a7`; Linux amd64 executable SHA-256: `d0fc33d5fa2ad349b3ba424c3627b63ce8ed838f7eff2e636b46ec4610da88e6`.
- Artifact size 25,637,360 bytes; expires 2027-03-27. Candidate is unsigned and for disposable alpha testing only.
- Debian 13 evidence artifacts: [systemd installer #17993446442](https://github.com/gitarman94/Euryphos/actions/runs/52153005198/artifacts/17993446442), [Setup-over-SSH #17993517785](https://github.com/gitarman94/Euryphos/actions/runs/52153005198/artifacts/17993517785), [SSH-loss recovery #17993561922](https://github.com/gitarman94/Euryphos/actions/runs/52153005198/artifacts/17993561922). These are hosted container/CI results, not full-system VM qualification.
- Artifact #17993746966 is the previous candidate. It includes the remote Setup correction but does not include the terminal-copy certificate helper; do not use it for the current no-SSH browser trust test.
- Server PR [#208](https://github.com/gitarman94/Euryphos/pull/208) adds the isolated HTTP paste helper, copyable terminal PEM, explicit browser-only UI path and updated directions. Exact-source validation is running; no replacement artifact is available yet.
- The replacement candidate must be produced from PR #208's exact source head after all CI jobs pass. A browser-only UI test stops at the Setup browser session page with the optional target-connection section left collapsed; no SSH is opened. Target installation/management still uses hybrid/composite SSH.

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
