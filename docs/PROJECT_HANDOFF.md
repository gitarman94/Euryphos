# Euryphos - Continuation Handoff

**Snapshot:** 2026-12-22. Scoped diagnostic publication/hosted execution authorized;
no merge, release, deployment, trust/service change or host acceptance. Read
[AGENTS.md](../AGENTS.md), then [IMPLEMENTATION_BACKLOG.md](IMPLEMENTATION_BACKLOG.md).

## Source / gates

- Server main `3afa20d6990912974ea238c84631ff9496ef8629`; Agent main
  `23658c320f33d19acd055c323b9b533d9aa73e99`, unchanged.
- Existing docs PR #195 draft/open at `0301cfe389b14637d59a21c94f6cf0af5abc69e6`
  before this continuation publication; push 51103542428 and PR 51103564425 pass.
  Agent docs `2d16209a29d8a27dbe2608047f3d6acaeb9b9d12` run 51103570414 passes. Agent #86 remains
  draft/open `0b7dd9741caf5547f2fc70eb64e50f69c0c93adc`, four successes/two
  failures. #86 itself has not been updated or accepted by diagnostic branches.
- Gate 0 OPEN, Gate 1 BLOCKED. Keep W1/W2 -> complete #22 -> accepted Agent
  package + A1 -> A5 -> independent source review -> production approval.

## Single next action

**Obtain independent review in dependency order: unchanged Server #196 / Agent #89,
then stacked Server #197, before separately authorized integration.** Do not merge
stale #170/#181/#78 branches wholesale. Runtime/heartbeat scopes remain separate;
scanner work still requires explicit license disposition or
approval of a complete exact-module/version alternative. No allowance, ignore,
tidy or dependency change is authorized. In parallel the owner must
provide W1 workstation evidence and a maintainer-approved W2 transaction-boundary
observer/stop procedure plus disposable target/console. Scanner work does not
block those owner-operated Server-only tasks; CI cannot close them.

## Exact-source validation / candidate

- CRL serialization: draft/open [Server #197](https://github.com/gitarman94/Euryphos/pull/197)
  `3997625ae059817fc6aa6c8944d90c77be50994a`, stacked on unchanged #196,
  pins unchanged Agent #89. Only protected-store lock/tests, current lifecycle
  revoked-Master new-session subtest and existing diagnostic workflow changed.
  Six protected-store tests x10 and explicit live-subtest/no-skip assertions are
  pass in [native run 51108012615](https://github.com/gitarman94/Euryphos/actions/runs/51108012615):
  all 14 command exits zero, four consumer tests x10, both focused/full suites and
  vet, four dedicated pinned-NATS tests plus new-session subtest without skips.
  Ordinary fixture/OpenSSH/host skips remain explicit, not qualification.
  [Artifact 17567647621](https://github.com/gitarman94/Euryphos/actions/runs/51108012615/artifacts/17567647621)
  downloaded: GitHub ZIP digest, 114 evidence hashes, package/unpacked manifests
  and 295 Server/88 Agent unchanged-source entries verified. ZIP SHA-256
  `f23470f693fc7c73481860f2320549e327a0e479d686ca7d38e2460e01d3b38b`;
  inner Agent tar `da91271cb5efff958c8bfe88fdfca1430db53a18d6ff32ce2de53e83a7afc3df`.
  Linux amd64/Go 1.27.5; expires 2027-01-21T16:23:42Z.
  **TEST CANDIDATE ONLY, NOT POLICY ACCEPTED, NOT A RELEASE.**
  Durable [implementation/validation evidence](https://github.com/gitarman94/Euryphos/pull/197#issuecomment-7958672898).
  Local Windows PKI/shared-client
  tests, Linux test-binary cross-compilation and focused Linux-target vet pass.
  Zero test removals (739 -> 743); receipt/restart coverage and module files
  unchanged. Fixture CRL snapshots are atomic; CRL #3 retains device revocation.
  No maximum-age or established-session policy. Local evidence:
  `C:\Users\mlcopela\AppData\Local\Temp\1\euryphos-crl-consumers-20261222\serialization-local-v2`.
  Initial local runner lost an exit code; preserved separately, not accepted.
- CRL consumers: Server #196 `b75e6b7413416cd3cdb7975ab573b32c35330bf3`,
  Agent #89 `36be92b7a42921eb3aa1e2a230e53aaaf18a06af`, both draft/open.
  [Exact-pair native run 51101299219](https://github.com/gitarman94/Euryphos/actions/runs/51101299219)
  passes on Linux amd64/Go 1.27.5: all 13 command exits zero, four new CRL tests
  x10, both focused/full suites and vet, four dedicated pinned-NATS tests without
  skips. Ordinary suites skip fixture-dependent NATS/OpenSSH/host tests; no host
  qualification inferred. Existing Windows CA/heartbeat failures remain separate.
  Zero existing test removals (Server 737 -> 739, Agent 194 -> 195); reusable
  PKI/authority and device NATS tests moved to surviving NATS-named files.
  Existing receipt/restart tests and module metadata unchanged. No new
  freshness/session rule; only runtime edit extracts existing Master validation.
  Private source/evidence: `C:\Users\mlcopela\AppData\Local\Temp\1\euryphos-crl-consumers-20261222`.
  [Artifact 17566206500](https://github.com/gitarman94/Euryphos/actions/runs/51101299219/artifacts/17566206500)
  downloaded and all 108 evidence entries hash-verified; package/unpacked manifests
  and unchanged-source checks pass. ZIP SHA-256
  `de9f7b6926d3cd4b002f54906add44160c058aa02411d5468b8ef25e46afcf39`;
  inner Agent tar SHA-256
  `27d31af0c8c1197dee544a3cb8ba49667b5c3fd7ad5e229f8a396163156e8ffb`.
  Expires 2027-01-21T15:54:50Z. **TEST CANDIDATE ONLY, NOT POLICY ACCEPTED,
  NOT A RELEASE.** Exact source pair above; no serialization/runtime/heartbeat port.
  All 24 Server / 6 Agent exact-head checks pass; independent reviews absent.
  Durable evidence: [Server #196](https://github.com/gitarman94/Euryphos/pull/196#issuecomment-7957828251),
  [Agent #89](https://github.com/gitarman94/Euryphos-Agent/pull/89#issuecomment-7957828770),
  [#107](https://github.com/gitarman94/Euryphos/issues/107#issuecomment-7957829371).
- Server CRL diagnostic `379b2bb1d06bb7fc78c0bc215285dafd722ebc7e`,
  [native run 51094470001](https://github.com/gitarman94/Euryphos/actions/runs/51094470001):
  six CRL tests x10, full tests and vet pass; ordinary CI 51094470167 passes.
  Earlier 51093246060's permission-fixture failure was harness umask 077;
  corrected to existing CI's 022 without changing product assertions.
- Agent baseline/runtime-only/heartbeat-only/combined heads:
  `7cecc5dd32edbe14a2b5b8a4fcb8be0ab977f2ba`,
  `6aa60e7f3894427bf0524cd035f7942201801f7c`,
  `ca14d860e0b9ef00a58b5090d1c45680a435b951`,
  `841454b88b40e9209044d7c8619ee93cda80ce76`.
  Native runs 51093120057 / 51093165572 / 51093184086 / 51093203723 pass
  focused, heartbeat x100 each, full tests and vet; ordinary exact-head CI passes.
  Core fixture skips are explicitly audited, not host qualification.
- Windows runtime-only heartbeat reproduces 5/10 failures (sequence 1); combined
  completion-synchronized test passes 100/100 in 161.961 s. Worker builds Windows
  PowerShell/CIM heartbeat payload before the override, so 30 ms is not delivery
  synchronization. No runtime change; runtime-only intentionally excludes fix.
- Scanner `6bec6ee21c157b245c912d2753296029cee126a7`, native 51093224719:
  coverage/pattern/SBOM/isolation and reporting x3 pass; all six evaluator
  target scans fail; unchanged authority still denies 11 scanner modules.
  Per-pattern `5b9a7d22cd033b88835c9101c0b5d052ef10b998`, 51094624203:
  all 39 Agent/88 scanner patterns diagnosed on three targets; 25/72 fail per
  target (checksum metadata, readonly go.mod, absent dependency-test imports).
  Reports complete as diagnostics, not complete license scans; modules unchanged.
- [Actual packaged-binary live run 51093424009](https://github.com/gitarman94/Euryphos/actions/runs/51093424009)
  passes both Agent and both Server pinned-NATS tests without skips. Server head
  `a65c9c927dd8d61f9865367505216119a4b357af`, Agent combined head above.
- [Artifact 17562116450](https://github.com/gitarman94/Euryphos/actions/runs/51093424009/artifacts/17562116450),
  Linux amd64/Go 1.27.5, expires 2027-01-21T15:19:19Z. **TEST CANDIDATE ONLY,
  NOT POLICY ACCEPTED, NOT A RELEASE.** ZIP SHA-256
  `a915efce1d924a64a1e8da3197f510370fc532e2ac34d11eb0a4163b6f471df8`;
  inner Agent tar SHA-256
  `f143b8d34dc8f98bf1216a51373423dc699f5550d819c9b7853feb230bd1c80a`.
  Verify internal BUILD-INFO/SHA256SUMS; Server test executes unpacked binary.
  Older main's green supply-chain CI does not resolve #86 inventory acceptance.

## External dependencies / preserved evidence

Actual workstation, Debian 13/systemd/SELinux-Enforcing host, console, full
failure/reboot evidence, policy-accepted Agent package, independent runtime/CRL
review and freshness/session-policy decisions remain missing. W2 proposal is
review-only: observe durable started operation before result; stop exact Setup;
preserve helpers/keys/CRLs/journals; same-peer read-only reconciliation, no blind
replay. No reliable boundary observer approved yet. Do not reuse the restricted
container helper-replacement/CRL-deletion SSH script for owner-host W2.

Session source/evidence/report/W2 proposal:
`C:\Users\mlcopela\AppData\Local\Temp\1\euryphos-native-20261222`.
2,992 downloaded evidence entries hash-verified; no unexpected product skips.
Original implementation worktrees and frozen transfer remain intact. Transfer
SHA-256 `4f926d540b560d7ce314c8379089f3967f71f7cb6a0dab30930bc9e1fcb785eb`.
Prior private docs backed up before continuation edits. Stalled read-only pagers
and exact Git auto-maintenance chain stopped; use `git --no-pager`, command-local
`gc.auto=0`/`maintenance.auto=false` on this OneDrive repository.

Setup candidate remains artifact 17453811376/run 50835907829, source
`fb829a5a1760c7d841981454899b30e2b79f3f39`, ZIP SHA-256
`b8b8d9e61b302f22e84f5f0b6c2dd093bd7cce6bd540f145c5d42cb2066582cc`,
retained through 2027-03-21; unsigned test candidate, not owner-host acceptance.

One Server remains Master + local SQLite + mandatory co-located NATS; direct
IPv4 WSS:443, native loopback:4222, separate Master HTTPS port/address. Agent
outbound NATS only; no SSH/HTTPS fallback. Approved TLS/SSH/trust constraints and
runbook DRAFT/approval register are unchanged. No production/compliance claim.
