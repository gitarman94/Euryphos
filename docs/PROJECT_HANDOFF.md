# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-16  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

## Source of truth

- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): requirements, decisions, priorities, dependencies and active work.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact TLS/SSH policy, source inventory, exception register and PQC gates.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): DRAFT; not authorized for owner or production execution.
- GitHub issues own acceptance criteria; PRs and commits contain implementation history. Do not duplicate CI logs here.

## Immediate priority — functional installer

**Continue implementation on [Server PR #192](https://github.com/gitarman94/Euryphos/pull/192).** Deliver a repeatable clean install for the supported single-host profile:
- Euryphos Master.
- Local embedded SQLite.
- Mandatory co-located NATS.
- NATS configuration and fingerprint-confirmed mTLS activation.
- Master mTLS activation and readiness.
- First administrator enabled only after all readiness checks pass.

Work order:
1. Trace the real public install entry point through Setup, the target installer and every invoked helper. Record the actual missing/incomplete stages.
2. Complete immutable/pinned source and binary acquisition with verification; OS dependencies; service identities and permissions; PKI; NATS runtime/configuration; Master configuration and SQLite; systemd/SELinux; activation; readiness and first-admin gating.
3. Make installation repeatable and recoverable: staged/atomic writes, fail-closed preflight, durable state, useful diagnostics, retry behavior and rollback.
4. Keep automated production-path coverage: the base `install` transaction now runs on a disposable Debian 13/systemd CI target; extend this through Setup NATS and Master mTLS activation, readiness and rollback.
5. Prove the clean install on a disposable supported host and preserve redacted evidence.

**Do not pause source development for independent review, owner-workstation testing or native-host evidence.** Those are later review, authorization and qualification gates. Do not broaden this increment to remote SQL, separated/multiple NATS, HA, multi-node deployment, Windows or external Agent enrollment.

## Current repository state

- Server PR [#190](https://github.com/gitarman94/Euryphos/pull/190): draft/open; Setup/PQC source work.
- Server PR [#192](https://github.com/gitarman94/Euryphos/pull/192): draft/open; active installer implementation stream, stacked on #190.
- Current installer source/test head: `3838788377913a30c380e81ac9249b7fe3e88b2e` on PR #192. The preceding base-install head `10b678ff4d202456c9a4d27a3bd9af0f6e5fbf83` passed exact-head PR validation [#49692050111](https://github.com/gitarman94/Euryphos/actions/runs/49692050111), live pinned-NATS integration [#49692050179](https://github.com/gitarman94/Euryphos/actions/runs/49692050179) and the Debian 13/systemd base-install container test. The new exact-head validation and extended end-to-end NATS/Master activation job for `3838788` are running in [workflow #49766898556](https://github.com/gitarman94/Euryphos/actions/runs/49766898556); do not treat the activation extension as passed until its logs/receipt are reviewed.
- Production-path Debian 13/systemd container integration passed: pinned-source `install`, Master + SQLite, NATS runtime staged/disabled, protected ownership/modes, HTTPS health, readiness 503 and first-admin blocked until NATS mTLS. Retained evidence: [artifact 16951191316](https://github.com/gitarman94/Euryphos/actions/runs/49692050111/artifacts/16951191316).
- A base-install container pass is not full host qualification. PR #192 now extends the disposable Debian 13/systemd path through real PKI fixture creation, production `configure-nats`, wrong/right fingerprint checks, production NATS activation and Master mTLS activation, readiness transition and first-admin gate. A pre-start journal deadlock found in this real path is addressed with expiring one-use systemd permits bound to the durable transaction journal (and the actual enabled Master environment). This new end-to-end extension is still awaiting workflow results. Full Debian 13 VM/bare-metal SELinux-Enforcing qualification and runbook/workstation/native lifecycle gates remain open; PRs remain draft.
- Agent PR [#86](https://github.com/gitarman94/Euryphos-Agent/pull/86) remains draft/open. Its strict DEC-086 scanner-tool license gate fails on 11 scanner-only dependencies; no policy exception is approved. This separate Agent issue does not displace Server installer work.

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

