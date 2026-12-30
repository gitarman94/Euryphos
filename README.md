# Euryphos

Euryphos is a self-hosted systems-management platform. The Server maintains device inventory, groups, jobs, results and audit records; separately installed Agents report device state and execute authorized work.

**Status:** active development; not production-ready. Server PR [#209](https://github.com/gitarman94/Euryphos/pull/209) is merged into `main` as `07ec85d07645300012ea868a1ae81b2669b07110`. The replacement controller-hosted Setup alpha is publicly published and source-pinned to that commit. Hosted CI validates browser trust, certificate-only controller-to-target SSH, Debian 13 first install, Setup deployment and SSH-loss recovery. Full-system Debian 13 VM/bare-metal installation, owner-workstation trust/restart, SELinux-Enforcing host acceptance, actual reboot and external Agent reachability remain unproven.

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
- Infrastructure-hosted Setup controller for remote installation, target inspection, PKI activation and recovery; the administrator workstation uses only its browser UI.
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

The unsigned Linux amd64 Setup bundle is published as a **public GitHub prerelease**:

- [Direct public download — `euryphos-setup-test-candidate.zip`](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate.zip) (no GitHub account required).
- [Prerelease page](https://github.com/gitarman94/Euryphos/releases/tag/setup-alpha-07ec85d07645).
- [SHA-256 manifest](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate-SHA256SUMS.txt).
- Exact binary source pin: `07ec85d07645300012ea868a1ae81b2669b07110`; `BUILD-INFO.txt` records the same Go VCS revision and a clean source tree.
- Public release ZIP SHA-256: `3a44279eb04a18a040f1079b81a7b5d01db6ec6ecd2bee4c8e52acb321c983f2`; size 25,266,866 bytes.
- Linux amd64 executable SHA-256: `a8f45b714d413071aab062ad5448856dfc3f0d9da76f27db647da47e9b9020c8`.

The exact-source [Go validation run #52839179621](https://github.com/gitarman94/Euryphos/actions/runs/52839179621) passed all 41 validation steps. The paired [NATS/Agent lifecycle run #52839179574](https://github.com/gitarman94/Euryphos/actions/runs/52839179574) also passed. Validation covered Go tests/vet, package/release contracts, supply-chain checks, headless Chrome ML-DSA trust for loopback and remote Setup, cross-platform Setup builds, hybrid/composite OpenSSH interoperability, all seven installer-lock images, and Debian 13/systemd container first-install/readiness, actual Setup-over-SSH and injected SSH-loss/read-only recovery.

This is an unsigned disposable alpha prerelease, not a production release. Hosted Debian 13 tests use disposable systemd containers; they do not qualify a full-system VM/bare-metal host or SELinux-Enforcing host behavior. Owner-workstation trust/restart and actual reboot/recovery remain outstanding.

Verify the public release ZIP digest before extraction:

```bash
printf '%s  %s\\n' '3a44279eb04a18a040f1079b81a7b5d01db6ec6ecd2bee4c8e52acb321c983f2' euryphos-setup-test-candidate.zip | sha256sum --check
unzip -q euryphos-setup-test-candidate.zip
cat BUILD-INFO.txt
grep -Fq '07ec85d07645300012ea868a1ae81b2669b07110' BUILD-INFO.txt
sha256sum --check SHA256SUMS
file euryphos-setup-linux-amd64
chmod u+x euryphos-setup-linux-amd64
./euryphos-setup-linux-amd64 -h
```

The public release ZIP checksum and the executable checksum inside `SHA256SUMS` are separate checks. Stop if any digest or source pin does not match.

### Prepare the Debian 13 target

The initial target is one full Debian 13 systemd host containing Master, its local SQLite database, and one mandatory co-located NATS broker. A full-system VM or bare-metal host is required for qualification; a container or LXC is not a substitute.

Before connecting, prepare:

- A clean disposable target with a snapshot and console recovery.
- SELinux Enforcing for the primary host qualification. Do not switch to permissive mode.
- OpenSSH 10.6 or later on the Setup controller and target, configured for the required hybrid `mlkem768x25519-sha256` key exchange and `ssh-mldsa44-ed25519` composite host/user signatures. Debian 13's standard OpenSSH package may be too old; use the documented Debian backports procedure in the [Installer Operator Runbook](docs/INSTALLER_OPERATOR_RUNBOOK.md#3-ssh-prerequisites--target-server-only).
- A target administrator account with root access or working non-interactive `sudo -n`.
- Target outbound HTTPS access to Debian package mirrors, GitHub, `proxy.golang.org` and `sum.golang.org`.
- SSH reachability from the Setup infrastructure controller.
- One IPv4 address assigned to the target for NATS Agent-facing WSS on TCP 443, and an A record for the NATS DNS name resolving to that address.
- Firewall access to TCP 443 only from intended Agent networks. Keep native NATS TCP 4222 loopback-only; do not expose it publicly.

For a one-NIC/one-IPv4 deployment, bind NATS WSS to `SERVER_IP:443` and Master HTTPS to the same IP on a different port, such as `8443`. Both services cannot bind the same IP and port. A second local IPv4 is only needed when both services must use port 443.

### Current candidate status

The current published candidate includes the infrastructure-controller SSH correction. Setup runs on the infrastructure controller; the administrator workstation uses only the authenticated browser UI. Setup creates an ephemeral composite ML-DSA-44/Ed25519 SSH client keypair in controller process memory, displays only its public key, and requires a short-lived composite SSH user certificate. The target must already trust the User CA through `TrustedUserCAKeys`; first-use host identity is approved by out-of-band fingerprint. Password SSH authentication is disabled in this alpha. The separate browser TLS trust bootstrap still uses workstation-local public-PEM copy/paste.

### Quick launch for disposable testing

For the disposable Debian 13 VM test, install download prerequisites as root with `apt-get update && apt-get install -y curl unzip ca-certificates openssl`. Download and verify the public GitHub Release asset:

```bash
curl -fL "https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate.zip" -o euryphos-setup-test-candidate.zip
printf '%s  %s\n' '3a44279eb04a18a040f1079b81a7b5d01db6ec6ecd2bee4c8e52acb321c983f2' euryphos-setup-test-candidate.zip | sha256sum --check
unzip -q euryphos-setup-test-candidate.zip
grep -Fq '07ec85d07645300012ea868a1ae81b2669b07110' BUILD-INFO.txt
sha256sum --check SHA256SUMS
chmod u+x euryphos-setup-linux-amd64
./euryphos-setup-linux-amd64 --remote
```

Run Setup on the infrastructure controller as its dedicated, unprivileged OS account. Keep the terminal open. Restrict the selected TCP port in the VM/network firewall to the browser workstation's source IP.

### Run Setup and install the single-node profile

Run Setup on the infrastructure controller as its normal dedicated user, **not with sudo**:

```bash
./euryphos-setup-linux-amd64
```

For a remote VM with exactly one active IPv4 address, `--remote` selects it automatically. When multiple addresses exist, Setup displays a numbered list and requires a selection before it starts. For a non-interactive start, use `--ipv4 VM_IP` instead.

Keep the terminal open. By default, Setup binds only to IPv4 loopback and prints the HTTPS URL, temporary root CA fingerprint and local PEM path. In remote mode it also prints the public PEM block for workstation copy/paste.

When Setup runs on an infrastructure VM and the administrator's browser is on another computer, explicitly enable remote browser access:

```bash
./euryphos-setup-linux-amd64 --remote
```

Setup uses the only active non-loopback IPv4 address automatically. If more than one is available, it lists the interfaces and asks you to choose by number before starting the listener. It binds only the selected address. To select an address directly without relying on interactive terminal input/output, use `--ipv4`:

```bash
./euryphos-setup-linux-amd64 --ipv4 192.168.1.50
```

The `--ipv4` switch implies remote mode and chooses an available TCP port. It accepts only a numeric IPv4 address assigned to an active interface on this VM. Do not combine it with `--listen`. The equivalent explicit remote form is `--remote --listen 192.168.1.50:0`. Replace the example address with the VM's actual IPv4 address. Wildcard binds are rejected.

In remote mode, Setup prints the temporary public root CA PEM block in the VM terminal. Copy the text into a local PEM file on the browser workstation; this trust bootstrap does not require SSH, scp or remote file transfer. Compare its DER SHA-256 fingerprint with the terminal value, then import only that root CA for TLS server authentication. Never bypass a browser certificate warning. Restrict the selected TCP port in the VM/network firewall to the administrator workstation's source IP. After Setup exits, remove the trust entry and delete the local pasted PEM file; Setup removes its VM-side temporary PEM.

1. Open the printed URL in a supported workstation browser. Verify the root CA fingerprint exactly as printed before importing that temporary public root for TLS server authentication. Never bypass a browser certificate warning or trust a certificate with a different fingerprint.
2. Follow the browser-specific trust and cleanup instructions in [Installer Operator Runbook §4](docs/INSTALLER_OPERATOR_RUNBOOK.md#4-build-and-start-setup-on-the-infrastructure-controller). Remove the temporary root from the browser trust store after Setup exits.
3. In Setup, enter the Debian target address, SSH port and administrator account. Copy the ephemeral controller public key displayed by Setup to the offline SSH User CA, obtain a short-lived signed certificate for the selected account, then paste only the certificate and User CA public key into the browser UI. The private key is generated and retained in Setup's infrastructure-controller process memory; it never enters the browser or disk. The target sshd must already trust that User CA. Independently verify the target SSH host-key fingerprint through its console or another trusted channel before accepting it.
4. Run the target preflight and resolve any issue before proceeding. Select **Basic · single-node Master + SQLite + required NATS**. Enter the explicit Master HTTPS management IPv4 and port; do not use a wildcard bind.
5. Review the generated plan, including target identity, pinned source, installer digest, network bindings and actions. Approve only the plan you verified.
6. Let Setup transfer and run the pinned installer over the verified SSH connection. This base installation is not yet Ready.
7. Complete the required NATS configuration and activation by confirming its exact certificate fingerprint. Then activate the Master NATS mTLS client using the displayed certificate fingerprints. Wait for Setup to verify Master/NATS readiness before creating the first administrator.
8. Verify the resulting listener layout: Agent-facing NATS WSS on the selected ingress IPv4 TCP 443, Master HTTPS on its configured management address/port, and native Master-to-NATS TLS on loopback TCP 4222 only.

If Setup reports an interrupted or uncertain operation, do not rerun the installation or approve a replacement plan. Restart the same Setup application on the infrastructure controller as the same controller OS user and use **Recent Setup operations → Inspect first-install outcome** against the original host, account and verified SSH fingerprint. Stop if the result is partial or uncertain; preserve the host and journals for inspection.

The full procedure, exact trust lifecycle, target preflight, operation recovery and required host evidence are in the [P0-A Alpha Test Plan](docs/ALPHA_TEST_PLAN.md) and [Installer Operator Runbook](docs/INSTALLER_OPERATOR_RUNBOOK.md).

### What is and is not qualified

The current candidate's [exact-source Go validation #52839179621](https://github.com/gitarman94/Euryphos/actions/runs/52839179621) passed all 41 validation steps. The paired [NATS/Agent lifecycle run #52839179574](https://github.com/gitarman94/Euryphos/actions/runs/52839179574) also passed. CI covered Go tests/vet, package/release contracts, supply chain, headless Chrome ML-DSA trust, hybrid/composite OpenSSH, and Debian 13/systemd container first-install, actual Setup-over-SSH and injected SSH-loss/read-only recovery. This does not replace owner-workstation or full-system VM qualification.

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

