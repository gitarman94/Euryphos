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


## Post-snapshot verification — 2026-12-23

This addendum supersedes only the historical scanner and validation status above; the dated transfer records remain preserved as historical evidence.

- Agent #93 current head is `1a266788ced90b1b5cb2d8943cf0ffab04aefc1e`. Exact-head run [#51300558385](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51300558385) passed `validate` and `windows-process-tree`; `supply-chain` failed. The fail-closed reporting harness passes after two test-only fixes. The pinned go-licenses candidate scan still fails for all three target platforms because dependency-module scans request go.mod updates under `-mod=readonly`, and Agent first-party license discovery has unresolved packages. The authoritative Syft/Grant DEC-086 gate still denies 11 scanner dependencies (10 MPL-2.0, one BSD-2-Clause-Views). Reports are retained as [go-licenses artifact #17649336354](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51300558385/artifacts/17649336354) and [supply-chain artifact #17648467884](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51300558385/artifacts/17648467884). No dependency/policy/allowlist/ignore change was made.
- The four native Linux Agent runs cited above were retrieved and their 51-entry evidence manifests verified 51/51. They cover baseline, #90-only, #91-only and #90+#91 combined on Agent main base `23658c320f33d19acd055c323b9b533d9aa73e99`; focused tests, full `go test ./...`, heartbeat x100 and vet all exited 0. Their source blobs match the current #90/#91 PR heads. They do not cover the #87 overlap.
- The Server/Agent package run [#51093424009](https://github.com/gitarman94/Euryphos/actions/runs/51093424009), artifact [#17562116450](https://github.com/gitarman94/Euryphos/actions/runs/51093424009/artifacts/17562116450), was downloaded and verified: outer SHA-256 `a915efce1d924a64a1e8da3197f510370fc532e2ac34d11eb0a4163b6f471df8`, evidence manifest 79/79, package checksums and inner Agent tar checksum match, and the pinned NATS v2.15.3 archive is valid. Agent bootstrap/Force Cancel and Server CRL rotation/end-to-end paired tests passed with all commands exit 0 and no live-run skips. Artifact says unsigned diagnostic-only and `acceptedPackage:false`.
- Current Agent #90 head `0239653895c11f421901c11c08808fcabdbb7b10` has green exact-head PR Go/Windows/supply-chain and actionlint runs [#51196476005](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51196476005) and [#51196475897](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51196475897). Current #91 head `2ca9699a8e3e366b83e9edf4344bf9473f26029b` has green exact-head PR/push validation [#51132825992](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51132825992) and [#51132798072](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51132798072).
- The #87 overlap validation is still incomplete: the Windows overlap audit records 236 passes and 30 skips, while the native Linux evidence above is #90+#91 over main, not #87. The branches modify common files (#87/#90: workflow, README and state-journal tests; #87/#91: cycle tests). Rebase/resolve and run the actual combined #87+#90+#91 code on native Linux before integration. External independent security review of #90 and #91 also remains outstanding.

