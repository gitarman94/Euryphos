# Transfer continuation — 2026-12-22

> Historical transfer snapshot from 2026-12-22. Machine-specific paths have been redacted. Refresh all GitHub heads, PRs, checks and issue state before acting; this file preserves source reconciliation/provenance, not current status or approval.

## Read first

Read Server `AGENTS.md`, `docs/PROJECT_HANDOFF.md`, and
`docs/IMPLEMENTATION_BACKLOG.md`; refresh live GitHub state before development.
This record covers local work not yet committed or published. No new integration,
deployment, release, independent review, policy disposition or host acceptance.

Portable transfer directory:
`<REDACTED_TRANSFER_DIRECTORY>`.
Its sibling ZIP and `.sha256` contain the same transferable records. Verify
`SHA256SUMS.json` after extracting. The directory includes separate self-contained
patches, raw changed-source snapshots, validation logs/manifests, documentation,
and a before-edit backup. It is not a product package or a repository clone;
obtain exact base commits from GitHub before applying patches. No credentials,
private keys, generated test binaries or `.git` directories are included.

## Exact remote / local boundaries

| Scope | Exact head | State at final refresh |
|---|---|---|
| Server main | `3afa20d6990912974ea238c84631ff9496ef8629` | unchanged |
| Agent main | `23658c320f33d19acd055c323b9b533d9aa73e99` | unchanged |
| Server #196 | `b75e6b7413416cd3cdb7975ab573b32c35330bf3` | draft/open, 24 successful checks, zero reviews |
| Agent #89 | `36be92b7a42921eb3aa1e2a230e53aaaf18a06af` | draft/open, 6 successful checks, zero reviews |
| Server #197, stacked on #196 | `3997625ae059817fc6aa6c8944d90c77be50994a` | draft/open, 24 successful checks, zero reviews |
| Agent #87 | `4e5dbd6a35e71d60ac8c928ad1b9d134d390c26e` | draft/open, 6 successful checks, zero reviews |
| Server docs #195 | `c03353974df78b1be5b7009e1a5a3bed12ee61c3` | draft/open, 21 successful / 1 cancelled check |
| Agent docs | `fbf79e23a3fbe38990378b88383b6f43b8092572` | docs run 51109371098 passed |
| Agent scanner #86 | `0b7dd9741caf5547f2fc70eb64e50f69c0c93adc` | draft/open, 4 successful / 2 failed checks |

Server docs push 51109345174 passed; PR run 51109365921 and its AlmaLinux 9
minimal installer-lock prerequisite job were cancelled, not passed. None of
these historical checks validates new uncommitted edits.

Primary checkouts:
- `<REDACTED_SERVER_CHECKOUT>`:
  main plus existing local documentation changes; no reconciled runtime code.
- `<REDACTED_AGENT_CHECKOUT>`:
  scanner-based `local/scanner-diagnostic-completeness`, with preserved dirty
  scanner work. Do not reset, stash destructively, or merge this history to carry
  runtime/heartbeat changes.

Current isolated sources are under
`<REDACTED_LOCAL_TEMP_PATH>`:
`agent-runtime`, `agent-heartbeat`, `agent-combined` are detached exact #89 plus
local scoped changes; `agent-overlap` is exact #87 plus both patches; and
`agent-reproduced` reproduces both patches on #89. The #87 fixture is not a full
#87/#89 integration. Documentation worktrees remain under
`<REDACTED_LOCAL_TEMP_PATH>`
and `<REDACTED_LOCAL_TEMP_PATH>`.
Original runtime/heartbeat/scanner worktrees are preserved.

## Sections 1–2: locally reconciled, not accepted integration

- Runtime: eight-path `agent-runtime.patch`, including all four permission files
  and Windows CI hunk. SHA-256
  `133bc10a5821fe12ce94d1a51439737a58da5af4b1e0db96183009b6a9a9786c`.
  Retains opened-handle owner/DACL checking, Unix CA writable-bit rejection and
  missing-state-key no-mutation checks. Adds opened-handle/opposite-name Windows
  regression, SYSTEM/Administrators owner positives and missing-reader negative.
- Heartbeat: one-file `agent-heartbeat.patch`, SHA-256
  `e4b61c85b07222b53ca83eff9b5150f00bd22a7b496de85b0ff6d69fd34861a0`.
  Waits for two delivered device/claim heartbeats with increasing sequence,
  preserved identity, five-second deadline, no HTTP and joined worker. No
  production heartbeat behavior change.
- Both patches apply separately to #89 and #87; 9/9 canonical source files
  reproduced on #89. No inherited scanner history, dependency or policy changes.

Go 1.27.5 native Windows, readonly/offline modules:
- Combined and #87 overlap focused/full/vet pass. Full suite test/subtest counts:
  combined 271 passes / 36 skips; overlap 236 passes / 30 skips.
- Heartbeat-only, combined, overlap each pass heartbeat x100 with zero skips or
  failures. Explicit successful package completion and source manifests retained.
- Runtime-only preserves unchanged sequence-1 heartbeat failure; heartbeat-only
  preserves four CA-mode failures and the missing-key assertion failure.
- All four pass Linux-target vet and test-binary cross-compilation only.
- Opened-handle test passes; a source overlay using path-based inspection fails
  both opposite-trust subtests as intended, without editing source.

See portable `RECONCILIATION.md`, `VALIDATION-AUDIT.json`, `evidence/`, and raw
source snapshots. Interrupted recorder runs and failed runner attempts are not
counted as evidence. Fresh native Linux/live NATS/package validation remains
missing. Windows platform/fixture skips do not qualify Linux CRL/device lifecycle.

## Next action and remaining bounded sequence

**External next gate:** independent review #196/#89, then #197; separate
integration authorization. Do not merge old #170/#181/#78 wholesale.

**Next independent engineering action:** on an authorized native Linux executor,
apply each separate patch to exact #89 in clean worktrees, plus combined and #87
overlap fixtures. Run readonly focused/full/vet, heartbeat x100, then paired
checksum-pinned NATS tests with the unpacked packaged Agent. Required live tests
must actually execute without skips. Obtain independent Windows owner/DACL review.

Commands from the Agent root, `GOFLAGS=-mod=readonly`:

```text
go test ./cmd/euryphos-agent -run 'TestBrokerCA|TestLoadDedicatedBrokerCA|TestAgentNATSTLS|TestNewAgentNATSTLSConfig|TestAgentStateDatabaseWithoutKey' -count=1 -timeout=2m -v
go test ./cmd/euryphos-agent -run '^TestJobHeartbeatRenewsDeviceAndRunningClaimOverNATSOnly$' -count=100 -timeout=5m
go test ./... -count=1 -timeout=5m
go vet ./...
```

Remaining sequence (Sections 3–10 are proposed, not implemented here):
3. Reconcile Master negotiated-TLS verification/safe diagnostics with Server #185.
4. Reconcile Agent counterpart with Agent #81, preserving CA permission validation.
5. Pinned-broker connect/reconnect/restart positives and profile/identity negatives.
6. CRL/renewal/rotation/receipt/restart compatibility against the exact pair.
7. Continue Server #194 HTTP retirement, preserving shared NATS handlers/fixtures.
8. Protected, restartable Server legacy-config retirement and recovery tests.
9. Continue Agent #87 HTTP compatibility retirement; preserve heartbeat/runtime/CRL tests.
10. Installer migration, transport guards and packaged exact-pair validation.

Important ordering: `nats.go v1.48.0` restores subscriptions and flushes pending
messages before reconnect callbacks. Profile, identity and CRL enforcement must
remain at the TLS handshake boundary; callback logging/rejection alone is not
sufficient. This is not evidence that current strict TLS configuration fails.
Pin final Server/Agent SHAs and NATS checksums; exercise the unpacked Agent binary.

## Existing downloadable test candidate / unresolved gates

Existing exact pair: Server #197 + Agent #89; run
https://github.com/gitarman94/Euryphos/actions/runs/51108012615,
artifact 17567647621, Linux amd64 / Go 1.27.5, expires 2027-01-21T16:23:42Z.
Previously verified ZIP SHA-256
`f23470f693fc7c73481860f2320549e327a0e479d686ca7d38e2460e01d3b38b`;
inner Agent tar SHA-256
`da91271cb5efff958c8bfe88fdfca1430db53a18d6ff32ce2de53e83a7afc3df`.
Test candidate only; does not include the new runtime/heartbeat reconciliation.
Durable evidence: Server #197 comment 7958672898, Agent #89 comment 7958675269.

Unresolved: scanner #86/DEC-086 license disposition, owner freshness/session
policy, W1 workstation evidence, approved W2 observer/stop procedure, #22 full
Debian 13/systemd/SELinux-Enforcing qualification, then #53 Agent qualification,
independent review and production approval. Gate 0 OPEN / Gate 1 BLOCKED.
Available W2 document is `W2-REVIEW-DRAFT.md`, unapproved and unexecuted; no
`W2-OWNER-PROCEDURE-PROPOSAL.md` exists in the inspected continuation.
Safe Mode, alternate activation, database/policy expansion and HA require their
documented decisions. Runbook DRAFT/approval state is unchanged.

Do not publish, merge, install, change trust/services or claim gate acceptance
from this transfer. Obtain each applicable separate authorization. New owning
GitHub implementation/evidence updates are still pending publication authorization.
