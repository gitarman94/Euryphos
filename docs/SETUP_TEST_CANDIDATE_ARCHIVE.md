# Setup test-candidate archive register

This register preserves exact-source Setup candidates in GitHub Actions artifacts. These are unsigned development/test candidates, not tagged releases and not production authorization. Do not overwrite one candidate with another; each artifact remains tied to its own immutable source SHA and checksum evidence.

## Candidate from the previous development chat

- Source SHA: `2d4648ab1dba25277b4a4b43d8f9eb9338e5f0fc`.
- Original workflow: [Go validation run #50201502716](https://github.com/gitarman94/Euryphos/actions/runs/50201502716).
- Original GitHub Actions artifact: `euryphos-setup-test-candidate`, ID `17183584722`.
- Original artifact archive SHA-256: `b5c9ced828173f193e6166ebd1de0961b27af5f495cfc75949f8115c182a2fa9`.
- Original artifact retention expiry: 2027-01-01. The original is retained as historical evidence; it must not be treated as the long-term copy.
- The preservation workflow `.github/workflows/preserve-historical-setup-candidate.yml` downloads this exact artifact, checks the embedded source SHA, verifies every file in `SHA256SUMS`, checks the Linux ELF / Windows PE32+ / macOS Mach-O file types, and republishes the unchanged candidate files as `euryphos-setup-test-candidate-2d4648a-preserved` with 90-day retention.
- Canonical preserved GitHub Actions artifact: [run #50477020248, artifact 17305826144](https://github.com/gitarman94/Euryphos/actions/runs/50477020248/artifacts/17305826144), named `euryphos-setup-test-candidate-2d4648a-preserved`.
- Canonical preserved artifact digest: `sha256:e78142554d5f97bc2d5e249ae327038f56c8989a50d5ca2461a4a2ac9868b93e`; size 25,587,123 bytes; not expired; verified expiry `2027-03-19T10:36:02Z`.
- A second independently verified preserved copy is [artifact 17305391537](https://github.com/gitarman94/Euryphos/actions/runs/50476974214/artifacts/17305391537), digest `sha256:8eab871e4410f07e0f60fb0975818c24962eae160d4bde4dfcce9695d82e8744`, also retained until `2027-03-19T10:35:31Z`.
- Internal `SHA256SUMS` manifest SHA-256: `9ad0e9def6018c87856f3a65e7098d2355700057aa963659d302b75a1cdc455c`. The preservation job verified all three binary hashes, the exact embedded source SHA, required filenames and ELF/PE32+/Mach-O formats before uploading.
- The original artifact `17183584722` remains available until its original 2027-01-01 expiry, but the preserved 90-day copy is now the retained reference.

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

**PASS — completed 2026-12-19.** The repository [preservation workflow](https://github.com/gitarman94/Euryphos/actions/runs/50477020248) downloaded the original run #50201502716 artifact, verified the exact embedded source SHA, checked each of the three binary hashes against the included `SHA256SUMS`, confirmed Linux ELF / Windows PE32+ / macOS Mach-O file types, and uploaded the preserved artifact [17305826144](https://github.com/gitarman94/Euryphos/actions/runs/50477020248/artifacts/17305826144). A second independently verified copy is artifact [17305391537](https://github.com/gitarman94/Euryphos/actions/runs/50476974214/artifacts/17305391537). Both copies are unexpired and have a verified 90-day expiry on 2027-03-19.

The preservation workflow is now manual-dispatch only to avoid creating duplicate artifacts when this register is edited. Future Setup candidates built by `.github/workflows/go.yml` use 90-day retention instead of 14 days. The first successor build artifact under that updated policy will be recorded here after its exact-head workflow finishes.
