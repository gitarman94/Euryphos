# Preservation gap register — 2026-12-22 ZIP

**Status: INCOMPLETE.** This register explicitly separates material committed to GitHub from material that remains only in the supplied transfer archive or local sanitized preservation bundle. It supersedes any earlier statement that nothing substantive was left out.

## Source archive identity

- Supplied outer `github.zip`: SHA-256 `f79ec45c0111f5418eef0652a47dc37835415917f09a5ca23d2549699a7f52de`, 1,811 entries / 24,694,324 uncompressed bytes.
- Embedded `Euryphos-Handoff-20261222.zip`: SHA-256 `6788dff3c5ef78978d101e85ab76da9530ad881f3cf7455ea11c723c99e37f27`, 190 files / 2,941,046 uncompressed bytes.
- The handoff includes 132 raw evidence files, 18 changed-source snapshots, and 9 validation-tool / overlay records, in addition to handoff/state/hash/reconciliation documents.
- A sanitized local preservation archive was built and checked: `euryphos-handoff-preserved-20261222.tar.xz`, SHA-256 `fb5d3721e949ba8569a1d1e0768d8dc6c76dedb7315407c8518d6e6865674481`, 255 tar entries / 3,299,895 uncompressed bytes. Privacy scan found no occurrences of the source workstation username, employer name or absolute Windows user path. **This tar.xz is not yet uploaded to GitHub.**

## Preserved in GitHub

### Server PR #195
- Updated live alpha test plan, crypto transport profile, backlog and project handoff.
- Task 0 — validate ZIP-preserved Agent changes — is at the top of the backlog.
- Full transfer continuation and local source/PR overlap reconciliation are committed under `docs/reconciliation/2026-12-22/`.
- W2 interruption procedure is preserved as an explicitly unapproved/unexecuted review draft and linked from the alpha plan.
- Historical Server/Agent heads, source overlap decisions, dependency order and validation facts are retained with machine-specific paths redacted.

### Agent PR #93
- Scanner diagnostic implementation, fail-closed output/reporting logic, workflow validation and failure-injection tests. Current head: `1a266788ced90b1b5cb2d8943cf0ffab04aefc1e`.
- Exact-head run [#51300558385](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51300558385) passes `validate` and `windows-process-tree`; authoritative `supply-chain` fails. The pinned go-licenses evaluation is incomplete on linux/amd64, windows/amd64 and darwin/arm64 because it requests go.mod updates under `-mod=readonly`; first-party Agent package discovery also reports packages without discovered licenses. Reports are preserved in [#17649336354](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51300558385/artifacts/17649336354).
- The strict Syft/Grant DEC-086 gate still denies 11 scanner dependencies (10 MPL-2.0, one BSD-2-Clause-Views); full reports are in [#17648467884](https://github.com/gitarman94/Euryphos-Agent/actions/runs/51300558385/artifacts/17648467884). No policy exception, ignore, dependency or allowlist change was introduced.

### Agent PR #94
- Separate runtime and heartbeat patches with original patch SHA-256.
- Structured Windows audit summaries, four source-validation JSON records, result summaries, selected evidence SHA manifests and sanitized original source hashes.
- Original Agent-specific continuation handoff with four native Linux run references and the pinned-NATS package candidate evidence.
- Reconciliation notes for #87/#89 and links to current #90/#91 implementation PRs.
- Its README explicitly states this is a selected preservation subset, not a full byte-for-byte copy of the ZIP.

## Still not committed to GitHub as original files

These are concrete remaining omissions; do not claim complete archival preservation until addressed or explicitly dispositioned.

1. **Raw validation evidence (132 files):** per-command focused/full/vet stdout/stderr, test-event JSON streams, command and process records, heartbeat x100 outputs, source-before/source-after JSON, exact exit files and raw per-run evidence manifests. Some scanner diagnostic reports are separately retained as expiring GitHub Actions artifacts, but that does not replace the complete original 132-file set.
2. **Validation tooling (9 files):** original PowerShell validation/finalization scripts, interrupted-process records, opened-handle regression overlay source, command, exit, stdout/stderr and overlay result JSON. These are not all committed as repository files.
3. **Changed-source snapshots (18 files):** separate runtime, heartbeat and #87-overlap source snapshots, including platform-specific permission implementations/tests, workflow, NATS transport/test, state journal test and heartbeat test. The primary patches and selected source hashes are in #94, but the full raw snapshot files are not all committed individually.
4. **Full Agent-Windows handoff:** the ZIP contains `Euryphos-Agent-Windows/docs/PROJECT_HANDOFF.md` (99,611 bytes in the sanitized transfer snapshot). The shorter `AGENT-PROJECT-HANDOFF-TRANSFER.md` in #94 is a redacted summary, not a byte-for-byte replacement for that detailed Windows handoff.
5. **Original handoff state/manifests:** full `FINAL-LIVE-STATE.json`, `TRANSFER-LIVE-STATE.json`, `SESSION-ARTIFACTS.sha256.json`, original `SHA256SUMS.json`, `VALIDATION-AUDIT.json`, and before-edit handoff/backlog snapshots are not all committed in their original form. #94 contains selected summaries and derived hash manifests, not the complete original metadata set.
6. **Full sanitized archive:** `euryphos-handoff-preserved-20261222.tar.xz` exists locally and passed the stated privacy scan, but has not been published into either GitHub repository.

The complete list and contents are represented in the local sanitized tar manifest and the original inner ZIP. No source repository `.git` directories, credentials/private keys or machine-specific absolute checkout paths should be uploaded. Do not substitute line-ending-only copies for semantic source changes.

## Required archival completion

- Publish the sanitized tar.xz as a binary preservation artifact in the Agent evidence PR (or an equivalent durable GitHub repository artifact) and verify its SHA-256 after retrieval.
- Where a source snapshot is relevant to future development, either commit the sanitized snapshot with its exact base/role clearly marked or prove it is reconstructable from the committed patch and source-base commit. Do not blindly overlay archived snapshots onto current branches.
- Commit the nine validation tools and raw evidence manifests where they are text and safe to publish; preserve raw logs/test-event files as an archive if their volume makes individual commits impractical.
- Commit the full sanitized Agent-Windows handoff or document a reviewed, checksummed replacement with an explicit lossless mapping.
- Reconcile the before-edit files against current Server docs; preserve only information that is not superseded, but record hashes/provenance for superseded versions.
- Verify exact-head CI and the final GitHub PR file list. Do not merge automatically.

**No approval, source integration, policy relaxation, host acceptance or release state changes are implied by this register.**

## Validation artifact verification — 2026-12-23

The four native Linux Agent fixture artifacts are retained on GitHub runs #51093120057, #51093165572, #51093184086 and #51093203723. Each ZIP's internal 51-entry `EVIDENCE.sha256` manifest was checked locally against the downloaded bytes; all entries matched. These fixtures cover baseline, #90-only, #91-only and #90+#91 combined, with focused/full/vet and heartbeat x100 exits all zero. Their relevant Git blobs match the current #90/#91 PR heads. No native Linux #87-overlap fixture is present; the Windows overlap result remains 236 passes with 30 skips.

The pinned-NATS package artifact #17562116450 from Server run #51093424009 was also downloaded. Its outer ZIP SHA-256 is `a915efce1d924a64a1e8da3197f510370fc532e2ac34d11eb0a4163b6f471df8`; its 79-entry evidence manifest, embedded package checksums, Agent candidate tar checksum and NATS v2.15.3 archive checksum all verify. The recorded paired tests passed without live-run skips, but the artifact explicitly says `acceptedPackage:false`, unsigned and diagnostic-only.

Agent #90/#91 exact-head CI is green, but independent external security/source review remains outstanding. Branch overlap with #87 is not resolved: #87/#90 share workflow, README and state-journal test changes; #87/#91 share cycle-test changes. Rebase and native Linux validation of the combined source remain required before integration.
