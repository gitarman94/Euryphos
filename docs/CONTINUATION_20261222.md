# Transfer continuation — 2026-12-22

> **Historical snapshot, not live status.** This document preserves the transfer-time reconciliation. Current GitHub handoffs, backlog, PRs, issues and exact-head CI supersede every historical state below. The transferred implementation is preserved in Agent PRs [#93](https://github.com/gitarman94/Euryphos-Agent/pull/93) and [#94](https://github.com/gitarman94/Euryphos-Agent/pull/94); the cross-repository summary is [TRANSFER_RECONCILIATION_20261222.md](TRANSFER_RECONCILIATION_20261222.md).

## Transfer integrity and boundaries

The supplied ZIP's SHA-256 manifest verified 189/189 entries. The archive contained separate patches, raw source snapshots, validation records, duplicate working trees and local Git metadata. Machine-specific Windows paths and duplicate Git metadata were intentionally excluded from this public snapshot. No credentials/private keys were included in the published continuation. CRLF-only churn is not a source implementation change.

Historical main heads at transfer: Server `3afa20d6990912974ea238c84631ff9496ef8629`; Agent `23658c320f33d19acd055c323b9b533d9aa73e99`.

Historical candidate heads:
- Server #196 `b75e6b7413416cd3cdb7975ab573b32c35330bf3`; Agent #89 `36be92b7a42921eb3aa1e2a230e53aaaf18a06af`.
- Server #197 `3997625ae059817fc6aa6c8944d90c77be50994a`, stacked on #196.
- Agent #87 `4e5dbd6a35e71d60ac8c928ad1b9d134d390c26e`.
- Server documentation #195 and Agent documentation were in draft review at transfer.

## Original separately scoped Agent patches

Both original patches are preserved in Agent PR #94:

- Runtime patch: `agent-runtime.patch`, SHA-256 `133bc10a5821fe12ce94d1a51439737a58da5af4b1e0db96183009b6a9a9786c`. It includes Windows opened-handle owner/DACL checks, Unix CA-file writable-bit rejection, missing state-key no-mutation checks and corresponding tests.
- Heartbeat patch: `agent-heartbeat.patch`, SHA-256 `e4b61c85b07222b53ca83eff9b5150f00bd22a7b496de85b0ff6d69fd34861a0`. It replaces a fixed sleep with a bounded wait for delivered device/claim heartbeats, checks sequence and no-HTTPS behavior, and joins the worker. It is test-only.

The current implementation review surfaces are Agent #90 (broker CA permissions) and #91 (heartbeat). Agent #87 is the transport-retirement overlap that must be reviewed before integration. Do not overlay the archived patches blindly on current heads.

## Transfer validation results and limits

Go 1.27.5, native Windows/amd64, readonly/offline modules:

| Candidate | Focused/full/vet result | Heartbeat x100 |
|---|---|---|
| Runtime-only on #89 | Focused/vet passed; full suite had 270 passes and one existing heartbeat sequence failure | Not run in this candidate |
| Heartbeat-only on #89 | Five broker-CA/TLS/missing-key assertion failures; vet passed | 100/100 passed |
| Combined runtime + heartbeat on #89 | Focused/full/vet passed; full suite 271 passes, 36 skips | 100/100 passed |
| Both patches over #87 fixture | Focused/full/vet passed; full suite 236 passes, 30 skips | 100/100 passed |

The skipped Windows cases are platform/fixture-dependent certificate, renewal, CRL, mTLS and pinned-NATS scenarios; they are not passes. Linux vet and test-binary cross-compilation in those Windows-only copies are not native Linux execution. Separately, the Agent-specific handoff now preserved in Agent PR #94 records four native Linux amd64 Go 1.27.5 fixture runs: baseline [#51093120057](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093120057), runtime-only [#51093165572](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093165572), heartbeat-only [#51093184086](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093184086), and combined [#51093203723](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093203723). The transfer handoff reports focused/full/vet and heartbeat x100 passing for each. It also records a checksum-pinned combined Agent package candidate run [#51093424009](https://github.com/gitarman94/Euryphos/actions/runs/51093424009), artifact [17562116450](https://github.com/gitarman94/Euryphos/actions/runs/51093424009/artifacts/17562116450), with Server lifecycle/rotation and both Agent pinned-NATS tests passing without live-run skips against NATS 2.15.3. This is unsigned diagnostic candidate evidence, not an approved release, installed-host acceptance, Windows device-mTLS parity or independent review. Verify exact source/archive/tar hashes before reuse. The opened-handle regression passed; a path-based-inspection overlay failed the opposite-trust cases as intended. The source tree was unchanged during the recorded checks.

Agent PR #94 preserves the structured audit JSON, result summaries, per-run SHA-256 evidence manifests and sanitized source hashes.

## Scanner diagnostic work

The unpublished scanner diagnostic implementation is now in Agent PR #93, stacked on Agent #86. It preserves candidate scanner output outside the source tree, refuses stale/populated output paths, captures per-platform module/package/scanner failures and interruption results, and leaves the Syft/Grant policy unchanged.

The first exact-head scanner run failed because dependency-module upstream tests were included under `-mod=readonly`, causing `go-licenses` to request go.mod updates. The script was corrected to scan the Agent's own tests separately from dependency-module packages. The latest correction is pending exact-head CI at the time of this snapshot. The strict DEC-086 Syft/Grant scans still have 11 denied scanner dependencies (10 MPL-2.0 and one BSD-2-Clause-Views); no policy exception or ignore is introduced.

## Sections 3–10 — proposed work, not implemented

3. Reconcile Master negotiated-TLS verification and safe diagnostics with Server #185.
4. Reconcile the Agent counterpart with Agent #81 while preserving CA permission hardening.
5. Add pinned-broker connect/reconnect/restart positives and profile/identity rejection negatives.
6. Validate CRL, renewal, rotation, receipt and restart compatibility against the exact Server/Agent pair.
7. Continue Server #194 legacy HTTP device-route/listener retirement while preserving shared NATS handlers and fixtures.
8. Implement protected, restartable Server legacy-configuration retirement and recovery tests.
9. Continue Agent #87 HTTP compatibility retirement while preserving heartbeat/runtime/CRL coverage.
10. Complete installer migration, transport guards and packaged exact-pair integration validation.

Important ordering note from the transfer: NATS client reconnect behavior restores subscriptions and flushes pending messages before reconnect callbacks. Profile, identity and CRL enforcement must stay at the TLS handshake boundary; callback logging or rejection alone is insufficient. This is not evidence that current strict TLS configuration fails.

## Current continuation priority

The first item in Server [IMPLEMENTATION_BACKLOG.md](IMPLEMENTATION_BACKLOG.md) is validation of Agent #93 and the archived #94 patches before integration. Required proof includes exact-head CI, native Linux focused/full/vet, heartbeat x100, #87/#89 overlap reconciliation, checksum-pinned NATS package tests with required live cases executing without skips, and independent Windows owner/DACL/source review.

Owner W1/W2 → full Debian 13/systemd/SELinux-Enforcing Server #22 → separate-host Agent #53 remains a separate host-qualification chain. W2 is an unapproved review draft, not an executed procedure. DEC-086 remains unresolved; Gate 0 remains OPEN and Gate 1 BLOCKED. The operator runbook remains DRAFT.
