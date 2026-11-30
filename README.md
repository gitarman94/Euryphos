# Euryphos

**Fleet visibility. Controlled operations.**

Euryphos is a Go-based systems-management platform for discovering, understanding and safely managing Linux and Windows endpoints.

> **Development status (2026-11-30):** Early development; not production-ready. The Debian 13 server has been installed and health-checked in a Proxmox LXC test environment. Workstation Setup supports initial install and a schema-v4 saved-review/typed-approval flow for existing Debian 13 + embedded SQLite deployments. It verifies the exact tagged Linux archive and `SHA256SUMS` separately against strict GitHub SLSA attestations, then rechecks the approved SSH target, manifest, live SQLite state, actual same-host backup, reselected off-host backup and release provenance immediately before each preparation step. It can stage the exact signed archive under a private root-owned path, extract only the four allowlisted installer files into a private non-live payload, and publish those files atomically into the installer-compatible inactive `/opt/euryphos/releases/<version>-<archive-hash-prefix>` directory. Read-only inspectors and durable receipts cover staged, prepared and published states, including interrupted/partial/conflicting outcomes. The existing `/opt/euryphos/current` symlink, systemd service, active binary, configuration and SQLite database remain unchanged; activation and rollback are still disabled. The full validation workflow passed at commit `a5147e4b2a08574eb95a5e7a40f6d13bfdcbfde6` ([run 46528805945](https://github.com/gitarman94/Euryphos/actions/runs/46528805945)), including Go tests/vet, embedded Bash checks, release packaging/provenance guards, server/Setup builds and Windows/macOS Setup cross-compilation. No production release tag or published assets exist, so real release/installer qualification remains pending owner approval and Debian 13 amd64/arm64 testing. Host restore tests cover mode-0640 success, malformed input, unsafe WAL symlink rejection and compensating rollback after an audit failure. Maintenance supports explicit manual cleanup of verified server-owned backups older than 90 days while protecting Setup snapshots, pre-restore rollback files, the newest verified server backup and a minimum of two verified server backups. Remaining P1.5 work is activation-state capture, journaled activation and rollback, real-release/installer qualification and Maintenance-to-Setup integration. Certificate/messaging infrastructure, complete endpoint operations, production security review, recovery drills and scale qualification also remain unfinished.

Repositories:
- [Euryphos server](https://github.com/gitarman94/Euryphos)
- [Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)

Project documents:
- [Project handoff and architecture decisions](docs/PROJECT_HANDOFF.md)
- [Implementation backlog — remaining work](docs/IMPLEMENTATION_BACKLOG.md)

## Product responsibilities

Euryphos has three deliberately separate operator experiences:

| Area | Responsibility |
| --- | --- |
| **Setup** | On-demand deployment lifecycle: initial installation, reinstall/repair, expansion, topology/configuration changes and coordinated Euryphos component upgrades. |
| **Main Server → Maintenance** | Account administration and password recovery, SQLite health/integrity/optimization, verified backups and host-side restore, live device-presence/job-staleness settings, read-only deployment status and a separate Maintenance audit are implemented. Other persisted defaults are explicitly read-only until connected to runtime consumers. PKI/TLS lifecycle, privileged service controls and existing-deployment Setup launch remain dependency-gated. |
| **Main Console** | Fleet management: endpoint inventory, groups, policies, jobs, endpoint status, performance and fleet reporting. |

Setup is not the maintenance console and is not a permanent daemon. It is invoked from an administrator workstation for a specific deployment lifecycle operation, performs validation and controlled changes, records the outcome, and exits. The current Main Server Maintenance area does not yet launch Setup for existing-deployment operations; that integration remains gated until safe approval, backup, execution and rollback workflows are complete. The Main Server remains running and provides the persistent Maintenance experience.

The first primary administrator is created during initial Setup. Subsequent administrator creation, role/enablement changes, administrator-driven resets and authenticated self-service password changes belong in Main Server → Maintenance. Self-service changes require the current password, enforce the 15-character minimum, revoke all active sessions and require a new sign-in. When the primary administrator cannot sign in, the host administrator can run `scripts/install.sh reset-password` from an interactive root terminal; this changes the password in SQLite without restarting the service or removing customer data. Another active administrator can reset other accounts from Maintenance → Accounts.

## Deployment architecture

The server is designed around three logical roles. They may run together or be placed on separate hosts:

- **Master:** web/API, authentication and authorization, policies, orchestration, reporting and the operator interfaces.
- **Database:** durable application state, inventory, jobs, users, sessions, audit and telemetry.
- **NATS:** persistent endpoint connectivity and message routing.

The intended default is an all-in-one deployment: Master + embedded SQLite + local NATS. A custom deployment can separate supported components and specify remote hostnames/IP addresses, ports and trust settings. A role is not offered as operational until its implementation is available.

**Current implementation supports SQLite only.** SQLite is the embedded all-in-one database and must remain a local file; it is not a shared network database. Microsoft SQL Server is the leading candidate for a future customer-provided remote database backend, but that adapter is not implemented. NATS is the selected messaging direction, but it is not yet integrated into the server or agent runtime. Current agents use authenticated HTTP heartbeat and job polling.

For internal service trust, the target supports either customer-provided PKI or an Euryphos-generated private service CA. Each service has its own locally generated private key and unique role certificate; participating services trust the CA public certificate. Master↔NATS and NATS cluster links require appropriately configured mTLS and authorization. Browser HTTPS, internal service identity, agent identity and telemetry data-encryption certificates are separate purposes. Private keys must not be copied between hosts or exposed in the UI.

## Technology and product constraints

- Go implementation; no Python or Rust runtime/dependency.
- Embedded SQLite by default, with a deliberate database abstraction and future external backend.
- Server and endpoint agent are separate repositories.
- Native systemd deployment on Debian 13 is the initial server target.
- No Docker Compose requirement.
- Personal use is free under the repository's custom Euryphos Personal Use License; corporate use requires a separate written commercial license. Third-party components retain their own licenses.
- Keep the product and documentation compact, preserve customer data across upgrades, and prioritize bounded resource use and truthful operational status.

## Workstation-driven Setup

A new deployment is started **from an administrator workstation**, not by browsing to an unconfigured Master. No Euryphos service, Master URL or HTTPS certificate needs to exist on the target yet.

From the repository root, run:

```bash
go run ./cmd/euryphos-setup
```

The local Go application (Go 1.23 or later on the workstation) starts a browser-based wizard on a random `127.0.0.1` port and opens the default browser. Use `go run ./cmd/euryphos-setup --no-browser` to print the URL without launching a browser. The local UI binds only to loopback and is not exposed on the LAN; keep the terminal running while Setup is open.

The wizard asks for the remote Debian server's hostname/IP, SSH port, username and authentication method (password, workstation private-key file or SSH agent). It connects directly over SSH, shows an unknown host-key fingerprint for out-of-band verification, and saves an explicitly approved key to the workstation's `~/.ssh/known_hosts`. A changed or mismatched key is rejected. The target account must be root or have non-interactive sudo access. AD-style usernames (UPN or `DOMAIN\\user`) are accepted when the target's SSH/PAM authentication is configured to validate them. GSSAPI/Kerberos and Microsoft Entra/Azure-specific SSH authentication are not implemented by this Setup client.

The target must be Debian 13 with an SSH server already installed, running and reachable, plus systemd, apt and root/non-interactive sudo. It does **not** need a desktop, browser, Go, Euryphos or a pre-existing HTTPS endpoint. The workstation and target need network access to GitHub/package repositories for this initial source-build path.

The current executable profile is **Basic: Master + embedded local SQLite**. Before installation, Setup measures cgroup-aware CPU/memory, `/var/lib` disk capacity, TCP 80/8080 availability and GitHub access. CPU/RAM/disk shortfalls are warnings using the installer's baselines; occupied service ports or no GitHub path block the operation. **Check package mirrors and generate plan** downloads the installer from a pinned commit, checks the exact source-archive endpoint on the target (HTTPS when `curl` is available; otherwise reports TCP-only reachability), and checks configured Debian APT repositories by downloading signed indexes into isolated temporary index/cache directories with APT update hooks disabled. This check does not install packages or modify the system APT index. Review then displays the target, planned actions, source commit and installer SHA-256 digest. Approval is tied to that exact plan, expires after 15 minutes, rechecks ports/source access/package mirrors, and executes the same installer bytes held in memory. This pins the Euryphos installer/source revision but does not snapshot-pin Debian package versions; the installer installs the versions offered by the configured repositories at execution time. Setup refuses to overwrite an existing Euryphos installation. When it detects an existing installation, it reads and validates the Master-held manifest over the verified SSH connection without depending on Master HTTPS, then generates a SHA-256-bound, read-only Master upgrade/repair review from fresh live systemd, release, process, storage, health and supported embedded-SQLite checks. This review does not authorize or perform repair, reconfiguration or upgrades. For a new installation, the installer performs the actual package installation, builds the Master, creates/preserves the manifest at `/var/lib/euryphos/deployment/manifest.json`, and is health-checked over SSH. Setup then creates the first primary administrator through the Master’s localhost-only bootstrap API. The Main Server no longer hosts the initial administrator Setup page.

For an existing deployment, Setup generates a **read-only Master upgrade or repair readiness review** from a fresh manifest read and live checks over the verified SSH connection. It inspects systemd state, the active release's VERSION and binary SHA-256, the running process executable, free/total storage on the data and release filesystems, the local Master health endpoint, and (only when the validated manifest declares embedded SQLite) read-only SQLite quick_check and foreign_key_check. Unsupported database backends are not probed with SQLite commands. Passed, failed, warning and unknown states are distinguished; unresolved critical checks block the review. The SHA-256 plan digest binds the manifest fingerprint, target identity and live inspection. Each generated review is also saved as a non-executable record in the private workstation journal, including the verified SSH host-key fingerprint, manifest and plan digests, readiness and bounded step summaries. The review itself is not an approval and does not contain credentials, raw remote output, a selected artifact or an installer checksum. An explicit **Create verified same-host SQLite backup** action is available separately from the review. Before creating it, Setup rechecks the saved verified SSH host-key identity, current Master manifest fingerprint, active release/binary identity, SQLite health and filesystem headroom. It uses SQLite's online backup API from a read-only source connection, accounts for database plus WAL size, never overwrites an existing deterministic backup name, and verifies `quick_check`, `foreign_key_check`, required Euryphos tables, an active administrator and the single primary-administrator invariant. It records the filename, size and SHA-256 in the private workstation journal. The backup is published as `root:euryphos`, mode `0640`: the Main Server service account can read it, but cannot alter its contents. It therefore appears in the existing authenticated Maintenance → Database backup list and can be downloaded through that UI. To record an off-host copy, the operator downloads the snapshot through Maintenance → Database, moves it to separate storage, and selects that file in Setup. Setup streams the selected file through the local workstation app, checks that its filename, exact size and SHA-256 match the journaled snapshot, and discards the streamed bytes rather than saving another copy. It records the successful file fingerprint and a non-secret destination label in the workstation journal. The destination label is operator-provided: Setup verifies the selected file's bytes but cannot independently inspect the physical storage location. Restore regression tests now cover mode-0640 snapshots, malformed input rejection before database mutation, unsafe WAL symlink rejection and compensating rollback after an injected audit-write failure; an operational restore drill on a real target is still required. A new tag-triggered GitHub Actions release workflow packages `euryphos-linux-amd64.tar.gz`, `euryphos-linux-arm64.tar.gz` and `SHA256SUMS` in the format required by the host installer; regular CI also builds and validates a non-published test package. It embeds the exact release tag in `VERSION`, validates archive contents and checksums, then generates GitHub artifact attestations using the pinned `actions/attest@v4.2.2` action. The Debian installer installs GitHub CLI from its official signed APT repository after checking the published keyring SHA-256, then verifies both the downloaded archive and `SHA256SUMS` with `gh attestation verify`. Verification is constrained to `gitarman94/Euryphos/.github/workflows/release.yml`, the SLSA provenance predicate, GitHub's Actions OIDC issuer, hosted runners and the exact `refs/tags/$VERSION`; any missing/mismatched attestation stops installation before archive extraction. No production version tag or GitHub Release has been created yet, so actual published-release attestation and installer qualification remain pending. Setup now has a separate exact-tag release-verification path: it downloads the selected architecture's archive and `SHA256SUMS`, verifies the checksum binding, and applies strict GitHub CLI attestation checks to both files. After fresh target/manifest/live-state checks, a protected route can create a separate approval-pending operation; the UI shows release/target/recovery/impact evidence and requires the exact typed approval phrase from the initiating SSH account within 15 minutes. Approval records consent only. It does not transfer the release, execute, resume or roll back a change.

Setup records initial-install operations, read-only existing-deployment reviews and separate approval-bound existing-deployment operations in a durable, private workstation journal at the OS-specific application-config directory (`Euryphos/Setup/operations.json`). Journal schema v4 migrates v1, v2 and v3 records, retains at most 40 operations, bounds events and uses private directories/files with atomic writes. Read-only review records survive restart without being marked interrupted; older reviews are evicted before completed install records when the limit is reached. Interrupted operations and uncertain backup steps require inspection and are never replayed automatically. An existing-deployment operation binds the exact saved review ID/digest, verified SSH host key, manifest/live-state hashes, same-host/off-host backup fingerprints, signed-release evidence, impact, initiating SSH account and time-limited typed approval. The journal stores no backup bytes, SSH credentials, passwords, private keys, installer bytes or raw remote output. The destination label is an operator attestation, not a physically verified location. Existing-deployment approval is recorded; staged upgrade execution, automatic resume and rollback are not implemented.

**Custom layout is disabled.** NATS, remote SQL Server, multi-Master and additional-node deployment remain unavailable until their runtime, installer, trust, health-check and rollback support exists. Certificate upload/self-signed certificate provisioning and the Master HTTPS/TLS listener are also not implemented yet. SSH protects the workstation-to-target bootstrap channel; it does not mean the installed Main Console has HTTPS. Do not expose the current HTTP listeners directly to an untrusted network.

## Main Server → Maintenance

The always-running Main Server has a separate **Maintenance** navigation area; server administration is not presented as a fleet **Access** page. Maintenance → Accounts supports local account listing and creation, administrator/enroller role changes, enable/disable, administrator-driven password resets and self-service password change. The primary administrator cannot be disabled or demoted. Role and password changes revoke the target's active browser sessions; account mutations are audited.

When the primary administrator is locked out, the host administrator can run the installer's `reset-password` action from an interactive root terminal. It securely prompts twice, updates the primary account's password verifier, revokes that account's sessions and audits the reset without restarting Euryphos or purging data. This recovery path is also explained on the login page.

Maintenance → Database displays SQLite storage/WAL details and row counts, runs quick/full integrity and foreign-key checks, runs `PRAGMA optimize` with a passive WAL checkpoint, and creates consistent SQLite snapshots. Backups are verified read-only, checked for required Euryphos tables and an active administrator, SHA-256 hashed, stored with private permissions and audited. They can be downloaded for off-host storage. Manual cleanup is available only for ordinary service-owned mode-0600 backups older than 90 days. It requires an explicit off-host-copy confirmation and typed `DELETE BACKUP <filename>` phrase; the server re-verifies the selected file, preserves the newest verified server backup and refuses to leave fewer than two verified server backups. Setup-created mode-0640 snapshots and all pre-restore rollback snapshots are protected. The confirmation is an operator attestation; the server cannot independently verify where the off-host copy is stored. Restore is a host-installer operation rather than an in-process web action: the installer stops the service, requires explicit typed confirmation, creates a verified pre-restore snapshot, validates the selected backup, replaces the database, checks health after restart and automatically restores the pre-restore snapshot if the local health probe fails. The UI gives the exact command for each backup. Keep another copy off-host; same-CT backups do not protect against host/storage loss.

Maintenance → Settings exposes the online/offline grace period and overdue-job stale threshold as live controls; validated changes apply immediately and are audited. Environment-variable overrides are shown as read-only. Persisted defaults for retention, scheduled database tasks, agent check-in, job timeouts and retry limits are labeled planned/read-only until their runtime consumers are implemented. Maintenance also has a read-only view of the Master-held deployment manifest and node/component inventory, and an audit view filtered to server-maintenance events. The existing fleet audit remains separate.

Still dependency-gated: certificate inventory/renewal and TLS status need the PKI/TLS runtime; privileged start/stop/restart controls need a narrowly scoped host helper and service allowlist. Existing-deployment signed-release verification and explicit typed approval are implemented in workstation Setup, but real production release qualification, target/database compatibility testing on Debian 13 amd64 and arm64, staged execution, immediate recovery-file revalidation, idempotency detection and tested binary/configuration/database rollback remain outstanding. SSH manifest inspection, live preflight, same-host snapshot verification and off-host file fingerprint confirmation are implemented for the current single-node Debian/SQLite profile. Setup compares the selected file bytes but does not independently verify the operator-provided destination label. Upgrade/repair mutation remains unavailable. The UI does not offer arbitrary shell/SQL commands or pretend those unavailable operations exist.

## Master-held cluster manifest and remote updates

The Master is the source of truth for deployment layout. Its versioned manifest records deployment/node identity, hostnames and addresses, platform, roles, component state/version and non-secret remote-management metadata. It never stores passwords, SSH private keys, session cookies or reusable credentials.

The server also exposes an authenticated read-only endpoint, `GET /api/v1/deployment/manifest`, but the clean-install Setup flow does not depend on it or on Master HTTPS. The workstation connects to the host over SSH first. The manifest's initial schema/profile represents the currently implemented single-node Master + SQLite deployment.

`scripts/cluster-update.sh` remains an interim command-line helper for an **already-running** single-Master deployment. It currently retrieves the manifest through the Master HTTPS API and therefore requires a valid, workstation-trusted HTTPS certificate (or a correctly installed customer CA trust chain) before it can connect. It is not the clean-install bootstrap path and it does not provide multi-node updates. The workstation Setup application is the intended basis for later manifest-driven reconfiguration and cluster upgrades over authenticated host-management connections.

## Current server capabilities

The current server includes:
- Individual administrator/enroller accounts and password authentication.
- Device enrollment, approval, revocation and duplicate review/merge.
- Device inventory ingestion, latest state and history.
- Static and rule-based groups.
- Typed job queue, claim tracking, result reporting and overdue-job review.
- Audit logging and initial browser views for Overview, Devices, Groups, Jobs and Audit.
- SQLite-backed server configuration settings and initial retention/maintenance configuration defaults.
- Debian 13 systemd installer and upgrade path with SQLite backup and rollback safeguards.

The endpoint agent currently collects system, network, storage, service and software inventory on supported Linux and Windows platforms. It uses HTTP heartbeat and job polling and has an initial typed service-control executor.

## Important limitations

The following are not yet implemented or production-qualified:
- Existing-deployment readiness review, same-host/off-host recovery-copy fingerprinting, exact-tag release archive/checksum verification, separate archive/`SHA256SUMS` SLSA attestation checks and saved-review-bound typed approval are implemented for the supported single-node Debian 13 + embedded SQLite profile. A separate `existing_operation` record remains non-executable. The first real published release/installer qualification, application/database compatibility qualification, staged artifact transfer/activation, durable per-step execution, safe resume, compensating actions and binary/configuration/database rollback remain unimplemented.
- Remaining Main Server → Maintenance dependencies: certificate/PKI/TLS lifecycle, narrowly allowlisted systemd service controls and launching workstation Setup for existing-deployment lifecycle operations. Database checks/optimization/manual verified backups and host-side restore, validated settings, read-only deployment status and Maintenance audit filtering are implemented for the current SQLite single-Master profile.
- Certificate upload/generation/renewal, Master HTTPS/TLS, internal service mTLS and secure node enrollment.
- NATS integration and persistent agent connections.
- Remote SQL Server database backend.
- Scheduled SQLite maintenance, retention purge and archive/offload workflows (separate P4 work); current Maintenance exposes operator-triggered integrity checks, optimize/passive checkpoint and verified backups.
- Complete job execution/recovery safety and real end-to-end platform qualification.
- Patch discovery/deployment, software deployment and configuration enforcement.
- Performance telemetry ingestion, rollups and UI.
- Production-grade RBAC/MFA/SSO, security review, scale and failover qualification.
- Qualified Windows agent service/installer, signed release/update lifecycle and later native macOS agent.

Do not interpret a queued job as completed work, an agent heartbeat as proof of current inventory, or a process starting as proof that an upgrade succeeded.

## Documentation guide

Use [PROJECT_HANDOFF.md](docs/PROJECT_HANDOFF.md) for the canonical product context, architecture, current implementation facts and engineering constraints. Use [IMPLEMENTATION_BACKLOG.md](docs/IMPLEMENTATION_BACKLOG.md) for the consolidated list of work still required and its dependencies. A later implementation plan can select a bounded set of backlog items and deliver them in independently testable increments.
