# Setup test-candidate archive register

This register preserves exact-source Setup candidates in GitHub Actions artifacts. These are unsigned development/test candidates, not tagged releases and not production authorization. Do not overwrite one candidate with another; each artifact remains tied to its own immutable source SHA and checksum evidence.

## Current alpha candidate — source pin `fb829a5`

- Source SHA: `fb829a5a1760c7d841981454899b30e2b79f3f39` on PR #192 branch `p0a-installer-serialization`.
- Exact-head PR workflow: [#50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829).
- GitHub Actions artifact: `euryphos-setup-test-candidate`, ID `17453811376`, size 25,587,125 bytes, retained until 2027-03-21.
- GitHub artifact digest: `sha256:b8b8d9e61b302f22e84f5f0b6c2dd093bd7cce6bd540f145c5d42cb2066582cc`. This is the Actions archive digest, not an individual executable checksum.
- Embedded Setup installer source pin is the exact 40-character commit above. Linux amd64 native build and `-h` startup passed; Windows amd64 and macOS arm64 are cross-compiled only.
- Exact-head push validation [#50835896804](https://github.com/gitarman94/Euryphos/actions/runs/50835896804), PR validation [#50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829) and paired live NATS [#50835907796](https://github.com/gitarman94/Euryphos/actions/runs/50835907796) all passed.
- Hosted Debian 13/systemd coverage includes direct install, Setup-over-hybrid/composite SSH, process/SSH interruption recovery and read-only inspection. This is hosted-container evidence; owner full-system VM/bare-metal qualification remains the alpha test, not a completed result.
- **Unsigned alpha test candidate only; not a production release.** Verify the artifact's internal `SHA256SUMS` before execution.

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

## Earlier source/test candidate — functional source head `449cfe8`

- Source SHA `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`; workflow [#50203632139](https://github.com/gitarman94/Euryphos/actions/runs/50203632139), artifact [17185713088](https://github.com/gitarman94/Euryphos/actions/runs/50203632139/artifacts/17185713088).
- Archive SHA-256 `36f877fcce3e85483c7b562b42e1cfb8415ffa32642cc660b85169485225637f`; internal manifest SHA-256 `5a401a923ea4d2e304032b35062fe9e248ade07ecd69a2b448e3c329e227f984`.
- Hashes/formats and Linux help passed; Go metadata reported `vcs.modified=true`. Retain as historical evidence, not clean-source canonical.

## Intermediate documentation/workflow candidate — source pin `30e7d3d`

- Source `30e7d3d61dedeb40abd6b7d0525b258ef1368974`; run [#50477175432](https://github.com/gitarman94/Euryphos/actions/runs/50477175432); artifact [17305466984](https://github.com/gitarman94/Euryphos/actions/runs/50477175432/artifacts/17305466984).
- Archive SHA-256 `e9be072e7b5c8f69ca433d983cc0b8565655c8d5c3762a1b824ff66d6ef3125b`; internal manifest SHA-256 `fbb14999320154f18a82b8cf23bc084fe0afd7c57e53bcfb0caca45d0756895f`.
- Internal hashes/formats/Linux help passed; Go metadata used a synthetic merge revision and `vcs.modified=true`. Historical only.

## Current clean-source candidate — source pin `0132e92`

- Source `0132e92d724434d5b14c1bb2567e2fa02429049e`; functional application/source-and-test code unchanged from `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`; intervening commits are CI/workflow only.
- Successful run [#50478616026](https://github.com/gitarman94/Euryphos/actions/runs/50478616026), artifact [17305423956](https://github.com/gitarman94/Euryphos/actions/runs/50478616026/artifacts/17305423956), 25,587,125 bytes, 90-day retention.
- Archive SHA-256 `79078e3deb1763d4864cd43ad6c9e0d5521405804600e07139822e5d8871374c`; internal manifest SHA-256 `dd6b3942f352185c955e785ee5599448a85458e52ccf33fd8d49fbee8d931c03`.
- PR event merge tree `faa207c3039bbc75d5dbfe8131cbf0ff236426bb` was proven tree-identical to source `0132e92`; CI then built from an independent clean clone.
- Go 1.27.5 metadata on all platforms reports exact `0132e92d724434d5b14c1bb2567e2fa02429049e` and `vcs.modified=false`.
- Independent archive check: all binary hashes pass; Linux ELF x86-64, Windows PE32+, macOS Mach-O arm64; Linux `-h` succeeds.
- PR validate/vet, supply-chain, OpenSSH hybrid/composite, seven lock images, browser ML-DSA TLS/Chromium, Debian 13/systemd first install, Setup-over-SSH and SSH-loss/read-only recovery passed; paired live NATS passed.
- **Unsigned disposable test candidate only.** Windows/macOS were cross-compiled, not natively executed. Not a signed release or production approval.

## Retention and preservation rules

- Keep all candidate archives in GitHub Actions artifacts or GitHub Releases; do not deliver local files or chat attachments.
- Setup candidates must be built with a full 40-character source pin and include `BUILD-INFO.txt` plus `SHA256SUMS`.
- New candidate artifacts use 90-day retention. Historical candidates whose original artifact is close to expiry are copied by a repository workflow and re-verified before the original is allowed to expire.
- Never represent an unsigned test candidate as a signed release or production-approved binary.
- Source, workflow, test evidence, archive IDs and digests must remain discoverable from this register, the PR discussion and the operator runbook.

## Preservation workflow result

**PASS — completed 2026-12-19.** The repository [preservation workflow](https://github.com/gitarman94/Euryphos/actions/runs/50477020248) downloaded the original run #50201502716 artifact, verified the exact embedded source SHA, checked each of the three binary hashes against the included `SHA256SUMS`, confirmed Linux ELF / Windows PE32+ / macOS Mach-O file types, and uploaded the preserved artifact [17305826144](https://github.com/gitarman94/Euryphos/actions/runs/50477020248/artifacts/17305826144). A second independently verified copy is artifact [17305391537](https://github.com/gitarman94/Euryphos/actions/runs/50476974214/artifacts/17305391537). Both copies are unexpired and have a verified 90-day expiry on 2027-03-19.

The preservation workflow is now manual-dispatch only to avoid creating duplicate artifacts when this register is edited. Future Setup candidates built by `.github/workflows/go.yml` use 90-day retention instead of 14 days. The current clean-source successor artifact is recorded above. Earlier checksum-valid artifacts with `vcs.modified=true` remain preserved as historical candidates; do not overwrite or delete them.
