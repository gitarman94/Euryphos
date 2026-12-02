# Euryphos

**Fleet visibility. Controlled endpoint management.**

Euryphos is a systems-management platform for discovering, inventorying and managing Linux and Windows endpoints from a central server.

**Project status:** early development; not production-ready. Platform and deployment support remains subject to real-target qualification.

## Repositories

- [Euryphos Server](https://github.com/gitarman94/Euryphos) — server, SQLite database, APIs and administrator console.
- [Euryphos Agent](https://github.com/gitarman94/Euryphos-Agent) — endpoint inventory and execution of supported management actions.

## Operator workflow

1. **Install** the server with Setup.
2. **Secure** the server with a trusted HTTPS certificate or the Setup-generated certificate.
3. **Connect** endpoints by installing Agents and approving their registrations.
4. **Manage** inventory, groups and supported actions in the Server Console.
5. **Maintain** accounts, certificates, settings, health and backups in Server Maintenance.

## Implemented foundations

- Device enrollment, approval, revocation and duplicate review/merge.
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

- [System lifecycles](docs/SYSTEM_LIFECYCLE_FLOWS.md) — distinct server, ingress, Setup, Agent, data, messaging, job and deployment flows.
- [Project handoff](docs/PROJECT_HANDOFF.md) — architecture, source facts and continuation notes.
- [Implementation backlog](docs/IMPLEMENTATION_BACKLOG.md) — remaining work, milestones and dependencies.
- [Certificate lifecycles](docs/CERTIFICATE_RENEWAL_FLOW.md) — server HTTPS and endpoint identity certificates.
- [Owner working agreement](docs/OWNER_WORKING_AGREEMENT.md) — decision and delivery rules.

## Development

Server and Agent are Go projects. Use the workflows in each repository for tests and builds.

## Licensing

Intended model: free personal use; corporate use requires a commercial licence. Final terms are pending.
