# Development Workflow

**Owner direction:** 2026-12-27. This policy applies to both Euryphos repositories and takes precedence over older process-heavy wording.

## Delivery

- Work may be large or complex. Do not split coherent work into artificial micro-tasks or pause for approval at every step.
- Finish the selected scope end-to-end: implement, integrate, build/package, run proportionate checks, and provide a coherent result the owner can install, run, inspect and give feedback on.
- A source change, successful compile, unit test or green CI run is not the deliverable. These are developer checks that support delivery.
- Avoid unrelated refactoring, premature abstractions, speculative features, repeated validation of unchanged code and documentation work that does not enable implementation or use.
- Prefer the simplest functional implementation consistent with approved architecture and security requirements. Record non-blocking improvements for later rather than delaying a usable increment.
- Use documented owner decisions. Do not silently make significant product decisions. Ask only when an unresolved decision blocks safe implementation; otherwise complete the agreed scope and bring back a working result for feedback.
- Do not stop after several layers of internal work if they still do not form an integrated, runnable feature.

## Testing and acceptance

- Run focused tests for changed behavior and relevant regression tests. Expand to broader suites when risk, integration scope or a required gate justifies it; do not repeat the full validation matrix by default.
- For installer or deployment work, produce a source-pinned candidate and verify the actual install path on a disposable target when available. Container/CI success must never be described as a real-host installation.
- A controlled development/alpha candidate may have documented limitations. It must still preserve mandatory security controls and must not be presented as production-ready.
- Report failures and limitations plainly. Never imply owner-host testing, installation, security qualification or production approval without evidence.

## GitHub delivery

For each coherent increment, push the implementation to the appropriate repository and provide the exact source commit, build/artifact link, checksum, target platform, concise install/run instructions, validation performed and known limitations. If no usable artifact can be produced, state the exact blocker and the next implementation action. Keep Server/Agent changes synchronized when they share a contract.

## Context and documentation

- At session start, read the repository instructions, the current handoff and the first actionable backlog item. Verify live GitHub state.
- Read only the issues, source files and architecture/security documents needed for that item. Do not load every document by default.
- Keep one authoritative source for each decision. Link to it instead of copying its contents into handoffs, backlogs and READMEs.
- Keep handoffs to the current repository heads, active blockers, current deliverable and one next action. Keep backlogs to unfinished work. Put completed evidence on its owning issue/PR; remove stale snapshots and duplicated history.
- Do not require seven-field acceptance templates for every task. State the outcome, next action, true blocker, proportionate validation and tangible deliverable.

## Source comments

- Comments are sparse and function-level: use one short sentence, generally describing what the function does.
- Put comments immediately above the function they describe. Avoid inline/trailing comments, field-by-field narration, large comment blocks, section banners, decorative separators, TODO diaries and comments that restate obvious code.
- Keep a comment only when it explains non-obvious behavior, a constraint or a required public API contract. Use issue/backlog records for future work rather than TODO comments.
- Preserve comments required by the compiler/toolchain, generated-code markers and legal notices. Do not alter directives such as build tags, go:generate, go:embed or cgo directives.
- When modifying a source file, clean unnecessary or nonconforming comments in that file. Do not create unrelated comment-only churn.

## Immediate product priority

Get the single-node Server onto a disposable Debian 13 test system and into the owner's hands. The initial profile is Master + local SQLite + co-located NATS. Multi-node/HA and broader fleet work follow the first working installation and owner feedback.
