# Euryphos

**Fleet visibility. Controlled endpoint management.**

Euryphos is a systems-management platform for discovering, inventorying and managing Linux and Windows endpoints from a central server.

**Project status:** early development; not production-ready. Platform and deployment support remains subject to real-target qualification.

## Repositories

- [Euryphos Server](https://github.com/gitarman94/Euryphos) — server, SQLite database, APIs and administrator console.
- [Euryphos Agent](https://github.com/gitarman94/Euryphos-Agent) — endpoint inventory and execution of supported management actions.

## Install the Server

**Reference target:** Debian 13, including a Debian 13 Proxmox container with systemd. The installer runs as root and handles host prerequisites, the Euryphos service and local data directories.

**Minimum starting point:** 2 vCPU and 2 GiB RAM. 4 vCPU and 4 GiB RAM are recommended. Provide HTTPS access on TCP 443 for administrator workstations. The Agent broker uses NATS over TLS (default client port TCP 4222); expose it only on the broker hosts and only after the NATS Agent transport milestone is implemented and qualified.

The installer supports a one-command source build for development and disposable testing:

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | sudo env EURYPHOS_SOURCE_BUILD=1 bash -s -- install
```

This source-build path is **not a production release path**. It builds the current `main` source and does not verify a signed release package. The `main` branch still has the HTTPS gaps described below, and PR #51 is not yet merged; it requires branch reconciliation, final CI and Debian 13 qualification. Do not use this command for a production fleet.

For a production-ready one-command install, the remaining HTTPS Setup paths must be completed, PR #51 must pass final CI and Debian 13 clean-install and upgrade qualification, and a signed release package must be published. The normal release installer will then use the same command without `EURYPHOS_SOURCE_BUILD=1`.

After installation, use the HTTPS address and trust-bundle location printed by the installer, then complete first-administrator setup in the browser.

### Install the Agent

The Server does **not** install Agents on endpoints. Deploy the separate [Euryphos Agent](https://github.com/gitarman94/Euryphos-Agent) repository through your endpoint deployment system (Group Policy, Intune, software distribution or Ansible). The Agent runs locally with its required service privileges. **Target architecture (DEC-053):** it initiates and maintains one outbound TLS connection to the NATS broker tier; the Master sends jobs, commands and policies through NATS and receives Agent events/results the same way. Agents do not poll or accept inbound Server connections. The current Agent release has not implemented this NATS transport yet and still uses the legacy HTTP polling path.


## Implemented foundations

- Agent enrollment and device identity, device revocation, and duplicate candidate review/merge. (The current pending/approval gate is an implementation mismatch documented in the product manual.)
- System, network, storage, service and software inventory.
- Static and rule-based device groups.
- Typed jobs, claims, execution results and reconciliation.
- Initial Linux and Windows endpoint providers and service-control executors.
- Local administrator/enroller accounts, browser sessions and audit records.
- SQLite maintenance, verified backup and restore workflows.
- Protected PKI, certificate inspection and endpoint renewal staging.
- Linux server installation and service-management paths.

## Remaining product work

Patch assessment/deployment, software lifecycle, desired-state configuration, performance telemetry, broader endpoint actions, complete certificate rotation/recovery, enterprise identity integration, MFA/RBAC, signed Agent updates, native Windows service lifecycle and macOS support remain incomplete.

## Architecture and deployment

The small-deployment profile co-locates the three logical roles—Master, database and NATS—on one Debian 13 host or Proxmox container. Larger deployments separate those roles so the NATS broker tier can scale independently of Master. NATS clusters are connected through gateways as needed; one giant flat cluster is not the target design. The current release still has only local SQLite and a loopback-only NATS health probe. Persistent Agent connections, remote/clustered NATS and multi-node operation are not implemented or qualified. SQLite remains local to one host until a supported remote database backend is implemented.

The installer has Debian and RHEL-family deployment paths. Debian 13 is the reference target; other distributions require real-host qualification. Docker Compose is not required.

## Security status

**Owner requirement (DEC-052):** every HTTP-based application endpoint uses HTTPS from first launch. Port 80 and plaintext fallbacks are prohibited. NATS is a separate TLS protocol endpoint, not an HTTPS endpoint.

The `main` branch still has opt-in browser HTTPS and a plaintext compatibility API listener. [PR #51](https://github.com/gitarman94/Euryphos/pull/51) is the retained HTTPS-ingress workstream for browser/administrative web access and Setup. It includes the health, first-admin, existing-deployment inspection, handoff and PKI receipt migrations to verified HTTPS. It remains a draft and must be reconciled with current main, pass CI and complete Debian 13 qualification. Legacy Agent HTTP API routes are transitional and are not the intended Agent transport. PR #52 was closed as the incomplete duplicate.

**DEC-053 target:** Agents connect to NATS over TLS using a dedicated broker trust root, with chain/validity/server-purpose verification and no hostname matching. Unique per-device identity and subject-level authorization are required. Current code has not implemented Agent-to-NATS messaging, external broker binding or clustered broker operation.

Do not deploy the current development branch in production or sensitive environments.

## Documentation

- [Component lifecycle reference](docs/SYSTEM_LIFECYCLE_FLOWS.md) — separate runtime flows for Agent ↔ Server, Server ↔ SQLite, Server ↔ NATS, ingress, authentication, Setup, jobs, PKI and deployment.
- [Product manual](docs/PRODUCT_MANUAL.md) — Console, Maintenance, Setup, endpoint enrollment, operator tasks and current feature limitations.
- [Project handoff](docs/PROJECT_HANDOFF.md) — architecture, source facts and continuation notes.
- [Implementation backlog](docs/IMPLEMENTATION_BACKLOG.md) — remaining work, milestones and dependencies.
- [Certificate lifecycles](docs/CERTIFICATE_RENEWAL_FLOW.md) — server HTTPS and endpoint identity certificates.
- [Owner working agreement](docs/OWNER_WORKING_AGREEMENT.md) — decision and delivery rules.

## Development

Server and Agent are Go projects. Use the workflows in each repository for tests and builds.

## Licensing

Intended model: free personal use; corporate use requires a commercial licence. Final terms are pending.
