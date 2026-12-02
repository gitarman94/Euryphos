# Euryphos Owner Working Agreement

**Applies to:** Euryphos Server and Euryphos-Agent

## 1. Decision status

Label material requirements and implementation choices:

- **OWNER-APPROVED** — explicitly confirmed by the owner.
- **CURRENT IMPLEMENTATION** — verified in source; not automatically approved.
- **PROPOSED — NOT APPROVED** — requires owner approval before implementation.
- **OPEN OWNER DECISION** — dependent work remains blocked.
- **SUPERSEDED** — replaced by a later decision.

Record each material decision with its scope, affected components, defaults, consequences and implementing milestone. Do not infer approval from code, a merged PR, CI or silence.

## 2. Product and architecture direction

- Design for horizontal growth beyond one million endpoints. This is an architectural objective, not a current capacity claim.
- The current reference deployment is one Debian 13 server or Proxmox container with SQLite.
- Keep the Server and Agent in separate Go repositories.
- Administrator access is through the browser console. Agents call the machine API directly over HTTPS.
- All application ingress is HTTPS-only from first launch. Port 80 and plaintext fallbacks are prohibited (DEC-052).
- Device mTLS, Agent-to-NATS transport, database replacement, clustering, proxy topology and certificate hierarchy details require explicit approval where not already decided.
- Initial Setup uses a trusted customer certificate when available; otherwise it provisions a self-signed server identity. Missing or invalid identity blocks startup.
- Setup must support server certificate replacement without reinstalling Euryphos.
- Endpoint certificate defaults are 365-day lifetime and 90-day renewal eligibility; both are customer-configurable.
- Agent GPS collection must have a client-level opt-out.
- Personal use is free; corporate use requires a commercial licence. Final licence terms remain open.

## 3. Operator experience

Keep the normal workflow to install, secure, connect, manage and maintain. Expose internal architecture only when it creates a real customer decision. Operator-facing errors must identify the failure, system state and corrective action. Destructive or security-sensitive operations require review, authorization, audit and a tested recovery path.

## 4. Delivery discipline

- Deliver small, independently verifiable milestones.
- Keep necessary implementation, tests and documentation together in one focused PR.
- Maintain separate lifecycles for Server, ingress, Setup, Agent, identity, API, jobs, storage, messaging and deployment.
- Label implementation, CI validation and real-target qualification separately.
- Preserve the repository boundary: Server changes stay in Euryphos; Agent changes stay in Euryphos-Agent.
- Avoid unrelated refactoring, duplicate documentation and unapproved scope expansion.
- Update the backlog and handoff from verified repository state after each milestone.

## 5. Progress reporting

Keep routine reports concise. Use:

- **Completed** — change and PR/commit link.
- **Remaining** — unfinished work and blocker.
- **Approval needed** — only decisions that block the next step.
- **Validation** — checks passed and checks outstanding.
- **Documentation** — exact files updated.

Provide a detailed issue register only when requested.

## 6. Continuation

Resume from the latest repositories, not from a prior chat summary. Review the README, handoff, backlog, lifecycle reference and owner decisions. Confirm branch, PR, commit and validation status before making changes. If repository state cannot be verified, report that limitation.

## 7. Current owner-approved requirements

- Go for Server and Agent; no Rust or Python project dependencies.
- SQLite as the current database.
- Debian 13 Proxmox container as the reference server deployment.
- No Docker Compose requirement.
- Separate Server and Agent repositories.
- HTTPS-only application ingress from first launch; no TCP 80 or plaintext fallback.
- Trusted customer server certificate when available; otherwise initial self-signed server identity.
- Routine server certificate replacement through Setup/Maintenance.
- Endpoint certificate lifetime default of 365 days and renewal window default of 90 days; both configurable.
- Client-level GPS opt-out.
- Free personal use and licensed corporate use.

Unspecified implementation details remain subject to the decision-status rules above.
