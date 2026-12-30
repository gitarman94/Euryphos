# Euryphos

Euryphos is a self-hosted systems-management platform. The Server maintains device inventory, groups, jobs, results and audit records; separately installed Agents report device state and execute authorized work.

**Status:** active development; not production-ready. Server PR [#209](https://github.com/gitarman94/Euryphos/pull/209) is merged into `main` as `07ec85d07645300012ea868a1ae81b2669b07110`. The published Setup alpha is **blocked for remote owner use** by [#210](https://github.com/gitarman94/Euryphos/issues/210): it still requires a self-signed Setup root to be imported on the browser workstation and assumes target-side SSH User CA pre-provisioning. Do not use it for remote Setup or Debian host qualification. The first acceptance gate is browser-trusted HTTPS with no workstation trust changes plus controller-managed infrastructure-node trust provisioning. Full-system Debian 13 VM/bare-metal installation, SELinux-Enforcing host acceptance, actual reboot and external Agent reachability remain unproven.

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

1. **P0 trust blocker — [#210](https://github.com/gitarman94/Euryphos/issues/210).** Remove browser-workstation CA import and implement browser-trusted Setup HTTPS plus controller-managed node CA trust bootstrap/distribution. The existing published candidate is blocked for remote use.
2. **P0-A alpha — [#22](https://github.com/gitarman94/Euryphos/issues/22), then [#53](https://github.com/gitarman94/Euryphos/issues/53).** After #210 is accepted and a corrected candidate is published, prove Server installation/activation on a disposable full Debian 13 VM. Then qualify DNS/SAN, firewall/routing and one/five separate Agents connecting to that same NATS broker.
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

### Existing Setup candidate — blocked for remote use

The unsigned Linux amd64 Setup bundle is published as a **public GitHub prerelease**:

- [Direct public download — `euryphos-setup-test-candidate.zip`](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate.zip) (no GitHub account required).
- [Prerelease page](https://github.com/gitarman94/Euryphos/releases/tag/setup-alpha-07ec85d07645).
- [SHA-256 manifest](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate-SHA256SUMS.txt).
- Exact binary source pin: `07ec85d07645300012ea868a1ae81b2669b07110`; `BUILD-INFO.txt` records the same Go VCS revision and a clean source tree.
- Public release ZIP SHA-256: `3a44279eb04a18a040f1079b81a7b5d01db6ec6ecd2bee4c8e52acb321c983f2`; size 25,266,866 bytes.
- Linux amd64 executable SHA-256: `a8f45b714d413071aab062ad5448856dfc3f0d9da76f27db647da47e9b9020c8`.

**Do not use this release for remote Setup.** Its browser flow exports a self-signed ML-DSA root and requires the operator to import it into the workstation trust store. That violates the approved boundary and is tracked by [#210](https://github.com/gitarman94/Euryphos/issues/210). The target also must already trust the SSH User CA, so controller-managed trust bootstrap is incomplete.

The exact-source [Go validation run #52839179621](https://github.com/gitarman94/Euryphos/actions/runs/52839179621) passed all 41 steps and [NATS/Agent lifecycle run #52839179574](https://github.com/gitarman94/Euryphos/actions/runs/52839179574) passed. Those results remain historical evidence for the code as built, including the now-rejected workstation-root workflow; they are not acceptance of #210. This is an unsigned disposable alpha, not a production release. Hosted Debian 13 tests used systemd containers and do not qualify a full-system VM/bare-metal host or SELinux-Enforcing behavior.

Verify the public release ZIP digest before extraction:

```bash
printf '%s  %s\n' '3a44279eb04a18a040f1079b81a7b5d01db6ec6ecd2bee4c8e52acb321c983f2' euryphos-setup-test-candidate.zip | sha256sum --check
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

The published candidate runs Setup on the infrastructure controller and keeps its SSH private key there, but its browser TLS workflow is rejected: it generates a temporary self-signed root and asks the operator to install it on the workstation. Its target also must already trust the SSH User CA. Do not use this candidate remotely. The corrected design must keep the workstation browser-only, retain the unique URL/session token, provide browser-trusted HTTPS without workstation trust changes, and provision public node trust from the controller. See [#210](https://github.com/gitarman94/Euryphos/issues/210).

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

**STOP: the published candidate cannot be used for this remote workflow.** Its temporary self-signed Setup root must not be copied to, imported on, or trusted by the browser workstation. The unique URL token authorizes the session but does not authenticate the TLS server. Do not use HTTP or bypass certificate warnings. Remote Setup is blocked until [#210](https://github.com/gitarman94/Euryphos/issues/210) provides browser-trusted HTTPS for the exact URL host and controller-managed node trust bootstrap.

The corrected workflow must leave the browser workstation without Euryphos CA certificates, PEM files, SSH keys or trust-store changes. The infrastructure controller owns TLS endpoint identity, SSH sessions and infrastructure trust provisioning. For a single host, install only the trust needed by its local services. If multiple infrastructure nodes are selected in a future supported topology, Setup installs the appropriate public trust anchors on every node that must authenticate peer services; each node retains its own private keys.

4. Run the target preflight and resolve any issue before proceeding. Select **Basic · single-node Master + SQLite + required NATS**. Enter the explicit Master HTTPS management IPv4 and port; do not use a wildcard bind.
5. Review the generated plan, including target identity, pinned source, installer digest, network bindings and actions. Approve only the plan you verified.
6. Let Setup transfer and run the pinned installer over the verified SSH connection. This base installation is not yet Ready.
7. Complete the required NATS configuration and activation by confirming its exact certificate fingerprint. Then activate the Master NATS mTLS client using the displayed certificate fingerprints. Wait for Setup to verify Master/NATS readiness before creating the first administrator.
8. Verify the resulting listener layout: Agent-facing NATS WSS on the selected ingress IPv4 TCP 443, Master HTTPS on its configured management address/port, and native Master-to-NATS TLS on loopback TCP 4222 only.

If Setup reports an interrupted or uncertain operation, do not rerun the installation or approve a replacement plan. Restart the same Setup application on the infrastructure controller as the same controller OS user and use **Recent Setup operations → Inspect first-install outcome** against the original host, account and verified SSH fingerprint. Stop if the result is partial or uncertain; preserve the host and journals for inspection.

The full procedure, exact trust lifecycle, target preflight, operation recovery and required host evidence are in the [P0-A Alpha Test Plan](docs/ALPHA_TEST_PLAN.md) and [Installer Operator Runbook](docs/INSTALLER_OPERATOR_RUNBOOK.md).

### What is and is not qualified

The current candidate is blocked for remote owner use under [#210](https://github.com/gitarman94/Euryphos/issues/210). Its [exact-source Go validation #52839179621](https://github.com/gitarman94/Euryphos/actions/runs/52839179621) passed all 41 validation steps. The paired [NATS/Agent lifecycle run #52839179574](https://github.com/gitarman94/Euryphos/actions/runs/52839179574) also passed. CI covered Go tests/vet, package/release contracts, supply chain, headless Chrome ML-DSA workstation-root import/removal, hybrid/composite OpenSSH, and Debian 13/systemd container first-install, actual Setup-over-SSH and injected SSH-loss/read-only recovery. The browser trust test exercises the rejected design and must be replaced. This does not qualify the required browser-only/no-workstation-trust workflow or a full-system VM.

Those are hosted CI/container results. **No full-system Debian 13 VM or bare-metal installation, controller-managed node trust bootstrap, SELinux-Enforcing host acceptance or actual reboot/recovery is claimed.** Server host qualification remains open under [issue #22](https://github.com/gitarman94/Euryphos/issues/22). Separate-host Agent enrollment and external WSS reachability remain blocked until that Server gate passes; see [issue #53](https://github.com/gitarman94/Euryphos/issues/53). This procedure is for a disposable alpha only and is not production approval.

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

