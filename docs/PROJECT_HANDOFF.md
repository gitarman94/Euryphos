# Euryphos — Project Handoff

## Corrected Setup deployment model — active implementation branch

The owner has clarified that Setup is an infrastructure-hosted deployment controller. The administrator's workstation runs only the browser UI; it is not an SSH client or target. Setup initiates SSH from its infrastructure host to each target machine.

- Implementation is in progress on branch `fix/infrastructure-setup-ssh-certificate`; it is not merged to `main` and the published alpha binary below still contains the incorrect workstation SSH labels/authentication flow. Do not use that old binary for SSH certificate validation.
- The branch replaces workstation key paths and `SSH_AUTH_SOCK` usage with a composite SSH user-certificate flow. Setup generates an ephemeral composite client keypair on the infrastructure controller and keeps the private key in process memory only. The authenticated UI displays only its public key/fingerprint; the operator obtains a short-lived User CA-signed certificate and submits only that certificate and the User CA public key. Setup validates the CA signature, account principal, bounded validity, extension restrictions and match to its in-memory key before hybrid SSH. Browser fields clear after connection attempts; Setup shutdown drops the in-memory signer.
- Current alpha still connects to one target. The target must already trust the User CA public key via `TrustedUserCAKeys`; target host keys are still approved individually by out-of-band fingerprint. SSH authentication is certificate-only; password bootstrap is disabled until the separate bounded CA-trust flow is implemented under #171. No component placement or multi-target support is claimed.
- Fleet trust architecture is defined in [Crypto Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): distinct SSH User CA and SSH Host CA; public trust keys distributed to the appropriate machines; CA private keys remain offline; each server has its own host key; Setup client user certs are short-lived and scoped. Automated trust distribution, rotation and multi-host role orchestration remain under #171.

**Updated:** 2026-12-30  
**Server source baseline:** `9ad29e38848713f03b6fca207091f112bfd9dbf5`  
**Reviewed Agent product-code baseline:** `cac3b073c716fa82346a267fe6e4a4790ab4a3e4`

## Browser access to the infrastructure Setup controller — implemented and CI-validated

- The first VM attempt exposed that the previous Setup candidate bound to `127.0.0.1` and rejected remote browser clients. Do not use that old candidate for a separate browser workstation.
- Server PR [#207](https://github.com/gitarman94/Euryphos/pull/207) is merged as `2d99e1c1e5ea855d078ac6c673cbc2bf03acfd09`.
- Default Setup remains loopback-only. `--remote` selects the only active non-loopback IPv4 automatically or presents a numbered interface/address list and waits for an explicit choice before creating the listener. `--ipv4 VM_IP` selects an active local IPv4 non-interactively and implies remote mode.
- Remote Setup binds only to the selected IPv4, generates a temporary ML-DSA-44 TLS identity with that address in its IP SAN, validates Host and HTTPS same-origin requests, and requires a 256-bit session token supplied in the URL fragment. The token is removed from the address bar, stored only in browser-tab session storage, and is not embedded in served HTML.
- Restrict the selected TCP port in the VM/network firewall to the administrator workstation's source IP. Remote Setup prints the temporary public root PEM in the VM terminal; copy/paste that text into a workstation-local file, compare its DER SHA-256 fingerprint, import only that root for TLS server authentication, then remove the trust entry and local PEM after Setup exits. No SSH/scp or remote file transfer is needed for certificate trust bootstrap.
- Manual runtime smoke test on a disposable Linux container verified the selected IPv4 listener, TLS certificate IP SAN, token absence from HTML, 401 without token, 200 for a valid same-origin token, 403 for incorrect Origin/Host, and temporary PEM cleanup. This is not the owner's VM or a separate physical workstation test.

## Superseded published alpha candidate — provenance only

- [Superseded direct public Setup download — do not use for SSH testing](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-8a5edc7f0d55/euryphos-setup-test-candidate.zip) — [public prerelease page](https://github.com/gitarman94/Euryphos/releases/tag/setup-alpha-8a5edc7f0d55); no GitHub account required.
- [SHA-256 manifest](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-8a5edc7f0d55/euryphos-setup-test-candidate-SHA256SUMS.txt).
- [Exact-source validation run #52783804632](https://github.com/gitarman94/Euryphos/actions/runs/52783804632) — **all jobs passed**, including Go tests/vet, supply-chain, Setup browser trust for loopback and remote IPv4 (including terminal PEM copy/paste), cross-platform Setup builds, hybrid/composite OpenSSH interoperability, Debian 13/systemd first-install/readiness, Setup-over-SSH and injected SSH-loss/read-only recovery.
- Candidate binary source pin: `8a5edc7f0d553ba5ecc8160054051beeffa8f991`; build metadata records this exact VCS revision and a clean source tree.
- Release ZIP SHA-256: `47a916a66cf213a854564417ca27459126df0d73661b0f5be27558ae4d61bcc4`; Linux amd64 executable SHA-256: `0b656d8bb7b2ca52fac75cd2bd1ecb0aee9684e67f59a62c9d03490c387c2f0f`. ZIP size 25,387,994 bytes.
- Debian 13 CI evidence: [systemd installer #18254262993](https://github.com/gitarman94/Euryphos/actions/runs/52783804632/artifacts/18254262993), [Setup-over-SSH #18255745115](https://github.com/gitarman94/Euryphos/actions/runs/52783804632/artifacts/18255745115), and [SSH-loss recovery #18253478965](https://github.com/gitarman94/Euryphos/actions/runs/52783804632/artifacts/18253478965). These are hosted container/CI results, not full-system VM qualification.
- This is an unsigned tagged prerelease for disposable alpha testing, not a production release. Full-system Debian 13 VM/bare-metal qualification, owner-workstation trust/restart and real external Agent reachability remain outstanding.
- The candidate includes the remote Setup terminal PEM copy/paste trust bootstrap. Use `--remote` or `--ipv4 VM_IP`, restrict the Setup port to the browser workstation's source IP, compare the printed PEM's DER SHA-256 fingerprint, and import only that root for TLS server authentication. Certificate trust bootstrap does not need SSH/scp; Setup-to-target administration uses SSH from the infrastructure controller. The admin workstation does not initiate SSH.

## Delivery order

1. Complete PR #209's controller-originated SSH certificate implementation and publish a replacement alpha. Then use that exact replacement through the actual Setup and single-node installation on a disposable Debian 13 system. Record the first real failure or usability issue before expanding scope. Follow the [Alpha Test Plan](ALPHA_TEST_PLAN.md) and [Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md).
2. Complete Server issue [#22](https://github.com/gitarman94/Euryphos/issues/22): full Debian 13/systemd host, SELinux Enforcing, installation, activation/readiness, recovery and actual reboot.
3. Only after #22, qualify one then five separate Agents under [#53](https://github.com/gitarman94/Euryphos/issues/53).

## Live blockers and boundaries

- Server [PR #202](https://github.com/gitarman94/Euryphos/pull/202) remains open/draft. Its certificate-expiry correction and review dependency must be respected before the dependent registry/KICK work.
- PQC Gate 0 remains open and Gate 1 blocked under [#183](https://github.com/gitarman94/Euryphos/issues/183).
- Agent [PR #97](https://github.com/gitarman94/Euryphos-Agent/pull/97) remains open/draft with the Agent package license disposition unresolved. This does not block the Server-only alpha; it blocks accepting an Agent package for #53/release.
- Single-node topology: Master + local SQLite + one required co-located NATS. Agent WSS terminates directly in NATS on the selected local IPv4/TCP 443; native Master-to-NATS TCP/TLS remains loopback-only.
- Agent remains SSH-free, outbound NATS WSS only, with no inbound management listener or HTTPS management fallback. SSH is controller-to-target infrastructure administration only; the browser workstation is never an SSH endpoint.
- Multi-node component placement, multiple NATS, shared/replicated database, HA, controller-managed SSH CA trust distribution and per-target role orchestration remain under [#171](https://github.com/gitarman94/Euryphos/issues/171). The single-node alpha does not provide these capabilities.

## Canonical references

- [Server README](../README.md) — quick-start instructions for the current disposable Debian 13 Setup alpha candidate.
- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) — unfinished work and dependency order.
- [Development Workflow](DEVELOPMENT_WORKFLOW.md) — owner-required delivery process and comment style.
- [Alpha Test Plan](ALPHA_TEST_PLAN.md) and [Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md) — owner test procedures.
- [Crypto Transport Profile](CRYPTO_TRANSPORT_PROFILE.md) — TLS/PQC/SSH requirements.
- [Server #107](https://github.com/gitarman94/Euryphos/issues/107) — CRL freshness and established-session enforcement.
