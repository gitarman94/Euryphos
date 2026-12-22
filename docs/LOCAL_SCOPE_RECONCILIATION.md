# Cross-repository Source Reconciliation — 2026-12-22

This document records source overlap and integration boundaries, not a release
or acceptance record. Server and Agent `main` remain authoritative; refresh
the exact branch heads and checks before any integration.

## Current source checkpoints

- Server `main`: `3afa20d6990912974ea238c84631ff9496ef8629`.
- Agent `main`: `23658c320f33d19acd055c323b9b533d9aa73e99`.
- Server #196 / Agent #89: current NATS CRL-consumer regressions, draft/open.
- Server #197: protected CRL write serialization and revoked-Master new-session
  test, draft/open and stacked on #196.
- Agent #87 / Server #194: NATS-only legacy transport retirement, downstream
  of the documented owner-host and external-Agent qualification sequence.
- Agent #86: scanner/license work; strict DEC-086 remains unresolved.

## Existing branch overlap decisions

| Existing scope | Current-main boundary | Required disposition |
|---|---|---|
| Server #170 | Current protected CRL read/validation and atomic replacement are retained; the missing change is serialization across read/compare/publish. | Port only the sidecar lock and current-lifecycle regression in #197; do not restore older HTTPS, receipt, or restart behavior. |
| Server #181 / Agent #78 | Current NATS authentication paths enforce current CRL material. | Keep missing/future/invalid-signature/wrong-issuer/revoked negative tests in surviving NATS test files; preserve current receipt/restart and unapproved-CA tests. |
| Server #179 / Agent #76 | Current signed NATS rotation/activation protocol is present. | Do not introduce a parallel staged-key protocol without a security disposition against current main. |
| Server #185 / Agent #81 | Current TLS 1.3/hybrid group and broker identity enforcement remain in main. | Review negotiated-state inspection/logging changes separately; do not replace current transport or workflow pins with stale branch content. |
| Server #187 | The single-node direct WSS bind is present; distributed topology execution is not. | Keep remote SQL, multiple brokers/Masters, SNI dispatch and HA as future #171 work, not selectable alpha capability. |
| Server #194 / Agent #87 | Legacy HTTP/configuration and listener cleanup remains an open paired scope. | Continue only the existing pair; preserve shared NATS handlers and migrate surviving negative tests before removing fixtures. Do not advance ahead of #22/#53. |

## Separate Agent runtime and heartbeat changes

The runtime patch
(`133bc10a5821fe12ce94d1a51439737a58da5af4b1e0db96183009b6a9a9786c`)
contains eight paths: four platform-specific permission helper/test files,
the NATS CA loader and tests, the state-journal missing-key regression, and a
Windows CI test step. Windows checks the opened file handle's owner and DACL;
Unix retains the group/world-writable mode rejection. It fails closed on
unsupported ACE types and null/missing DACLs.

The heartbeat patch
(`e4b61c85b07222b53ca83eff9b5150f00bd22a7b496de85b0ff6d69fd34861a0`)
changes only `cycle_test.go`. It waits for two delivered heartbeat callbacks,
uses a bounded timeout, and joins the worker before checking counters and
sequence state.

Both patches passed independent native Linux diagnostics on Agent-main-based
branches with Go 1.27.5. The combined packaged candidate passed four pinned
NATS lifecycle tests without skips. The archive also contains native Windows
full-suite/vet and repeated-heartbeat results for the combined patch. Applying
both patches to the exact Agent #87 head succeeds cleanly, but #87 also edits
`cycle_test.go`, `state_journal_test.go`, and the Agent workflow. Patch
application is not semantic integration: run the exact paired native tests
after the #87 overlap is authorized and reconciled. Keep runtime and heartbeat
as separately reviewable scopes; do not mix either with scanner #86.

## Scanner and policy boundary

Agent #86's strict supply-chain check remains failed. The diagnostic evaluator
and module-pattern work do not provide a complete accepted inventory; the
current findings include ten MPL-2.0 and one BSD-2-Clause-Views scanner-tool
dependencies. Preserve DEC-086: no ignored package, license allowance, module
change or weakened gate absent explicit owner approval.

## CRL policy boundary

Server #196 / Agent #89 preserve negative tests for current NATS consumers.
Server #197 protects the CRL write read/compare/publish sequence and verifies a
revoked Master cannot create a new broker session. These changes do not decide
a maximum CRL age or how established sessions respond to a newly published
revocation. Those remain owner/security decisions under #107.

## Qualification boundary

Gate 0 is open and Gate 1 is blocked. The small-fleet alpha remains one Server
with Master, local SQLite and mandatory co-located NATS; Agents use outbound
NATS WSS/TLS and do not use SSH or HTTPS fallback. Owner workstation trust,
full Debian 13/systemd with SELinux Enforcing (#22), then external Agent host
qualification (#53) remain required. CI, diagnostic branches, patch
applicability, or packaged test candidates are not host/release acceptance.
