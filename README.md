# Euryphos

Euryphos is a self-hosted systems-management platform. The Server maintains device inventory, groups, jobs, results and audit records; separately installed Agents report device state and execute authorized work.

**Status:** active development; not production-ready. PR #192 has a hosted-CI-qualified P0-A alpha candidate. Full-system Debian 13/systemd VM or bare-metal installation, owner-workstation trust/restart qualification and real external Agent reachability remain unproven; the next step is controlled alpha testing on a disposable target.

## Supported reference deployment

The only currently supported Server profile is one Linux host running:
- Euryphos Master and its local embedded SQLite database.
- A mandatory co-located NATS broker.

Remote databases, separated or multiple brokers, multi-node orchestration and HA are not yet supported by Setup.

Administrators use the Master HTTPS Console/API. The Agent control plane is outbound device-authenticated NATS WSS/TLS on TCP 443. The active installer branch in [PR #192](https://github.com/gitarman94/Euryphos/pull/192) configures direct NATS WSS on a selected local ingress IPv4 while keeping native Master-to-NATS TLS on loopback. One Server hosts Master, SQLite and one NATS broker; multiple Agents connect to that broker, with no separate NATS host or cluster required for the single-node profile. One NIC/IP is sufficient when NATS WSS uses 443 and Master HTTPS uses another port (for example 8443). External DNS/firewall/routing and separate-host Agent installer/enrollment qualification remain open under [#22](https://github.com/gitarman94/Euryphos/issues/22) and [#53](https://github.com/gitarman94/Euryphos/issues/53). The broader multi-node/HA deployment profile remains under [#171](https://github.com/gitarman94/Euryphos/issues/171). Remaining legacy HTTP/configuration compatibility is tracked by [#173](https://github.com/gitarman94/Euryphos/issues/173); Agent HTTPS is not an approved fallback. Agents do not use SSH. SSH is restricted to Setup-to-Server installation and maintenance.

## Implemented foundations

- Go Server and Console/API with administrator accounts, sessions and local SQLite.
- Device records and inventory history; static and rule-based groups.
- Job-backed execution, per-device claim/progress/result records, audit foundations and Force Cancel.
- Device identity, NATS enrollment/presence, scoped messaging, inventory upload, work notifications, progress/results, heartbeats, certificate lifecycle and signed CRL distribution over NATS.
- Workstation Setup foundations for remote installation, target inspection, PKI activation and recovery.
- Linux package, systemd and SELinux deployment adapters.

Implementation maturity varies by subsystem. See the backlog for exact status and unfinished work.

## Priority order

1. **P0-A alpha — [PR #192](https://github.com/gitarman94/Euryphos/pull/192).** Run the controlled server-only alpha on one disposable full Debian 13 systemd VM or bare-metal host with Master + local SQLite + mandatory co-located NATS. Source implementation and hosted CI are complete enough to begin; host acceptance is pending.
2. **Small-fleet qualification — [#22](https://github.com/gitarman94/Euryphos/issues/22), then [#53](https://github.com/gitarman94/Euryphos/issues/53).** Prove Server installation/activation first. Then qualify DNS/SAN, firewall/routing and one/five separate Agents connecting to that same NATS broker. No separate broker host is required for this profile.
3. **PQC Gate 0 — [#183](https://github.com/gitarman94/Euryphos/issues/183).** Open; Gate 1 remains blocked.
4. **NATS-only transport cleanup — [#173](https://github.com/gitarman94/Euryphos/issues/173).**
5. **CRL policy and host qualification — [#107](https://github.com/gitarman94/Euryphos/issues/107).**

The canonical requirements, dependencies and current work queue are in the [Implementation Backlog](docs/IMPLEMENTATION_BACKLOG.md). Exact TLS/SSH requirements and crypto inventory are in the [Cryptographic Transport Profile](docs/CRYPTO_TRANSPORT_PROFILE.md).

## Build and test the Server

From the repository root, using the Go toolchain pinned by go.mod:

```bash
go test ./...
go vet ./...
mkdir -p bin
go build -trimpath -o bin/euryphos-server ./cmd/euryphos-server
go build -trimpath -o bin/euryphos-setup ./cmd/euryphos-setup
```

Use exact-head CI as the branch validation record. Unit tests, CI and container fixtures do not establish host qualification.

## Install the Server alpha on Debian 13

**This is a controlled development/alpha installation, not a production release.** Use only a disposable full Debian 13 VM or bare-metal test machine with a recoverable snapshot and console access. Do not use production or a machine with an existing/partial Euryphos installation.

### Previous Setup candidate — superseded

The previous artifact `17993746966` does not include the terminal-copy certificate helper. It is retained only in the [candidate archive](docs/SETUP_TEST_CANDIDATE_ARCHIVE.md); do not download or run it for the current no-SSH browser test. Server PR [#208](https://github.com/gitarman94/Euryphos/pull/208) adds the replacement workflow. Its exact-source validation and new artifact publication are still pending.

### Prepare the Debian 13 target — only for later installation

The following target prerequisites apply only when you proceed beyond the browser-only UI check and choose to install the Server. They are not required to establish browser trust or review Setup. The initial install target is one full Debian 13 systemd host containing Master, its local SQLite database, and one mandatory co-located NATS broker. A full-system VM or bare-metal host is required for qualification; a container or LXC is not a substitute.

Before connecting, prepare:

- A clean disposable target with a snapshot and console recovery.
- SELinux Enforcing for the primary host qualification. Do not switch to permissive mode.
- OpenSSH 10.6 or later on the workstation and target, configured for the required hybrid `mlkem768x25519-sha256` key exchange and `ssh-mldsa44-ed25519` composite host/user signatures. Debian 13's standard OpenSSH package may be too old; use the documented Debian backports procedure in the [Installer Operator Runbook](docs/INSTALLER_OPERATOR_RUNBOOK.md#3-ssh-prerequisites--target-server-only).
- A target administrator account with root access or working non-interactive `sudo -n`.
- Target outbound HTTPS access to Debian package mirrors, GitHub, `proxy.golang.org` and `sum.golang.org`.
- SSH reachability from the Setup workstation.
- One IPv4 address assigned to the target for NATS Agent-facing WSS on TCP 443, and an A record for the NATS DNS name resolving to that address.
- Firewall access to TCP 443 only from intended Agent networks. Keep native NATS TCP 4222 loopback-only; do not expose it publicly.

For a one-NIC/one-IPv4 deployment, bind NATS WSS to `SERVER_IP:443` and Master HTTPS to the same IP on a different port, such as `8443`. Both services cannot bind the same IP and port. A second local IPv4 is only needed when both services must use port 443.

### Quick launch for disposable testing

A replacement Setup artifact with the terminal-copy trust helper is not published yet. **Do not use the previous artifact above for this test.** PR [#208](https://github.com/gitarman94/Euryphos/pull/208) is undergoing exact-source validation. The new artifact link and concise launch command will be recorded here after all checks pass.

### Start Setup and establish browser trust

Run Setup as the normal administrator workstation user, **not with sudo**:

```bash
./euryphos-setup-linux-amd64 --remote
```

For a remote VM with exactly one active IPv4 address, Setup selects it automatically. When multiple addresses exist, it prints a numbered interface list and waits for a selection before starting. To select a specific local IPv4 without a prompt, use `--ipv4 VM_IP`.

Keep the terminal open. Setup prints two browser addresses, the public root certificate as a copyable PEM block, and the root's DER SHA-256 fingerprint. No SSH connection or VM-to-workstation file transfer is needed for browser trust.

1. Open the printed **HTTP certificate helper** URL on the browser workstation.
2. Copy only the complete `BEGIN CERTIFICATE` … `END CERTIFICATE` block from the VM terminal. Paste it into the helper and download the PEM locally. The helper has no Setup token or API access; the pasted certificate stays in the browser and is not uploaded to the VM.
3. Verify the downloaded certificate's DER SHA-256 fingerprint on the browser workstation. It must exactly match the fingerprint printed in the VM terminal. Only then import it as a CA for TLS server authentication. Never bypass a certificate warning or trust a different fingerprint.
4. After importing the verified root, open the complete HTTPS Setup URL printed in the VM terminal, including the `#access=` token. That fragment carries a temporary 256-bit bearer credential: the browser transfers it to tab-scoped session storage, removes it from the address bar, and sends it only in the Setup authentication header. The fragment is not sent in the HTTP request or Referer. Treat the complete URL as a password; do not share it or include it in screenshots, tickets or logs. Stop the Setup process to invalidate the session; closing the browser tab alone does not revoke it. Restrict both temporary TCP ports in the VM/network firewall to the administrator workstation. Follow [Installer Operator Runbook §4](docs/INSTALLER_OPERATOR_RUNBOOK.md#4-build-and-start-setup-on-the-workstation) for browser trust and cleanup.

### Browser-only UI test (no SSH)

Stop at the **Setup browser session** page. Leave **Connect to a target for installation or management (SSH required)** collapsed. Opening or reviewing Setup does not open SSH and does not contact or change the target. Remove the temporary CA trust after Setup exits.

### Optional: install the target (SSH required)

Only continue when you are ready to provision the Debian target. The current installer uses the verified hybrid/composite SSH channel; this step will not work on a network that blocks the configured SSH connection.

1. Enter the target address and administrator account. Independently verify the target SSH host-key fingerprint through its console or another trusted channel before accepting it.
2. Run the target preflight and resolve any issue before proceeding. Select **Basic · single-node Master + SQLite + required NATS**. Enter the explicit Master HTTPS management IPv4 and port; do not use a wildcard bind.
3. Review the generated plan, including target identity, pinned source, installer digest, network bindings and actions. Approve only the plan you verified.
4. Let Setup transfer and run the pinned installer over the verified SSH connection. This base installation is not yet Ready.
5. Complete the required NATS configuration and activation by confirming its exact certificate fingerprint. Then activate the Master NATS mTLS client using the displayed certificate fingerprints. Wait for Setup to verify Master/NATS readiness before creating the first administrator.
6. Verify the resulting listener layout: Agent-facing NATS WSS on the selected ingress IPv4 TCP 443, Master HTTPS on its configured management address/port, and native Master-to-NATS TLS on loopback TCP 4222 only.

If Setup reports an interrupted or uncertain operation, do not rerun the installation or approve a replacement plan. Restart the same Setup application as the same workstation user and use **Recent Setup operations → Inspect first-install outcome** against the original host, account and verified SSH fingerprint. Stop if the result is partial or uncertain; preserve the host and journals for inspection.

The full procedure, exact trust lifecycle, target preflight, operation recovery and required host evidence are in the [P0-A Alpha Test Plan](docs/ALPHA_TEST_PLAN.md) and [Installer Operator Runbook](docs/INSTALLER_OPERATOR_RUNBOOK.md).

### What is and is not qualified

The remote-enabled candidate's [exact-source CI run #52153005198](https://github.com/gitarman94/Euryphos/actions/runs/52153005198) passed Go tests/vet, supply-chain checks, headless Chrome trust tests for loopback and remote IPv4 Setup, cross-platform Setup builds, Debian 13/systemd container first-install, Setup-over-SSH and injected SSH-loss/read-only recovery. The remote browser test verifies the selected IPv4 certificate SAN and token-authenticated same-origin access. The CI test does not replace the separate-workstation user retest or full-system VM qualification.

Those are hosted CI/container results. **No full-system Debian 13 VM or bare-metal installation, owner-workstation trust/restart test, SELinux-Enforcing host acceptance or actual reboot/recovery is claimed.** Server host qualification remains open under [issue #22](https://github.com/gitarman94/Euryphos/issues/22). Separate-host Agent enrollment and external WSS reachability remain blocked until that Server gate passes; see [issue #53](https://github.com/gitarman94/Euryphos/issues/53). This procedure is for a disposable alpha only and is not production approval.

## Agent

The Agent is maintained separately: [Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent). Agent implementation must preserve the NATS-only target transport and the rule that Agents never use SSH.

## Security requirements

TLS 1.3 with the approved standardized hybrid PQC key-establishment group is required on every Euryphos TLS leg, including private-network links. No classical-only fallback or downgrade is permitted. Setup SSH requires hybrid ML-KEM/X25519 key exchange and the approved ML-DSA/Ed25519 composite host and user signatures. See the Cryptographic Transport Profile for exact algorithms, inventories, open exceptions and Gate 0 criteria.

Certificate Recovery Safe Mode is an owner-approved requirement, not a completed feature. Its implementation is tracked in the backlog and [#182](https://github.com/gitarman94/Euryphos/issues/182).

Do not claim FIPS 140-3 validation, NIST 800-53 authorization, FedRAMP authorization or CNSA 2.0 compliance without deployment-specific evidence.

## License

Personal use is governed by the Euryphos Personal Use License (EPUL) 1.0. Corporate, business and other organizational use requires a separate written commercial license. This is source-available, not an OSI-approved open-source license. See [LICENSE](LICENSE).

## Project documents

| Document | Purpose |
|---|---|
| [Implementation Backlog](docs/IMPLEMENTATION_BACKLOG.md) | Canonical requirements, priorities, dependencies and open work |
| [Alpha Test Plan](docs/ALPHA_TEST_PLAN.md) | Controlled P0-A single-node installer alpha procedure and scope |
| [Project Handoff](docs/PROJECT_HANDOFF.md) | Concise current state and continuation instructions |
| [Installer Runbook](docs/INSTALLER_OPERATOR_RUNBOOK.md) | DRAFT workstation and host qualification procedure |
| [Cryptographic Transport Profile](docs/CRYPTO_TRANSPORT_PROFILE.md) | TLS/SSH policy, inventory, exceptions and PQC gates |

