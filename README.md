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

\`\`\`bash
go test ./...
go vet ./...
mkdir -p bin
go build -trimpath -o bin/euryphos-server ./cmd/euryphos-server
go build -trimpath -o bin/euryphos-setup ./cmd/euryphos-setup
\`\`\`

Use exact-head CI as the branch validation record. Unit tests, CI and container fixtures do not establish host qualification.

## Installation status

**There is not yet a production-qualified end-to-end installation procedure.** PR #192 provides a source-pinned alpha candidate with passing hosted CI, but the disposable full-system host test must still prove installed services, NATS and Master mTLS activation, readiness, recovery and first-administrator gating. Do not run the target installer on production or other non-disposable systems.

The current operator procedure is DRAFT and permits only the controlled disposable-host alpha defined in [the Alpha Test Plan](docs/ALPHA_TEST_PLAN.md). It is not approved for production. The required sequence remains NATS installation/configuration and fingerprint-confirmed activation, Master mTLS activation, readiness verification, then first-administrator creation.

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

