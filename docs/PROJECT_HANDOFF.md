# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-22. Read [AGENTS.md](../AGENTS.md) and the
[Implementation Backlog](IMPLEMENTATION_BACKLOG.md) before continuing. GitHub
main branches and the owning PRs/issues are authoritative.

## Authoritative source and gates

- Server `main`: `3afa20d6990912974ea238c84631ff9496ef8629`.
- Agent `main`: `23658c320f33d19acd055c323b9b533d9aa73e99`.
- Gate 0 remains **OPEN**; Gate 1 remains **BLOCKED**. No release, production,
  host qualification, or compliance claim is implied by CI or diagnostic branches.

## Single next action

Obtain independent review in dependency order: Server [#196](https://github.com/gitarman94/Euryphos/pull/196)
and Agent [#89](https://github.com/gitarman94/Euryphos-Agent/pull/89), then the
stacked Server [#197](https://github.com/gitarman94/Euryphos/pull/197), before
separately authorized integration. These PRs are draft/open and have no
independent review recorded. Do not merge stale source branches wholesale or
infer approval from green checks.

## Verified current CRL work

- Server #196 / Agent #89 port current NATS CRL-consumer negative tests while
  retaining current-main receipt/restart coverage. Their exact-head validation
  and paired NATS checks pass. No CRL maximum-age or established-session
  termination policy was introduced.
- Server #197 adds a persistent root-protected sidecar lock across CRL
  read/compare/publish, with concurrency, symlink and unsafe-lock regressions.
  It also checks a revoked Master certificate is rejected on a new NATS
  session. Its native Linux suite, vet, and paired live-NATS checks pass.
- The code only enforces already-defined CRL validation and strictly increasing
  CRL numbers. The maximum accepted CRL age and response of established
  sessions to revocation remain owner/security decisions under issue #107.

## Separate Agent runtime and heartbeat candidates

The archive's patches are separate from CRL-consumer work and from scanner #86:

- Runtime patch SHA-256:
  `133bc10a5821fe12ce94d1a51439737a58da5af4b1e0db96183009b6a9a9786c`.
  It adds Unix mode checks and Windows opened-handle owner/DACL validation for
  the dedicated broker CA bundle, plus regressions for untrusted explicit and
  inherited write ACEs, handle/path mismatch, and missing state-key
  non-mutation. It changes the loader's validation point, not TLS/PQC policy.
- Heartbeat patch SHA-256:
  `e4b61c85b07222b53ca83eff9b5150f00bd22a7b496de85b0ff6d69fd34861a0`.
  It is test-only: the test waits for two delivered NATS heartbeats with a
  bounded timeout and joins the worker before inspecting state.

GitHub native Linux diagnostic branches based on Agent main
(`23658c32`) passed with Go 1.27.5: baseline
`7cecc5dd32edbe14a2b5b8a4fcb8be0ab977f2ba`, runtime-only
`6aa60e7f3894427f2fc70eb64e50f69c0c93adc`, heartbeat-only
`ca14d860e0b9ef00a58b5090d1c45680a435b951`, and combined
`841454b88b40e9209044d7c8619ee93cda80ce76`. Each native run passed the
focused checks, heartbeat test x100, full suite and vet. The combined packaged
candidate also passed four pinned-NATS lifecycle tests without skips in
[run 51093424009](https://github.com/gitarman94/Euryphos/actions/runs/51093424009).
The archive's native Windows evidence reports combined full-suite/vet and
heartbeat x100 passing; runtime-only retains the old heartbeat timing failure,
and heartbeat-only lacks the runtime permission fix.

Both patches apply cleanly to the current Agent #87 head, but that is only a
patch applicability result. They overlap files also changed by #87
(`cycle_test.go`, `state_journal_test.go`, and the Agent workflow); exact
paired native validation and independent review are still required before
integration. Do not advance the downstream #87 / Server #194 cleanup ahead of
its documented #22/#53 dependencies.

## Scanner disposition

Agent #86 remains draft/open and its strict supply-chain check fails. The
diagnostic alternative-scanner branches fail to produce a complete accepted
module inventory; the authoritative scan still identifies ten MPL-2.0
findings and one BSD-2-Clause-Views finding in scanner tooling. DEC-086 remains
strict. Do not add ignores, allowances, dependency changes, or weaken the
license gate without an explicit owner-approved disposition.

## External dependencies and architecture guardrails

The required owner workstation trust/restart evidence, full Debian 13/systemd
host with SELinux Enforcing under issue #22, and then separate-host Agent
qualification under issue #53 remain outstanding. Complete #22 before #53.
Issue #107 still needs owner decisions for CRL freshness and established-session
behavior.

The supported small-fleet topology is one Server with Master, local SQLite and
mandatory co-located NATS. Agents connect outbound using NATS WSS/TLS on the
selected IPv4 TCP 443 endpoint; native NATS remains loopback-only and Master
HTTPS uses a non-colliding address/port. Agents do not use SSH or HTTPS
fallback. Preserve TLS 1.3 hybrid-PQC requirements without classical fallback.
The installer operator runbook approval state is unchanged.
