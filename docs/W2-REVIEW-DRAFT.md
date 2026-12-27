# W2 interruption procedure — REVIEW DRAFT, NOT APPROVED / NOT EXECUTED

This proposal does not amend the operator runbook's approval register. Owner
workstation W1 must pass first. W2 requires the owner, an independent maintainer,
a disposable target snapshot and working out-of-band console. CI is not W2.

1. Pin Setup to the current remote-enabled candidate source `ee974d57363b49e8ceb43a1b1e42d86c74d84d16` (artifact `17993746966`, run `52153005198`)
   and verify its artifact and internal hashes. Record actual workstation/browser,
   target image, console, snapshot and exact SSH host/port/account/fingerprint.
   Confirm the procedure against this candidate, not a later diagnostic source.
2. Before starting an operation, record public helper/binary digests, ownership,
   modes, service state and existing CRL public metadata. Preserve all helpers,
   keys, CRLs, protected environment and journal files in place. A snapshot is
   recovery protection, not permission to edit those files.
3. Agree on an observable boundary: the workstation's durable
   `Euryphos/Setup/pki-initial-crl-audits.json` record has the operation ID and
   same-target binding with state `started`, before a result has been committed.
   A read-only observer may emit only operation ID, state and timestamp; do not
   upload the journal or token-bearing material. State `authorizing` is not this
   boundary. Correlate with the remote audit/CRL public state after interruption.
4. A maintainer must first approve the observation/synchronization mechanism,
   exact process identity, maximum observation time and stop action. Prefer a
   narrowly scoped read-only observer plus stopping only the identified Setup
   process. No sleeps presented as transaction synchronization, helper wrappers,
   helper replacements, fixture CRL deletion, ptrace changes or broad process
   kills. If the `started` state cannot be observed reliably before completion,
   mark W2 BLOCKED and design a separately reviewed test hook; do not claim the
   boundary was hit. The disposable-container SSH script is not this procedure.
5. Stop the identified Setup process only after that boundary is confirmed. Keep
   console access and preserve both sides unchanged. Record whether the remote
   operation continued; a disconnected workstation does not prove remote abort.
   An uncertain CRL/result remains uncertain until the supported inspection.
6. Restart Setup as the same user. Perform W1 trust verification again for its
   fresh temporary root. Reconnect only to the original verified SSH peer. Use
   supported read-only reconciliation/inspection first; reject a changed peer,
   active installer or ambiguous state. Do not replay the install or delete a
   pending record. Verify fresh authorization/proof rotation and that neither
   bearer credentials nor private material persisted in workstation journals.
7. Retain redacted receipt/event IDs, public CRL number/fingerprint, exact hashes,
   before/after service state, no-replay result and observer timestamps. Any
   required failure/unknown result blocks acceptance. Owner signs W2; only full
   W1/W2 acceptance permits the subsequent Server #22 host matrix. No Agent
   enrollment before complete #22 and a policy-accepted Agent package.

Missing approval: named maintainer disposition of the exact boundary observer
and stop/restart method; owner workstation and disposable host/console access.
