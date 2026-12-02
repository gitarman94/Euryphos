# Euryphos

**Fleet visibility. Controlled endpoint management.**

Euryphos is a systems-management platform for discovering, inventorying and managing Linux and Windows endpoints from a central server.

**Project status:** early development; not production-ready. Platform and deployment support remains subject to real-target qualification.

## Repositories

- [Euryphos Server](https://github.com/gitarman94/Euryphos) — server, SQLite database, APIs and administrator console.
- [Euryphos Agent](https://github.com/gitarman94/Euryphos-Agent) — endpoint inventory and execution of supported management actions.

## Install the Server

**Reference target:** Debian 13, including a Debian 13 Proxmox container with systemd. The installer runs as root and handles host prerequisites, the Euryphos service and local data directories.

**Minimum starting point:** 2 vCPU and 2 GiB RAM. 4 vCPU and 4 GiB RAM are recommended. Provide a stable DNS name for the Server and allow inbound TCP 443 from managed endpoints and administrator workstations.

The installer supports a one-command source build for development and disposable testing:

```bash
curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos/main/scripts/install.sh | sudo env EURYPHOS_SOURCE_BUILD=1 bash -s -- install
```

This source-build path is **not a production release path**. It builds the current `main` source and does not verify a signed release package. The `main` branch still has the HTTPS gaps described below, and PR #52 is not yet merged or complete. Do not use this command for a production fleet.

For a production-ready one-command install, the remaining HTTPS Setup paths must be completed, PR #52 must pass Debian 13 clean-install and upgrade qualification, and a signed release package must be published. The normal release installer will then use the same command without `EURYPHOS_SOURCE_BUILD=1`.

After installation, use the HTTPS address and trust-bundle location printed by the installer, then complete first-administrator setup in the browser.

### Install the Agent

The Server does **not** install Agents on endpoints. Deploy the separate [Euryphos Agent](https://github.com/gitarman94/Euryphos-Agent) repository through the endpoint deployment system already used in your environment (for example, Group Policy, Intune, software distribution or Ansible). The Agent must be installed locally with the Windows Administrator or Linux root privileges required by its service and supported operations. Once running, it initiates its own outbound HTTPS communication with the Server.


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

The current reference deployment is a single Debian 13 server or Proxmox container with local SQLite. Multi-node operation, high availability and large-fleet capacity have not been qualified. Server-side NATS health-probe foundations exist; Agent management traffic uses the HTTPS machine API.

The installer has Debian and RHEL-family deployment paths. Debian 13 is the reference target; other distributions require real-host qualification. Docker Compose is not required.

## Security status

**Owner requirement (DEC-052):** every Euryphos application endpoint must use HTTPS from first launch. Port 80 and plaintext fallbacks are prohibited.

The `main` branch still has opt-in browser HTTPS and a plaintext compatibility API listener. [PR #52](https://github.com/gitarman94/Euryphos/pull/52) replaces the server listeners and adds first-run certificate provisioning plus HTTPS for the local Setup interface. The PR remains unmerged; five Setup API paths still use HTTP port 80 and must be migrated before HTTPS-only operation is complete.

The dedicated Agent mTLS listener remains disabled pending end-to-end qualification. HTTPS transport and device mTLS are separate controls.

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
