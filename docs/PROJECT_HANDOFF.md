# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-16  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

## Source of truth

- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): approved requirements, dependency order and active work.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact TLS/SSH policy, source inventory and PQC gates.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): detailed host qualification procedure; DRAFT, not authorized for owner or production execution.
- Server PR #192 and its CI runs: implementation and current automated evidence. GitHub issues own their individual acceptance criteria.

## Immediate priority — installer CI passed; review and host qualification remain

**Active implementation:** [Server PR #192](https://github.com/gitarman94/Euryphos/pull/192), branch `p0a-installer-serialization`, stacked on Setup/PQC PR #190.
**Latest implementation code:** `0f12d92f66497d889df254a1cf99342cdb58f341`.
**Validated source/test head:** `ae9134c0b49a451d6cf3d5429f6e06909b2047ec`.
**Subsequent PR commits:** documentation-only synchronization; no installer source/test changes after validated source/test head `ae9134c0`. Consult PR #192 for the current branch tip.

The supported P0-A increment remains one Linux host running Master, embedded SQLite and mandatory co-located NATS. The validated source/test-head push workflow [#49918920369](https://github.com/gitarman94/Euryphos/actions/runs/49918920369) passed all 11 jobs, including Go tests/vet, supply-chain validation, seven minimal-image prerequisite jobs, strict OpenSSH 10.6p1 hybrid/composite interoperability, and the production Debian 13/systemd installer integration. The paired live pinned-NATS integration [#49918931865](https://github.com/gitarman94/Euryphos/actions/runs/49918931865) also passed. The duplicate PR-triggered Go run [#49918931866](https://github.com/gitarman94/Euryphos/actions/runs/49918931866) was cancelled; the exact same head's push validation passed.

The stacked prerequisite PR #190 also had a newly discovered compile blocker: eight Setup CRL audit call sites still expected a receipt-plus-error return after the helper contract became error-only, and the initial-CRL bootstrap file retained an unused `net/http` import. Commits `d9e992b89f920463aa95bad7905615359771e510` and `d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e` corrected the call sites/import without changing the audit or CRL security flow. Exact-head push validation [#49931609398](https://github.com/gitarman94/Euryphos/actions/runs/49931609398) passed all three jobs (Go tests/vet/builds and installer/security checks, OpenSSH 10.6p1 hybrid/composite interoperability, and supply-chain/license/vulnerability scan); paired live pinned-NATS [#49931618517](https://github.com/gitarman94/Euryphos/actions/runs/49931618517) passed. PR-triggered validation [#49931618533](https://github.com/gitarman94/Euryphos/actions/runs/49931618533) also completed successfully: Go tests/vet, installer/platform/SELinux checks, package and provenance gates, Server/PKI/Setup builds, ML-DSA browser trust lifecycle, Setup cross-compilation and artifact upload all passed.

The production integration exercised the complete pinned Setup-over-verified-SSH first-install: Master + SQLite + staged NATS, Setup-managed offline CA/intermediate/service issuance, signed initial CRL #1 bootstrap and independent protected-inventory/hash verification, fingerprint-confirmed NATS/Master mTLS activation, readiness and first-admin gating. It also passed activation failure/lost-response/helper-interruption recovery, live TCP SSH-session loss detection, durable `needs_inspection`, active-installer inspection blocking, exact approved-host-key reconnect and read-only clean recovery. These results are privileged Debian 13/systemd **container CI**, not full-system host qualification.

## Current repository state

- PR #192 remains open/draft and stacked on PR #190; it is not merged or authorized for operator/production execution.
- The previous outstanding source/CI blocker (SSH transport-loss detection and active-installer recovery guard) passed on validated source/test head `ae9134c0`. No further P0-A implementation blocker is identified by the current CI evidence.
- PR #190 remains a prerequisite for the stack. Its compile blocker is fixed and exact-head push CI is green, but PR #190 remains draft pending independent maintainer review. PR #192's base snapshot still points to the earlier #190 head `5bf9254`; synchronize/rebase #192 onto the accepted #190 head before review/merge. Do not merge or advance the dependent work independently of its review/acceptance.
- The qualification runbook remains DRAFT. Independent maintainer review and explicit runbook approval are still required before owner-workstation or disposable-host execution.
- Hosted CI results do not establish full-system systemd/SELinux-Enforcing, reboot, native distro lifecycle or owner-workstation trust qualification.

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



## Installer implementation status — 2026-12-16

P0-A's automated implementation checkpoint is green on validated source/test head `ae9134c0b49a451d6cf3d5429f6e06909b2047ec` (later #192 commits are documentation-only): [exact-head push CI #49918920369](https://github.com/gitarman94/Euryphos/actions/runs/49918920369) and [live pinned-NATS integration #49918931865](https://github.com/gitarman94/Euryphos/actions/runs/49918931865). The normal first-install, CRL bootstrap, NATS/Master readiness, durable activation recovery, actual TCP SSH loss and exact-host read-only recovery assertions passed in the privileged Debian 13/systemd container job. Keep the host/review gates above open.
