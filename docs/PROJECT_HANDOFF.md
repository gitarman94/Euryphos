# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-17  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Maturity:** early development; not production-ready.

## Source of truth

- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): approved requirements, dependency order and active work.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact TLS/SSH policy, source inventory and PQC gates.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): detailed host qualification procedure; DRAFT, not authorized for owner or production execution.
- Server PR #192 and its CI runs: implementation and current automated evidence. GitHub issues own their individual acceptance criteria.

## Immediate priority — P0-A installer qualification and host gates

**Active implementation:** [Server PR #192](https://github.com/gitarman94/Euryphos/pull/192), branch `p0a-installer-serialization`, stacked on prerequisite PR #190.  
**Prior fully validated code/test head:** `84e7f45f43b3d92cd995f180544cc07f8197669e`.  
**Post-mutation recovery code/test change:** `a058e956a2e1af40a5df4d5e98f7deae8ad0b4b2`.  
**Exact-head PR workflow:** [Go validation #50130973579](https://github.com/gitarman94/Euryphos/actions/runs/50130973579) — passed, including Debian 13/systemd Setup-over-verified-SSH crash recovery; [paired NATS #50130973648](https://github.com/gitarman94/Euryphos/actions/runs/50130973648) — passed. Setup-over-SSH artifact [17153320922](https://github.com/gitarman94/Euryphos/actions/runs/50130973579/artifacts/17153320922) contains the post-mutation kill/relaunch/reconciliation result.  
**Push workflow:** [#50130965247](https://github.com/gitarman94/Euryphos/actions/runs/50130965247) attempt 1 failed in the separate SSH-loss read-only inspection scenario (HTTP 502 while a remote bootstrap script remained active) and supply-chain job. Its Setup-over-SSH artifact [17152262834](https://github.com/gitarman94/Euryphos/actions/runs/50130965247/artifacts/17152262834) also confirms the post-mutation CRL recovery test passed. Failed-jobs-only attempt 2 is in progress; do not treat the full push matrix as green until it completes.  
**Tested PR head:** `540a89fdb2e6f9d8bd9274c6d489786c1187df51` (code/test change `a058e956a2e1af40a5df4d5e98f7deae8ad0b4b2`). **Base:** PR #190 head `d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e`. PR #192 remains draft/open and unmerged; neither stacked PR is merged.

### Initial-CRL audit and Setup process-restart recovery

The exceptional missing-initial-CRL path has a durable, versioned Setup journal with operation/deployment identity, exact SSH target/account/port and approved host-key fingerprint, timestamps and audit events only. It contains no bearer capability. POSIX journal publication uses file sync, atomic rename and directory sync. Windows uses explicit `MoveFileEx(MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH)`; this is implementation/cross-compile coverage, not native Windows runtime qualification.

After Setup restarts, it reloads the audit journal, reconnects over verified SSH to the same approved key, and obtains a fresh root-helper proof for the same operation/target/fingerprint. The old proof digest/token is invalidated. Master reauthorizes only the exact existing operation, preserving its original creation time; exact receipt replay is idempotent. A replay-only capability after administrator creation is restricted to exact existing duplicate receipts and cannot add another phase. Journal event immutability and Master receipt-row/payload identity are regression-tested.

The follow-up test kills Setup after the real CRL helper durably creates CRL #1 but before Setup persists or submits its result receipt. On relaunch, Setup reloads the non-secret journal, reconnects to the same approved SSH peer and reauthorizes the original operation with a fresh root-helper proof. It detects the already-current empty CRL #1 and submits a direct `reconciled` receipt under the original operation. The exact-head PR Debian 13/systemd Setup-over-SSH integration passed in [#50130973579](https://github.com/gitarman94/Euryphos/actions/runs/50130973579), retained artifact [17153320922](https://github.com/gitarman94/Euryphos/actions/runs/50130973579/artifacts/17153320922). The push-triggered Setup-over-SSH artifact [17152262834](https://github.com/gitarman94/Euryphos/actions/runs/50130965247/artifacts/17152262834) also passed this scenario. The separate push SSH-loss inspection assertion is under failed-jobs-only rerun; that is not the CRL recovery regression.

After relaunch, the normal Setup operation journal marks the previously installed operation `interrupted`; Setup leaves `a.installed=false` until the operator invokes the UI's existing **Inspect first-install outcome** action. The integration invokes the same `POST /api/inspect-initial-install` endpoint, which performs read-only exact-host/fingerprint, manifest, release, active Master, HTTPS health and SQLite integrity checks before restoring installed state. Only after this state restoration does Setup continue to NATS readiness and first-administrator creation.

### Exact-head post-mutation recovery — passed in hosted PR CI; push retry in progress

The current PR workflow [#50130973579](https://github.com/gitarman94/Euryphos/actions/runs/50130973579) passed all jobs at tested PR head `540a89fdb2e6f9d8bd9274c6d489786c1187df51`, including the Debian 13/systemd Setup-over-SSH integration; paired NATS [#50130973648](https://github.com/gitarman94/Euryphos/actions/runs/50130973648) passed. The retained Setup-over-SSH artifact [17153320922](https://github.com/gitarman94/Euryphos/actions/runs/50130973579/artifacts/17153320922) confirms Setup was killed after the real CRL helper wrote CRL #1 and before the result receipt. The restarted process reconnected to the exact approved SSH host key, passed the explicit read-only initial-install inspection before restoring installed state, verified the existing empty CRL #1, rotated to a fresh same-operation root-helper proof, submitted exactly one `reconciled` receipt under the original operation, and verified the durable completed journal and central start/reconciled receipt pair.

The push Setup-over-SSH artifact [17152262834](https://github.com/gitarman94/Euryphos/actions/runs/50130965247/artifacts/17152262834) also passed this specific scenario. The first push attempt of [#50130965247](https://github.com/gitarman94/Euryphos/actions/runs/50130965247) failed only in the separate live SSH-loss inspection step (HTTP 502 while a remote bootstrap process was active) and supply-chain job. Failed-jobs-only rerun attempt 2 is in progress. Do not mark push validation fully green until that retry finishes and its artifacts are checked.

This is privileged hosted Debian 13/systemd container evidence only. It does not satisfy #22 full-system VM/bare-metal, SELinux Enforcing, real reboot/rollback/recovery, owner-workstation or independent-review acceptance. Keep #22 open and #53 blocked.

### Prior exact-head automated validation passed — 2026-12-17

Validated docs-synchronized head `51b6183cac9cfab7a8520848475abe3ca64acfac` (code/test head `84e7f45f`):

- Push Go validation [#50126912073](https://github.com/gitarman94/Euryphos/actions/runs/50126912073) — passed.
- PR Go validation [#50126926382](https://github.com/gitarman94/Euryphos/actions/runs/50126926382) — passed.
- Paired live NATS integration [#50126926330](https://github.com/gitarman94/Euryphos/actions/runs/50126926330) — passed.
- Both Go workflows passed Go tests/vet, Linux release packaging, Server/PKI/Setup builds, Chromium/ML-DSA browser trust lifecycle, Setup cross-compilation, installer/deployment/systemd/SELinux fixture guards, supply-chain/SBOM/license/vulnerability checks, OpenSSH hybrid/composite interoperability and all seven Debian/RHEL/Rocky/Alma minimal-image prerequisite jobs.
- The production installer direct Debian 13/systemd transaction passed and verified Master + local SQLite + mandatory NATS, protected identities/files, deployment manifest, signed initial CRL, exact-fingerprint NATS activation and authorized Master mTLS readiness.
- The real pinned Setup-over-hybrid/composite-SSH workflow passed. It verified Setup kill/relaunch after the initial-CRL audit start, same approved SSH key reconnect, fresh root-helper proof rotation, same-operation audit reconciliation, CRL #1 readback, explicit read-only installation inspection after the operation journal marked the install interrupted, NATS/Master activation recovery, and exactly one first administrator only after NATS and Master mTLS readiness.
- The separate live SSH transport-loss workflow passed: Setup detected a dropped SSH session during installer execution, blocked blind retry, reconnected only to the exact approved host key, then completed exact-host read-only inspection and classified the still-clean target without replaying installation.
- Retained push artifacts: direct installer [17151405158](https://github.com/gitarman94/Euryphos/actions/runs/50126912073/artifacts/17151405158), Setup-over-SSH [17150476859](https://github.com/gitarman94/Euryphos/actions/runs/50126912073/artifacts/17150476859), SSH-loss recovery [17149054671](https://github.com/gitarman94/Euryphos/actions/runs/50126912073/artifacts/17149054671), supply-chain [17150147178](https://github.com/gitarman94/Euryphos/actions/runs/50126912073/artifacts/17150147178).
- Retained PR artifacts: direct installer [17150541506](https://github.com/gitarman94/Euryphos/actions/runs/50126926382/artifacts/17150541506), Setup-over-SSH [17148619931](https://github.com/gitarman94/Euryphos/actions/runs/50126926382/artifacts/17148619931), SSH-loss recovery [17149114675](https://github.com/gitarman94/Euryphos/actions/runs/50126926382/artifacts/17149114675), supply-chain [17148958964](https://github.com/gitarman94/Euryphos/actions/runs/50126926382/artifacts/17148958964).

### Remaining acceptance gates — not satisfied by hosted CI

- Independent maintainer review of PR #190 and stacked PR #192, including installer lock semantics, SSH/PKI boundaries, root-proof rotation, journal tamper/replay behavior and operator recovery.
- Explicit approval of the DRAFT installer operator runbook.
- Owner-workstation browser trust import/removal, fingerprint verification, Setup restart/reconnect and journal behavior on the intended workstation OS.
- Server issue #22 full disposable Debian 13/systemd VM or bare-metal qualification with SELinux Enforcing, real installed services/accounts/protected files, activation failure/rollback/interruption and an actual reboot/recovery cycle. The privileged Debian container is not a host, SELinux or reboot qualification.
- Only after #22 passes, proceed to Agent enrollment #53. Agent remains SSH-free; no Agent HTTPS fallback or SSH credentials/trust may be added.
- Keep PQC Gate 0 open and Gate 1 blocked until their separate inventory, owner-disposition, trust, downgrade-rejection and installed-host acceptance criteria pass.
- No native Windows runtime, full-system VM/bare-metal, SELinux-Enforcing, actual reboot, owner-workstation or production-readiness claim is made.

### Dependency order

1. Independent review of PR #190/#192 and explicit approval of the DRAFT operator runbook.
2. Owner-workstation browser trust and Setup restart/reconnect qualification.
3. Server #22 full-system Debian 13/systemd/SELinux-Enforcing activation/recovery qualification, including actual reboot.
4. Agent #53 external NATS-only WSS/TCP 443 enrollment, only after #22 passes.
5. PQC Gate 0 closure and Gate 1 proof remain separate mandatory gates; preserve no-downgrade/no-classical-fallback.
6. #173 legacy Agent URL/HTTP retirement, #107 CRL policy/host gates and #171 distributed topology remain separate downstream tasks.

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
