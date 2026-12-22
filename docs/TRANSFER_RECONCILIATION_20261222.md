# ZIP reconciliation and preserved work — 2026-12-22

**Purpose:** Record the substantive work from the supplied transfer archive that is now preserved in GitHub, identify exact validation gaps, and carry the unimplemented continuation sections forward without treating them as completed. This is a transfer snapshot; live GitHub state and exact PR heads supersede historical state values.

## Current GitHub preservation locations

- Agent [PR #93](https://github.com/gitarman94/Euryphos-Agent/pull/93): scanner-diagnostic completeness changes, stacked on Agent #86. It contains the non-destructive output isolation, fail-closed result retention, cross-target status tracking and failure-injection test harness.
- Agent [PR #94](https://github.com/gitarman94/Euryphos-Agent/pull/94): original separate runtime and heartbeat patches, reconciliation notes, structured validation audits, results and source/evidence hashes. It is documentation/evidence only; it does not reapply archived code.
- Agent [PR #90](https://github.com/gitarman94/Euryphos-Agent/pull/90): current broker CA owner/DACL hardening implementation.
- Agent [PR #91](https://github.com/gitarman94/Euryphos-Agent/pull/91): current deterministic heartbeat delivery regression.
- Agent [PR #87](https://github.com/gitarman94/Euryphos-Agent/pull/87): legacy HTTP compatibility retirement; review the overlap before integrating any archived patch.
- Server [PR #195](https://github.com/gitarman94/Euryphos/pull/195): synchronized handoff/backlog/alpha documentation, including this reconciliation and the W2 review draft.
- Server [PR #196](https://github.com/gitarman94/Euryphos/pull/196) + Agent #89: current CRL consumer regression pair.
- Server [PR #197](https://github.com/gitarman94/Euryphos/pull/197): CRL write serialization and revoked-Master new-session test, stacked on #196.

## Runtime and heartbeat patches

The original patches are retained separately at Agent PR #94:
- `agent-runtime.patch`, SHA-256 `133bc10a5821fe12ce94d1a51439737a58da5af4b1e0db96183009b6a9a9786c`.
- `agent-heartbeat.patch`, SHA-256 `e4b61c85b07222b53ca83eff9b5150f00bd22a7b496de85b0ff6d69fd34861a0`.

The runtime patch records opened-handle security descriptor validation, trusted ownership, Windows DACL negative cases, Unix writable-bit checks and missing-state-key no-mutation tests. The heartbeat patch replaces a fixed sleep with a bounded wait for delivered device/claim heartbeats, verifies progression/no HTTPS, and joins the worker. These are earlier scoped patch versions; compare against current #90/#91 and #87/#89 rather than overlaying them blindly.

## Transfer validation facts and limits

- Runtime-only Windows candidate: focused tests/vet passed; full suite had 270 passes and one existing heartbeat sequence failure.
- Heartbeat-only Windows candidate: heartbeat x100 passed 100/100, but focused/full checks retained five broker-CA/TLS and missing-state-key failures.
- Combined #89 and #87-overlap candidates: full Windows suites passed (271 and 236 passes respectively); each heartbeat x100 passed 100/100.
- The combined and overlap full suites still had 36 and 30 fixture/platform skips respectively. The JSON audit retains the exact skip names. Skips are not passes.
- The Server-side Windows transfer audit and its Linux-target vet/test-binary cross-compilation are distinct from additional native Linux Agent fixture runs recorded in the Agent-specific handoff; do not treat cross-compilation as execution or conflate platform results.
- The opened-handle regression passed. A path-based-inspection negative overlay failed as intended.
- The Agent-specific handoff preserved in [Agent #94](https://github.com/gitarman94/Euryphos-Agent/pull/94) records four native Linux/amd64 Go 1.27.5 fixture runs: baseline [#51093120057](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093120057), runtime-only [#51093165572](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093165572), heartbeat-only [#51093184086](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093184086), and combined [#51093203723](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51093203723). These record focused/full/vet and heartbeat x100 passing for each exact fixture.
- A checksum-pinned combined Agent package candidate run [#51093424009](https://github.com/gitarman94/Euryphos/actions/runs/51093424009), artifact [17562116450](https://github.com/gitarman94/Euryphos/actions/runs/51093424009/artifacts/17562116450), records Server lifecycle/rotation and both Agent pinned-NATS tests passing without live-run skips against NATS 2.15.3. It is unsigned diagnostic output, not a policy-approved release or A1 package. Verify source/archive/tar hashes before reuse.
- The scanner diagnostics' local shell/Python test harnesses passed. The actual pinned Go 1.27.5 scanner run was not completed in the offline local environment; GitHub exact-head CI and a complete scanner evaluation remain required. DEC-086 remains unchanged and blocking.

See Agent PR #94 for the structured Windows audit, exact patches, source/evidence hash summaries and Agent-specific transfer handoff. Machine-specific absolute paths were redacted. The raw per-test event streams, full stdout/stderr logs, original live-state JSON records and PowerShell validation tools are not all uploaded as individual GitHub files yet; this is a selected evidence subset, not a byte-for-byte copy of the full transfer archive. Duplicate Git metadata and line-ending-only rewrites are not product source changes.

## Remaining continuation sections from the transfer handoff

These sections were proposals, not completed implementation:

3. Reconcile Server Master negotiated-TLS verification and safe diagnostics with Server #185.
4. Reconcile the Agent counterpart with Agent #81, retaining broker CA ownership/DACL validation.
5. Add pinned-broker connect/reconnect/restart positives and TLS-profile/identity rejection negatives.
6. Validate CRL, renewal, rotation, receipt and restart compatibility against the exact Server/Agent source pair.
7. Continue Server #194 legacy HTTP device-route/listener retirement while preserving shared NATS support and fixtures.
8. Implement protected, restartable Server legacy-configuration retirement with recovery tests.
9. Continue Agent #87 HTTP compatibility retirement without removing heartbeat/runtime/CRL coverage.
10. Complete installer migration, transport guards and exact-pair packaged integration validation.

## Ordered validation gate

The first task in the Server implementation backlog is now validation of PR #93 and the archived #94 runtime/heartbeat patches, before integration. Required proof includes exact-head CI, native Linux focused/full/vet runs, heartbeat repetition, exact #87/#89 overlap review, pinned-NATS packaged tests with no required skips, and independent Windows owner/DACL/source review. DEC-086 policy cannot be weakened.

Owner workstation W1/W2 → full disposable Debian 13/systemd/SELinux-Enforcing Server #22 → separate-host Agent #53 remains a distinct host-qualification chain. The W2 procedure remains a review draft only. Gate 0 is OPEN; Gate 1 is BLOCKED.


See [PRESERVATION-GAP-REGISTER.md](reconciliation/2026-12-22/PRESERVATION-GAP-REGISTER.md) for an exact manifest-level accounting of what is committed and what remains absent from GitHub.
