# Euryphos — Project Handoff



## P0 blocker — browser-only Setup access and controller-managed node trust (#210)

Server issue [#210](https://github.com/gitarman94/Euryphos/issues/210) is now the first deployment blocker. The currently published Setup alpha (source `07ec85d07645300012ea868a1ae81b2669b07110`) generates a self-signed temporary HTTPS root and instructs the operator to import it into the browser workstation. This is rejected: the workstation is configuration-only and must not receive Euryphos certificates, keys or trust material. The existing alpha also assumes that the target already has the SSH User CA public key installed. Do not use this candidate for remote owner testing or claim the browser trust path is accepted.

The unique Setup URL and its high-entropy fragment token remain the access mechanism. The controller must independently provide browser-trusted HTTPS for the exact URL host; the token is authorization, not TLS server authentication. Do not downgrade to HTTP or bypass browser warnings. If a browser-trusted HTTPS identity cannot be established, Setup must fail closed.

Deployment trust is a separate controller-owned operation over hybrid/composite SSH. A single physical node receives only trust required by its own services. In multi-node layouts, Setup distributes the relevant public trust anchors to every node that must authenticate peer services. Each node generates and retains its own private service and SSH host keys. Deployment service CA, SSH User CA and SSH Host CA remain separate; their private signing keys are never distributed. Agents stay SSH-free. See [#171](https://github.com/gitarman94/Euryphos/issues/171) and the P0 acceptance contract in [#210](https://github.com/gitarman94/Euryphos/issues/210).
**Updated:** 2026-12-30  
**Server product-code baseline:** `07ec85d07645300012ea868a1ae81b2669b07110`  
**Reviewed Agent product-code baseline:** `a5498e440870d3c3e855d3ec470e47c92f06dc66`

## Infrastructure-hosted Setup and certificate-only SSH — merged

Server PR [#209](https://github.com/gitarman94/Euryphos/pull/209) is merged into `main` as `07ec85d07645300012ea868a1ae81b2669b07110`. The administrator's workstation is a browser-only configuration client; it is not an SSH endpoint. Setup runs on an infrastructure controller and originates SSH connections to the selected target server.

- Setup generates a fresh composite ML-DSA-44/Ed25519 SSH client keypair in the controller process. Its private key remains in memory only and is never written to disk or sent to the browser. The authenticated UI displays only the public key and fingerprint.
- The operator has the offline SSH User CA sign that exact controller public key for the target account, then submits only the short-lived certificate and User CA public key through the authenticated UI. Setup validates composite algorithms, CA signature, account principal, certificate-to-controller-key match, finite validity of no more than 15 minutes, and rejects forwarding/PTY extensions and critical-option overrides.
- The current single-target alpha is certificate-only. The target must already trust the User CA public key through `TrustedUserCAKeys`; first-use target host identity is approved individually by out-of-band fingerprint. Password SSH authentication is disabled. A bounded CA-trust bootstrap is not implemented.
- Setup's client private identity is process-scoped; restarting Setup creates a new identity and requires a new short-lived user certificate. The browser workstation does not need an SSH private-key file, SSH agent, SSH client or route to the target SSH port.
- Multi-target component placement, distributed roles, automated fleet CA distribution/rotation and shared SSH Host CA validation remain under [#171](https://github.com/gitarman94/Euryphos/issues/171). Agents remain SSH-free.

## Existing public Setup alpha candidate — provenance only; blocked for remote use

**P0 BLOCKER:** this release contains the rejected browser-workstation root-import workflow and preinstalled-target-User-CA requirement. It is not an acceptable remote Setup candidate. The artifacts and CI links below are retained for provenance only; do not use the binary for owner remote Setup or full-system qualification until a replacement explicitly closes [#210](https://github.com/gitarman94/Euryphos/issues/210).

- [Direct public download](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate.zip) — no GitHub account required.
- [Public prerelease page](https://github.com/gitarman94/Euryphos/releases/tag/setup-alpha-07ec85d07645) and [SHA-256 manifest](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate-SHA256SUMS.txt).
- Source pin: `07ec85d07645300012ea868a1ae81b2669b07110`; public release ZIP SHA-256: `3a44279eb04a18a040f1079b81a7b5d01db6ec6ecd2bee4c8e52acb321c983f2`; Linux amd64 executable SHA-256: `a8f45b714d413071aab062ad5448856dfc3f0d9da76f27db647da47e9b9020c8`.
- [Exact-source Go validation #52839179621](https://github.com/gitarman94/Euryphos/actions/runs/52839179621) passed all 41 historical validation steps, including Chrome trust-store import/removal, OpenSSH 10.6p1 hybrid/composite user-certificate interoperability, and Debian 13/systemd install/Setup-over-SSH/SSH-loss recovery. The browser trust tests validate the now-rejected workstation-root design; they do not satisfy #210.
- [NATS/Agent lifecycle #52839179574](https://github.com/gitarman94/Euryphos/actions/runs/52839179574) passed.
- Hosted CI artifacts: [candidate bundle](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18277682654), [Debian 13 first install](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18276788196), [Setup-over-SSH](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18277827938), [SSH-loss recovery](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18277147575).
- The candidate is unsigned and must not be used for remote owner testing. Hosted container CI does not qualify a full-system Debian 13 VM/bare-metal host, SELinux-Enforcing behavior, controller-managed node trust, or actual reboot.

## Rejected browser trust bootstrap — replacement required under #210

Server PR [#207](https://github.com/gitarman94/Euryphos/pull/207) added remote Setup binding and token protections, but its temporary self-signed ML-DSA root still required copying/importing a certificate into the workstation browser trust store. That is not an accepted deployment design and is now blocked by [#210](https://github.com/gitarman94/Euryphos/issues/210).

The 256-bit token is retained in the URL fragment, removed from the address bar and stored in tab session storage. Those are useful session protections, but a bearer URL does not authenticate the TLS server. The replacement must use an HTTPS identity already trusted by an ordinary browser for the exact Setup URL host, without installing an Euryphos CA on the workstation. It must preserve TLS 1.3 and the approved hybrid key-establishment profile. No HTTP fallback or certificate-warning bypass is permitted. The infrastructure controller must own the TLS endpoint identity and all node trust distribution; if trusted HTTPS is unavailable, Setup fails closed.

Do not repeat the previous terminal-PEM, workstation trust-store import/removal, or browser restart procedure. CI must be rewritten to assert fresh-browser operation with no trust-store change and to exercise controller-side single-node/multi-node public CA provisioning, certificate reconnect and rollback.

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

1. Complete Server [#210](https://github.com/gitarman94/Euryphos/issues/210): browser-trusted Setup HTTPS without workstation trust changes, plus controller-managed node trust bootstrap/distribution. Publish a new exact-source candidate. Do not use the existing alpha for remote Setup.
2. Only after #210 acceptance, complete Server issue [#22](https://github.com/gitarman94/Euryphos/issues/22): full Debian 13/systemd host, SELinux Enforcing, installation, activation/readiness, recovery and actual reboot.
3. Only after #22, qualify one then five separate Agents under [#53](https://github.com/gitarman94/Euryphos/issues/53).

## Live blockers and boundaries

- Server [PR #202](https://github.com/gitarman94/Euryphos/pull/202) remains open/draft. Its certificate-expiry correction and review dependency must be respected before the dependent registry/KICK work.
- PQC Gate 0 remains open and Gate 1 blocked under [#183](https://github.com/gitarman94/Euryphos/issues/183).
- Agent [PR #97](https://github.com/gitarman94/Euryphos-Agent/pull/97) remains open/draft with the Agent package license disposition unresolved. This does not block the Server-only alpha; it blocks accepting an Agent package for #53/release.
- Single-node topology: Master + local SQLite + one required co-located NATS. Agent WSS terminates directly in NATS on the selected local IPv4/TCP 443; native Master-to-NATS TCP/TLS remains loopback-only.
- Agent remains SSH-free, outbound NATS WSS only, with no inbound management listener or HTTPS management fallback. SSH is controller-to-target infrastructure administration only; the browser workstation is never an SSH endpoint.
- Multi-node component placement, multiple NATS, shared/replicated database, HA and per-target role orchestration remain under [#171](https://github.com/gitarman94/Euryphos/issues/171). The current single-node profile needs no artificial inter-node trust; future multi-node layouts must distribute only the required public trust anchors to participating nodes. This orchestration is not yet implemented.

## Canonical references

- [Server README](../README.md) — current product status and the #210 remote Setup blocker.
- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md) — unfinished work and dependency order.
- [Development Workflow](DEVELOPMENT_WORKFLOW.md) — owner-required delivery process and comment style.
- [Alpha Test Plan](ALPHA_TEST_PLAN.md) and [Installer Operator Runbook](INSTALLER_OPERATOR_RUNBOOK.md) — owner test procedures.
- [Crypto Transport Profile](CRYPTO_TRANSPORT_PROFILE.md) — TLS/PQC/SSH requirements.
- [Server #107](https://github.com/gitarman94/Euryphos/issues/107) — CRL freshness and established-session enforcement.
