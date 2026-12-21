# Required agent workflow for Euryphos

These instructions are part of the repository contract. Read them at the start of every development session.

## Read before acting

1. Read this file.
2. Read [docs/PROJECT_HANDOFF.md](docs/PROJECT_HANDOFF.md) for the current branch, PR and immediate continuation point.
3. Read [docs/IMPLEMENTATION_BACKLOG.md](docs/IMPLEMENTATION_BACKLOG.md). It is the pending-work queue, not a project diary.
4. Open the exact linked GitHub issues, PRs and architecture/security documents named by the first pending task. Verify their live state; do not trust stale SHA/status text without checking GitHub.

Do not ask the owner to repeat an already documented decision, requirement, constraint, test result or blocker.

## Work from the next pending task

- Start with the first unblocked item in the backlog. Do not jump to later phases or reopen completed work without evidence that a new change invalidated it.
- Prefer implementation, focused tests, security validation and a usable deliverable over status summaries, planning-only responses or repeated evidence narration.
- If an item is blocked by an independent reviewer, owner decision, workstation or physical/virtual host that is not accessible, identify that exact dependency, complete any independent code/test work that remains, and move to the next dependency-ready action without pretending the gate passed.
- Separate integration merging from deployment qualification and release. When exact-head automated CI passes and the owner authorizes a controlled alpha, merge the candidate into the integration branch before running host tests that require the integrated deployment; do not make those post-merge deployment tests a pre-merge condition.
- A merge made to enable controlled alpha is not a production deployment, release, security-gate closure or production approval. Keep independent review, owner-workstation/host qualification, PQC Gate 0 and release acceptance as distinct gates at the stage documented by the owner and backlog.
- Never claim installation, host qualification, production readiness, a merge or a security gate is complete without its explicit acceptance evidence.
- A build or CI result is not a signed release, installed-host qualification or approval to use on production systems.
- Preserve dependency order and the approved architecture. Do not weaken a security check to make a test pass.

## Keep the backlog actionable

`docs/IMPLEMENTATION_BACKLOG.md` contains only work that remains to be done.

Every active task must state:
1. **Next action** — the concrete code, test, review, decision or host operation to perform.
2. **Missing** — the exact gap that prevents acceptance.
3. **Dependencies/owner** — what must happen first and who or what must provide it.
4. **Relevant locations** — repositories, files, functions, issues or PRs involved.
5. **Validation** — exact test/security/host commands or scenarios to run.
6. **Acceptance evidence** — what artifact, review, test output or host record proves completion.
7. **Following task** — what becomes unblocked next.

Do not add completed items, "implemented" inventories, historical CI narratives, past status tables or changelogs to the backlog. When an item is complete, remove it from the active queue. Put durable acceptance evidence on the owning GitHub issue/PR and keep only the current continuation point in the handoff.

## Keep continuity documentation current

- `docs/PROJECT_HANDOFF.md` is a compact snapshot: exact main/PR heads, what is being worked on now, what blocks the next action, and the next task. Do not turn it into a long historical diary.
- `docs/IMPLEMENTATION_BACKLOG.md` is the ordered pending-work list and approved constraints reference. It must not become a report of completed work.
- `docs/INSTALLER_OPERATOR_RUNBOOK.md` contains operator procedures and approval/qualification records; never silently change its DRAFT/approval state.
- Update the owning GitHub issue/PR with focused implementation, regression and acceptance evidence when work changes its scope or state.
- For cross-repository work, inspect both Server and Agent live heads and update both repositories' handoff/issue records where their source or dependency state changes.

## End-of-session requirement

Before stopping, verify the branch head and live PR/CI state again. Update the handoff with the single next action and any newly discovered blocker. Remove completed tasks from the backlog; do not write a progress diary. State plainly what is not done and what external input is required.

## Delivery priority

When the product lacks a usable installer or testable build, prioritize making an exact-source, verifiable, downloadable test candidate available. Record its source SHA, platform, checksum, workflow and limitations. Do not describe a compile-only check as a usable deliverable.