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
**Post-mutation CRL recovery code/test change:** `a058e956a2e1af40a5df4d5e98f7deae8ad0b4b2`; its exact-head PR integration passed on tested head `540a89fdb2e6f9d8bd9274c6d489786c1187df51` in [#50130973579](https://github.com/gitarman94/Euryphos/actions/runs/50130973579), with paired NATS [#50130973648](https://github.com/gitarman94/Euryphos/actions/runs/50130973648). Setup-over-SSH artifact [17153320922](https://github.com/gitarman94/Euryphos/actions/runs/50130973579/artifacts/17153320922) confirms the post-mutation kill/restart/reconciliation result.  
**SSH-loss test-harness correction:** test-only commit `6654fb1f570ad635243c178802e2a1a97052162d` fixes the stale expected HTTP 502 text in `scripts/test-setup-first-install-over-ssh.sh`; production fail-closed code is unchanged. The corrected harness waits for the target-side installer process to exit (bounded at 600 seconds), then retries read-only inspection.  
**Current exact-head results:** push Go [#50135174865](https://github.com/gitarman94/Euryphos/actions/runs/50135174865) and PR Go [#50135184235](https://github.com/gitarman94/Euryphos/actions/runs/50135184235) each passed all 11 jobs; paired live Agent/NATS integration [#50135184197](https://github.com/gitarman94/Euryphos/actions/runs/50135184197) passed.  
**Retained evidence:** push direct-install [17154301181](https://github.com/gitarman94/Euryphos/actions/runs/50135174865/artifacts/17154301181), Setup-over-SSH [17154940856](https://github.com/gitarman94/Euryphos/actions/runs/50135174865/artifacts/17154940856), SSH-loss [17154606268](https://github.com/gitarman94/Euryphos/actions/runs/50135174865/artifacts/17154606268); PR direct-install [17155246225](https://github.com/gitarman94/Euryphos/actions/runs/50135184235/artifacts/17155246225), Setup-over-SSH [17155355508](https://github.com/gitarman94/Euryphos/actions/runs/50135184235/artifacts/17155355508), SSH-loss [17153937408](https://github.com/gitarman94/Euryphos/actions/runs/50135184235/artifacts/17153937408).  
**Latest code/test revision with completed exact-head CI:** `d42bdca51650ea5c36f4ef2473eb8282226a26bc`. The documentation evidence synchronization was committed separately as `a76430396cf70aca34b122ecd9c78a3d4167413c`; it changes documentation only. **Base:** PR #190 head `d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e`. PR #192 remains draft/open and unmerged; PR #190 also remains draft/open and unmerged.

### Initial-CRL audit and Setup process-restart recovery

The exceptional missing-initial-CRL path has a durable, versioned Setup journal with operation/deployment identity, exact SSH target/account/port and approved host-key fingerprint, timestamps and audit events only. It contains no bearer capability. POSIX journal publication uses file sync, atomic rename and directory sync. Windows uses explicit `MoveFileEx(MOVEFILE_REPLACE_EXISTING | MOVEFILE_WRITE_THROUGH)`; this is implementation/cross-compile coverage, not native Windows runtime qualification.

After Setup restarts, it reloads the audit journal, reconnects over verified SSH to the same approved key, and obtains a fresh root-helper proof for the same operation/target/fingerprint. The old proof digest/token is invalidated. Master reauthorizes only the exact existing operation, preserving its original creation time; exact receipt replay is idempotent. A replay-only capability after administrator creation is restricted to exact existing duplicate receipts and cannot add another phase. Journal event immutability and Master receipt-row/payload identity are regression-tested.

The follow-up test kills Setup after the real CRL helper durably creates CRL #1 but before Setup persists or submits its result receipt. On relaunch, Setup reloads the non-secret journal, reconnects to the same approved SSH peer and reauthorizes the original operation with a fresh root-helper proof. It detects the already-current empty CRL #1 and submits a direct `reconciled` receipt under the original operation. The exact-head PR Debian 13/systemd Setup-over-SSH integration passed in [#50130973579](https://github.com/gitarman94/Euryphos/actions/runs/50130973579), retained artifact [17153320922](https://github.com/gitarman94/Euryphos/actions/runs/50130973579/artifacts/17153320922). The push-triggered Setup-over-SSH artifact [17152262834](https://github.com/gitarman94/Euryphos/actions/runs/50130965247/artifacts/17152262834) also passed this scenario. The separate SSH-loss harness matcher defect was corrected and subsequently passed in the current-head workflows recorded below; it is independent of this CRL result.

After relaunch, the normal Setup operation journal marks the previously installed operation `interrupted`; Setup leaves `a.installed=false` until the operator invokes the UI's existing **Inspect first-install outcome** action. The integration invokes the same `POST /api/inspect-initial-install` endpoint, which performs read-only exact-host/fingerprint, manifest, release, active Master, HTTPS health and SQLite integrity checks before restoring installed state. Only after this state restoration does Setup continue to NATS readiness and first-administrator creation.

### Post-mutation CRL recovery — passed in hosted CI on the prior tested head

PR Go [#50130973579](https://github.com/gitarman94/Euryphos/actions/runs/50130973579) passed all jobs at tested head `540a89fdb2e6f9d8bd9274c6d489786c1187df51`, paired NATS [#50130973648](https://github.com/gitarman94/Euryphos/actions/runs/50130973648) passed, and Setup-over-SSH artifact [17153320922](https://github.com/gitarman94/Euryphos/actions/runs/50130973579/artifacts/17153320922) confirms the real helper wrote CRL #1 before Setup was killed. Restart reconnected to the exact approved SSH host key, performed read-only installed-state inspection, used a fresh same-operation root-helper proof, reconciled CRL #1 under the original operation, and verified the completed local journal and single central start/reconciled pair. The push Setup-over-SSH artifact [17152262834](https://github.com/gitarman94/Euryphos/actions/runs/50130965247/artifacts/17152262834) also passed this specific scenario.

### SSH-loss harness correction — passed in current-head hosted CI

The earlier push failure [#50130965247](https://github.com/gitarman94/Euryphos/actions/runs/50130965247) was a test-harness predicate mismatch: the harness searched for `installer process is still active`, while the production guard correctly returned HTTP 502 with `Setup bootstrap script process is still active`. Test-only commit `6654fb1f570ad635243c178802e2a1a97052162d` corrected the expected phrase; the production inspection guard and recovery behavior were not weakened.

On current PR #192 head `d42bdca51650ea5c36f4ef2473eb8282226a26bc`:
- Push Go workflow [#50135174865](https://github.com/gitarman94/Euryphos/actions/runs/50135174865) passed all 11 jobs.
- PR Go workflow [#50135184235](https://github.com/gitarman94/Euryphos/actions/runs/50135184235) passed all 11 jobs.
- Paired live Agent/NATS integration [#50135184197](https://github.com/gitarman94/Euryphos/actions/runs/50135184197) passed.
- PR SSH-loss artifact [17153937408](https://github.com/gitarman94/Euryphos/actions/runs/50135184235/artifacts/17153937408) records the first read-only inspection being refused while the remote installer was still active; the harness then waited for that process to exit under the bounded 600-second limit, retried read-only inspection, reconnected to the exact approved host fingerprint, and completed with `disposition=clean`.
- Push SSH-loss artifact [17154606268](https://github.com/gitarman94/Euryphos/actions/runs/50135174865/artifacts/17154606268) independently confirms the TCP reset, durable retry quarantine, exact-host reconnect and successful read-only inspection. It does not log the intermediate active-installer refusal branch; the PR artifact is the direct evidence for that branch.

This closes the corrected SSH-loss test-harness checkpoint at the **hosted privileged Debian 13/systemd container CI level only**. It does not close P0-A or issue #22. Independent maintainer review of PRs #190/#192, explicit approval of the DRAFT runbook, owner-workstation trust import/removal and Setup restart/reconnect, and full-system Debian 13/systemd VM or bare-metal qualification under SELinux Enforcing with failure/rollback/interruption and actual reboot/recovery remain pending. PRs remain draft/open. Agent #53 remains blocked by #22.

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

## 2026-12-17 Setup bearer-storage hardening — exact-head validation pending

The current code/test change at `5c671a86f97c0fcb9865ba309924a0bbe5a5d483` hardens the scoped Master HTTPS bearer transport. Before writing the bearer received over verified SSH stdin, Setup now verifies that `/dev/shm` is a real directory (not a symlink), that its filesystem type is `tmpfs`, and that the directory is root-owned. Failure to verify any condition fails closed. The one-operation curl authorization file remains mode `0600`, is removed by the shared cleanup trap, and the bearer remains absent from the remote shell command and curl process arguments. Regression checks assert the tmpfs, path-type and owner guards.

Exact-head validation for this change is pending; do not count earlier CI as validation of this revision:
- Push Go validation [#50172516755](https://github.com/gitarman94/Euryphos/actions/runs/50172516755).
- PR Go validation [#50172521273](https://github.com/gitarman94/Euryphos/actions/runs/50172521273).
- Paired live Agent/NATS integration [#50172521501](https://github.com/gitarman94/Euryphos/actions/runs/50172521501).

The change does not alter deployment topology, TLS policy, SSH scope, Agent behavior or acceptance criteria. PR #192 remains draft/open and unmerged. Independent review of #190/#192, explicit runbook approval, owner-workstation trust/reconnect qualification, and #22 full-system Debian 13/systemd/SELinux-Enforcing VM or bare-metal qualification with failure/rollback/interruption and actual reboot/recovery remain outstanding. Agent #53 remains blocked by #22.
