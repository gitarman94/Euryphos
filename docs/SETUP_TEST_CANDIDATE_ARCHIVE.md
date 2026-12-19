# Setup test-candidate archive register

This register preserves exact-source Setup candidates in GitHub Actions artifacts. These are unsigned development/test candidates, not tagged releases and not production authorization. Do not overwrite one candidate with another; each artifact remains tied to its own immutable source SHA and checksum evidence.

## Candidate from the previous development chat

- Source SHA: `2d4648ab1dba25277b4a4b43d8f9eb9338e5f0fc`.
- Original workflow: [Go validation run #50201502716](https://github.com/gitarman94/Euryphos/actions/runs/50201502716).
- Original GitHub Actions artifact: `euryphos-setup-test-candidate`, ID `17183584722`.
- Original artifact archive SHA-256: `b5c9ced828173f193e6166ebd1de0961b27af5f495cfc75949f8115c182a2fa9`.
- Original artifact retention expiry: 2027-01-01. The original is retained as historical evidence; it must not be treated as the long-term copy.
- The preservation workflow `.github/workflows/preserve-historical-setup-candidate.yml` downloads this exact artifact, checks the embedded source SHA, verifies every file in `SHA256SUMS`, checks the Linux ELF / Windows PE32+ / macOS Mach-O file types, and republishes the unchanged candidate files as `euryphos-setup-test-candidate-2d4648a-preserved` with 90-day retention.
- The preserved artifact ID and GitHub artifact digest are appended here after the preservation workflow completes successfully.

## Subsequent candidate

- Source SHA: `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`.
- Workflow: [PR Go validation #50203632139](https://github.com/gitarman94/Euryphos/actions/runs/50203632139).
- GitHub Actions artifact: `euryphos-setup-test-candidate`, ID `17185713088`.
- Archive SHA-256: `36f877fcce3e85483c7b562b42e1cfb8415ffa32642cc660b85169485225637f`.
- This candidate is source-pinned to its exact Server PR #192 source/test head. Internal checksums, platform file formats, Linux help execution and isolated Linux HTTPS/TLS runtime checks are recorded in `docs/INSTALLER_OPERATOR_RUNBOOK.md`.
- The later Go workflow changes candidate-artifact retention from 14 to 90 days; the exact-head successor run will publish a refreshed artifact under the 90-day policy. Its artifact ID, digest and source SHA are recorded below when available.

## Retention and preservation rules

- Keep all candidate archives in GitHub Actions artifacts or GitHub Releases; do not deliver local files or chat attachments.
- Setup candidates must be built with a full 40-character source pin and include `BUILD-INFO.txt` plus `SHA256SUMS`.
- New candidate artifacts use 90-day retention. Historical candidates whose original artifact is close to expiry are copied by a repository workflow and re-verified before the original is allowed to expire.
- Never represent an unsigned test candidate as a signed release or production-approved binary.
- Source, workflow, test evidence, archive IDs and digests must remain discoverable from this register, the PR discussion and the operator runbook.

## Preservation workflow result

Pending. See [Preservation workflow](../actions/workflows/preserve-historical-setup-candidate.yml) after the documentation commit triggers it.
