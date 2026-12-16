# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-16  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

## Source of truth

- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): approved requirements, dependency order and active work.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact TLS/SSH policy, source inventory and PQC gates.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): detailed host qualification procedure; DRAFT, not authorized for owner or production execution.
- Server PR #192 and its CI runs: implementation and current automated evidence. GitHub issues own their individual acceptance criteria.

## Immediate priority — finish the installer recovery gate

**Active implementation:** [Server PR #192](https://github.com/gitarman94/Euryphos/pull/192), branch `p0a-installer-serialization`, stacked on PR #190.  
**Last implementation commit:** `0f12d92f66497d889df254a1cf99342cdb58f341`. The PR link is authoritative for the live branch head because documentation-only commits follow this code change.

The supported increment is one Linux host running Euryphos Master, embedded SQLite and mandatory co-located NATS. The regular Setup-over-SSH first-install path—including Setup-driven offline CA/intermediate/service issuance, initial CRL #1 bootstrap and verification, NATS/Master mTLS activation, readiness and first-administrator gating—passed in the previous exact-head Debian 13/systemd container run (`addf6dbc`). Do not generalize that result to native-host acceptance.

**Next blocking task:** complete exact-head validation of the new SSH-loss-during-install recovery test. The previous run's fault injection killed a per-session worker, not the TCP connection; Setup therefore remained connected and correctly did not quarantine the operation. The current harness now resets the exact loopback SSH TCP connection with `ss -K` and verifies that the established connection is gone before checking recovery. The previous Go run also found a test diagnostic mismatch; the expected message is corrected. Current-head CI must prove both changes before this gate is accepted.

Required assertions in that scenario:
1. Setup detects the dead SSH transport and reports disconnected.
2. The durable operation is `needs_inspection`; the plan is not replayable.
3. Read-only inspection refuses to classify the host while the remote installer process is still active.
4. Setup reconnects only to the same host, port, account and previously approved composite host-key fingerprint.
5. After the remote process exits, read-only inspection returns a validated `clean`, `installed` or `partial` disposition; partial state remains blocked.

## Current repository state

- PR #192 is open and draft. Use the linked PR for its live head; the latest implementation code is the commit above and the subsequent branch commits reconcile documentation.
- Latest-head Go validation: pending at handoff update time.
- Latest-head live NATS/Agent integration: in progress at handoff update time.
- On the preceding completed head `addf6dbc`, live NATS/Agent integration passed. Go validation failed on the scanner regression's expected diagnostic text. The production Debian 13/systemd installer transaction and normal Setup-over-SSH first-install path passed; the added SSH-loss scenario failed because the harness had not reset the TCP connection.
- The current head contains the diagnostic correction and targeted TCP reset/connection-state assertion. Do not report these newest changes as passed until the exact-head jobs complete.

## Remaining acceptance gates

- Full disposable Debian 13 systemd VM/bare-metal qualification with SELinux Enforcing, including failure, rollback, interruption and actual reboot/recovery. Hosted CI and containers are not substitutes.
- Owner-workstation browser trust lifecycle and Setup restart/reconnect.
- Supported Debian/RHEL native installer lifecycle operations and independent runbook review.
- Keep PQC Gate 0 open and Gate 1 blocked until the required evidence is accepted. Keep external Agent #53 behind Server activation/qualification #22.

Do not broaden this increment to remote SQL, separated/multiple NATS, HA, multi-node orchestration, Windows or external Agent enrollment.

## Architecture and security invariants

| Area | Requirement / current boundary |
|---|---|
| Supported Server profile | Master + local SQLite + co-located mandatory NATS only. |
| Agent control plane | Outbound per-device NATS WSS/TLS on TCP 443. No Agent HTTPS fallback; Agent remains SSH-free. Remaining legacy compatibility retirement is #173. |
| Setup SSH | Server-to-server infrastructure installation/maintenance only. Hybrid KEX mlkem768x25519-sha256 and composite host/user signatures ssh-mldsa44-ed25519; classical-only peers fail closed. |
| TLS | TLS 1.3 and the endpoint-assigned standardized hybrid group on every Euryphos TLS leg, including private links. No downgrade or classical fallback. |
| Listener topology | Direct NATS WSS ingress on a dedicated IPv4/TCP 443. Master HTTPS and NATS can share port 443 only on distinct local IPv4 addresses. No default TLS-terminating reverse proxy. |
| Identity | Do not migrate live CA, device, NATS NKEY/JWT, XKey or persisted identity formats during Gate 0. Private keys remain on their destination host. |
| Data | Agent local state is encrypted. Server SQLite currently relies on filesystem/host protection; at-rest and backup encryption policy remains open. |

See the Cryptographic Transport Profile for exact algorithm and source-level detail. Do not infer FIPS or other certification from algorithms or CI.

## Dependency order after installer implementation

1. [#22](https://github.com/gitarman94/Euryphos/issues/22): full disposable Debian 13/systemd/SELinux-Enforcing Server install, mTLS readiness, recovery, interruption and reboot qualification.
2. [#53](https://github.com/gitarman94/Euryphos/issues/53): external Agent NATS-only WSS/TCP 443 enrollment, only after #22 passes.
3. [#183](https://github.com/gitarman94/Euryphos/issues/183): PQC Gate 0 remains open; Gate 1 blocked until Gate 0 evidence and decisions are complete.
4. [#173](https://github.com/gitarman94/Euryphos/issues/173): remove remaining Agent HTTP/config compatibility and obsolete Server device-mTLS routes/listeners after shared dependencies are removed.
5. [#107](https://github.com/gitarman94/Euryphos/issues/107): CRL freshness/session decisions and disposable-host lifecycle qualification.
6. [#171](https://github.com/gitarman94/Euryphos/issues/171): distributed/multi-NIC/multi-broker deployment remains future work and unsupported.

Open owner decisions are maintained in the backlog. Do not invent defaults for CRL freshness, established-session revocation, Policy evaluation, granular RBAC, approval/MFA, database/backup encryption, or HA/SLO targets.

## Validation rules

Keep evidence levels separate: unit/API/SQLite tests; CI/static/package/build checks; live pinned-NATS integration; disposable full-system Linux host qualification; native Windows qualification; reproducible load/failure tests. A lower evidence level never implies a higher one.

## Continuation discipline

Start from live branch/PR state. Follow the backlog order. Implement one coherent change at a time, add focused regression tests, run exact-head CI, update the owning issue and keep this handoff limited to current state. Do not claim completion without the required evidence.



## Current installer implementation status — 2026-12-16

- The Setup-over-SSH harness now drives the actual pinned Setup executable and strict OpenSSH 10.6p1 target. It approves and checks the composite host key, hybrid KEX, composite user signature, same-source commit pin and independently verified installer SHA-256.
- Setup itself now creates the offline root, target-held intermediate CSR, signs/installs the intermediate, issues NATS/Master/NATS-auth service identities, and bootstraps CRL #1 only during the journaled first-install intermediate publication. Setup validates the signed receipt and independently compares the protected CRL inventory/hash. The regular existing-deployment CRL refresh/revocation path remains Maintenance-audited.
- The previous exact-head regular Setup-over-SSH path passed through NATS/Master activation, readiness and first-admin gating. The new unexpected-SSH-loss recovery scenario is not yet accepted: the prior fault injection did not reset the TCP transport. The current branch uses a targeted TCP reset and fail-closed active-installer inspection; exact-head CI is pending.
- NATS/Master activation journals and systemd pre-start restart recovery have integration coverage. These are container restart tests, not proof of an actual VM reboot.
- The installer status, scanner and test coverage are documented in [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Preserve tests and failure evidence; do not treat comments or test names as acceptance evidence.

