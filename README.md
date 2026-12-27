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

### Current Setup candidate

The current unsigned Linux amd64 Setup bundle is published as a public GitHub Actions artifact:

- [Direct anonymous download — `euryphos-setup-test-candidate.zip`](https://nightly.link/gitarman94/Euryphos/suites/141010245099/artifacts/17993746966) (no GitHub account required)
- [Exact-source validation run #52153005198](https://github.com/gitarman94/Euryphos/actions/runs/52153005198) — passed.
- Setup source pin: `ee974d57363b49e8ceb43a1b1e42d86c74d84d16`; PR #207 was merged to `main` as `2d99e1c1e5ea855d078ac6c673cbc2bf03acfd09` with an identical Git tree.
- Artifact ID: `17993746966`; 25,637,360 bytes; expires 2027-03-27.
- ZIP SHA-256: `62fb3356d126ae64f193fe2c15cce69155f6f74214355725b40ddfd9ef00b4a7`.
- Linux amd64 executable SHA-256: `d0fc33d5fa2ad349b3ba424c3627b63ce8ed838f7eff2e636b46ec4610da88e6`.

The exact-source run passed Go tests/vet, supply-chain checks, Setup's headless Chrome trust lifecycle for both loopback and remote IPv4 access, Linux/macOS/Windows Setup builds, hybrid/composite OpenSSH interoperability, and Debian 13/systemd container install, Setup-over-SSH and SSH-loss recovery. This is an unsigned disposable alpha candidate, not a tagged release or production-approved build. The host integration is a container test, not full-system VM qualification.

After downloading the ZIP, verify its archive digest before extraction. Then, in the extracted directory:

```bash
printf '%s  %s\n' \
  '62fb3356d126ae64f193fe2c15cce69155f6f74214355725b40ddfd9ef00b4a7' \
  euryphos-setup-test-candidate.zip | sha256sum --check

unzip -q euryphos-setup-test-candidate.zip
cat BUILD-INFO.txt
grep -Fq 'ee974d57363b49e8ceb43a1b1e42d86c74d84d16' BUILD-INFO.txt
sha256sum --check SHA256SUMS
file euryphos-setup-linux-amd64
chmod u+x euryphos-setup-linux-amd64
./euryphos-setup-linux-amd64 -h
```

The bundle archive is the checksum target in the first command; use the actual downloaded ZIP filename if your browser saved it under a different name. The internal `SHA256SUMS` verifies the executables. Stop if any digest or source pin does not match. The candidate is unsigned and is not a tagged release.

### Prepare the Debian 13 target

The initial target is one full Debian 13 systemd host containing Master, its local SQLite database, and one mandatory co-located NATS broker. A full-system VM or bare-metal host is required for qualification; a container or LXC is not a substitute.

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

For a disposable Debian 13 VM test, first install the download prerequisites as root with `apt-get update && apt-get install -y curl unzip ca-certificates openssl`. Then run the following public download and launch command without checksum verification:

```bash
curl -fL "https://nightly.link/gitarman94/Euryphos/suites/141010245099/artifacts/17993746966" -o euryphos-setup.zip && unzip -o euryphos-setup.zip && chmod +x euryphos-setup-linux-amd64 && ./euryphos-setup-linux-amd64 --remote
```

This is a convenience path for testing, not the recommended supply-chain verification procedure. Run Setup as the workstation account that will own the Setup journal and SSH credentials.

### Run Setup and install the single-node profile

Run Setup as the normal administrator workstation user, **not with sudo**:

```bash
./euryphos-setup-linux-amd64
```

For a remote VM with exactly one active IPv4 address, `--remote` selects it automatically. When multiple addresses exist, Setup displays a numbered list and requires a selection before it starts. For a non-interactive start, use `--ipv4 VM_IP` instead.

Keep the terminal open. Setup prints a temporary certificate-helper URL, the public root certificate as a copyable PEM block, its DER SHA-256 fingerprint, and the authenticated HTTPS Setup URL. No SSH connection or VM-to-workstation file transfer is needed to establish browser trust or review the Setup page.

When Setup runs on a VM or remote Linux workstation and the browser is on another computer, explicitly enable remote browser access:

```bash
./euryphos-setup-linux-amd64 --remote
```

Setup uses the only active non-loopback IPv4 address automatically. If more than one is available, it lists the interfaces and asks you to choose by number before starting the listener. It binds only the selected address. To select an address directly without relying on interactive terminal input/output, use `--ipv4`:

```bash
./euryphos-setup-linux-amd64 --ipv4 192.168.1.50
```

The `--ipv4` switch implies remote mode and chooses an available TCP port. It accepts only a numeric IPv4 address assigned to an active interface on this VM. Do not combine it with `--listen`. The equivalent explicit remote form is `--remote --listen 192.168.1.50:0`. Replace the example address with the VM's actual IPv4 address. Wildcard binds are rejected.

The temporary root PEM stays on the machine running Setup. The terminal prints the public certificate block so you can copy/paste it; no SCP, SSH, shared folder or VM file copy is needed for browser trust.

1. Open the printed **HTTP certificate helper** URL on the browser workstation. Copy only the complete `BEGIN CERTIFICATE` … `END CERTIFICATE` block from the VM terminal, paste it into the helper and download the PEM locally. The helper is not an authenticated Setup session; it has no token or Setup API access. The certificate is handled locally by the browser and is not uploaded to the VM.
2. On the browser workstation, calculate the downloaded certificate's DER SHA-256 fingerprint with a trusted local tool. It must exactly match the fingerprint printed in the VM terminal. Only then import it as a CA for TLS server authentication. Never bypass a browser certificate warning or trust a certificate with a different fingerprint.
3. Open the complete HTTPS Setup URL from the VM terminal, including its `#access=` token. Restrict both the helper and HTTPS TCP ports in the VM/network firewall to the administrator workstation. Follow the browser-specific trust and cleanup instructions in [Installer Operator Runbook §4](docs/INSTALLER_OPERATOR_RUNBOOK.md#4-build-and-start-setup-on-the-workstation), then remove the temporary root from the browser trust store after Setup exits.
4. To test only browser access and the Setup interface, stop at the first Connect screen. **No SSH connection is made until you click “Connect over SSH and inspect server.”** Installing or managing the Debian target does require SSH in the current implementation. Independently verify the target SSH host-key fingerprint through its console or another trusted channel before accepting it.
4. Run the target preflight and resolve any issue before proceeding. Select **Basic · single-node Master + SQLite + required NATS**. Enter the explicit Master HTTPS management IPv4 and port; do not use a wildcard bind.
5. Review the generated plan, including target identity, pinned source, installer digest, network bindings and actions. Approve only the plan you verified.
6. Let Setup transfer and run the pinned installer over the verified SSH connection. This base installation is not yet Ready.
7. Complete the required NATS configuration and activation by confirming its exact certificate fingerprint. Then activate the Master NATS mTLS client using the displayed certificate fingerprints. Wait for Setup to verify Master/NATS readiness before creating the first administrator.
8. Verify the resulting listener layout: Agent-facing NATS WSS on the selected ingress IPv4 TCP 443, Master HTTPS on its configured management address/port, and native Master-to-NATS TLS on loopback TCP 4222 only.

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

