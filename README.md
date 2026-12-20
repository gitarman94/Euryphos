# Euryphos

Euryphos is a self-hosted systems-management platform. The Server maintains device inventory, groups, jobs, results and audit records; separately installed Agents report device state and execute authorized work.

**Status:** active development; not production-ready. Server PR #194 source/test head `c51817bc` passed exact-head PR validation [#50503669983](https://github.com/gitarman94/Euryphos/actions/runs/50503669983) and push validation [#50503666371](https://github.com/gitarman94/Euryphos/actions/runs/50503666371), including Go tests/vet/build/package, security/provenance checks, hybrid/composite OpenSSH, supply-chain, distro prerequisites and Debian 13/systemd integration. Paired live-NATS Agent/certificate lifecycle [#50503669858](https://github.com/gitarman94/Euryphos/actions/runs/50503669858) passed with the validated Agent runtime and an exact documentation-only Agent handoff revision. Agent PR #87's current documentation-synchronized head `4e5dbd6a` passed exact-head PR [#50505021828](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50505021828) and push [#50505016676](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50505016676) validation. Hosted Debian 13/systemd first-install/readiness, legacy Agent-state retirement through systemd pre-start, Setup-over-hybrid/composite-SSH and injected SSH-loss/exact-host read-only recovery passed. These are CI/container results, not full-system VM/bare-metal or SELinux-Enforcing reboot qualification. Owner-workstation qualification and independent review remain outstanding. The functional installer remains in [Server PR #192](https://github.com/gitarman94/Euryphos/pull/192).

## Supported reference deployment

The only currently supported Server profile is one Linux host running:
- Euryphos Master and its local embedded SQLite database.
- A mandatory co-located NATS broker.

Remote databases, separated or multiple brokers, multi-node orchestration and HA are not yet supported by Setup.

Administrators use the Master HTTPS Console/API. Agents initiate outbound device-authenticated NATS WSS/TLS connections to the broker on TCP 443. NATS is the required Agent control plane; no Agent HTTPS fallback is permitted. Server PR #194 at source/test head `c51817b` removes the Agent HTTP/PKI listener and device routes while preserving human-facing browser/admin/Setup HTTPS. Paired Agent PR #87 retains its NATS-only source/test baseline `8f0bd4d`; current docs-synchronized Agent head `4e5dbd6` passed exact-head Go/platform/installer/source-guard/supply-chain CI. Server PR/push and paired live-NATS validation on `c51817b` passed; the paired workflow is pinned to exact Agent documentation head `4e5dbd6`; its new exact-head Server/NATS run must pass before the updated pin is considered qualified. The PKI cleanup rejects setuid, setgid and sticky mode bits, with regression tests. Issue [#173](https://github.com/gitarman94/Euryphos/issues/173) remains open for independent review and outstanding host/owner acceptance gates. Agents do not use SSH. SSH is restricted to Setup-to-Server installation and maintenance.

## Implemented foundations

- Go Server and Console/API with administrator accounts, sessions and local SQLite.
- Device records and inventory history; static and rule-based groups.
- Job-backed execution, per-device claim/progress/result records, audit foundations and Force Cancel.
- Device identity, NATS enrollment/presence, scoped messaging, inventory upload, work notifications, progress/results, heartbeats, certificate lifecycle and signed CRL distribution over NATS.
- Workstation Setup foundations for remote installation, target inspection, PKI activation and recovery.
- Linux package, systemd and SELinux deployment adapters.

Implementation maturity varies by subsystem. See the backlog for exact status and unfinished work.

## Priority order

1. **Functional installer — [PR #192](https://github.com/gitarman94/Euryphos/pull/192).** Complete the actual clean-install path for Master + local SQLite + co-located NATS, then prove it on a disposable full-system host.
2. **Host qualification — [#22](https://github.com/gitarman94/Euryphos/issues/22), then Agent enrollment [#53](https://github.com/gitarman94/Euryphos/issues/53).** These follow implementation; they are not reasons to pause installer coding.
3. **PQC Gate 0 — [#183](https://github.com/gitarman94/Euryphos/issues/183).** Open; Gate 1 remains blocked.
4. **NATS-only transport cleanup — [#173](https://github.com/gitarman94/Euryphos/issues/173).**
5. **CRL policy and host qualification — [#107](https://github.com/gitarman94/Euryphos/issues/107).**

The canonical requirements, dependencies and current work queue are in the [Implementation Backlog](docs/IMPLEMENTATION_BACKLOG.md). Exact TLS/SSH requirements and crypto inventory are in the [Cryptographic Transport Profile](docs/CRYPTO_TRANSPORT_PROFILE.md).

## Build and test the Server

From the repository root, using the Go toolchain pinned by go.mod:

\`\`\`bash
go test ./...
go vet ./...
mkdir -p bin
go build -trimpath -o bin/euryphos-server ./cmd/euryphos-server
go build -trimpath -o bin/euryphos-setup ./cmd/euryphos-setup
\`\`\`

Use exact-head CI as the branch validation record. Unit tests, CI and container fixtures do not establish host qualification.

## Installation status

**There is not yet a qualified end-to-end installation procedure.** The low-level shell installer can stage Server and NATS components, but a successful command exit does not prove that NATS and Master mTLS are activated, readiness has passed, or first-administrator setup is correctly gated. Do not use the development installer on production or owner systems.

PR #192 is the active implementation stream. The required sequence is NATS installation/configuration and fingerprint-confirmed activation, Master mTLS activation, readiness verification, then first-administrator creation. The detailed operator procedure remains DRAFT and is not authorized for execution.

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
| [Project Handoff](docs/PROJECT_HANDOFF.md) | Concise current state and continuation instructions |
| [Installer Runbook](docs/INSTALLER_OPERATOR_RUNBOOK.md) | DRAFT workstation and host qualification procedure |
| [Cryptographic Transport Profile](docs/CRYPTO_TRANSPORT_PROFILE.md) | TLS/SSH policy, inventory, exceptions and PQC gates |

