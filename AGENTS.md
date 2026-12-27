# Euryphos development instructions

Follow the cross-repository [Development Workflow](docs/DEVELOPMENT_WORKFLOW.md). It records the owner's binding delivery, testing, documentation and source-comment requirements.

At each session start:
1. Verify live Server and Agent main heads plus relevant open PRs.
2. Read this file, [Project Handoff](docs/PROJECT_HANDOFF.md), and the first actionable item in [Implementation Backlog](docs/IMPLEMENTATION_BACKLOG.md).
3. Read only the linked issue, code and architecture/security references needed for that item.

Work the selected item through implementation, integration, build/package and proportionate validation. A coherent runnable result is required; compile/unit-test/CI success alone is not delivery. Do not split large work unnecessarily, re-plan documented decisions, over-validate unchanged code or add unrelated abstractions/refactors.

Preserve approved architecture and mandatory security controls. Keep alpha/dev-test limitations separate from production qualification. Never claim real-host installation or qualification from CI/container evidence.

The Server backlog is the single cross-repository work queue. Keep handoffs short and current, put completed evidence on issues/PRs, and link to canonical decision documents instead of duplicating them. For Agent changes, inspect the Agent live head and update its handoff when shared source or dependencies change.
