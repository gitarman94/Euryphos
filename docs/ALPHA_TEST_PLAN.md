# Euryphos P0-A — Alpha Test Plan

**Status:** Alpha candidate available for controlled testing. This is not a production release or production-readiness approval.

**Current source:** Server PR [#192](https://github.com/gitarman94/Euryphos/pull/192), branch `p0a-installer-serialization`, exact commit `fb829a5a1760c7d841981454899b30e2b79f3f39`.

## What is in this alpha

The supported test profile is one Linux host running:
- Euryphos Master.
- Local embedded SQLite.
- Mandatory co-located NATS Server v2.15.3.

The workstation application is `cmd/euryphos-setup`. It runs a temporary loopback-only HTTPS UI on the administrator workstation and manages the remote Server through the verified SSH connection. The target's `scripts/install.sh` installs the Server; Setup is not installed as a permanent target service.

The hosted integration suite has passed the first-install path, Setup-over-SSH installation, initial PKI/NATS activation/readiness and first-administrator gate, process restart/reconciliation and SSH-loss recovery. The alpha test now exercises that path on an actual disposable host and workstation.

## Exact candidate and evidence

Use only the exact-head candidate associated with PR validation [run #50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829):
- GitHub Actions artifact: `euryphos-setup-test-candidate`, artifact ID `17453811376`.
- GitHub artifact digest: `sha256:b8b8d9e61b302f22e84f5f0b6c2dd093bd7cce6bd540f145c5d42cb2066582cc`.
- Artifact size: 25,587,125 bytes; retained until 2027-03-21.
- Embedded build metadata pins Setup's installer source to `fb829a5a1760c7d841981454899b30e2b79f3f39`; Linux amd64 is the native build and its `-h` invocation passed. Windows amd64 and macOS arm64 were cross-compiled, not natively runtime-tested.

Exact-head automation:
- Push Go validation [#50835896804](https://github.com/gitarman94/Euryphos/actions/runs/50835896804) — passed.
- PR Go validation [#50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829) — passed all 11 jobs, including tests/vet, supply-chain, hybrid/composite OpenSSH, installer lock prerequisites across seven minimal images, Debian 13/systemd install, Setup-over-SSH and SSH-loss recovery.
- Paired live Agent/NATS certificate lifecycle [#50835907796](https://github.com/gitarman94/Euryphos/actions/runs/50835907796) — passed.

The artifact digest above is GitHub's artifact-archive digest, not a digest for an individual executable. After obtaining the artifact from the linked GitHub Actions run, verify the included `SHA256SUMS` before executing the Linux binary. Do not use an artifact from an earlier run or a binary built from a moving branch.

## Alpha boundaries

**Server-only alpha. Do not attempt separate-host Agent enrollment in this stage.** The current NATS WSS listener is loopback-only. Public WSS ingress, DNS/SAN, TCP4/443 firewall/routing and external Agent connectivity are separate work under [issue #171](https://github.com/gitarman94/Euryphos/issues/171), before [Agent enrollment #53](https://github.com/gitarman94/Euryphos/issues/53).

This alpha does not qualify:
- Multi-node, multiple/separated NATS, HA or distributed database topology.
- External Agent connectivity.
- Native Windows or macOS workstation execution.
- Full production lifecycle, production rollback approval or all supported OS families.
- Full-system SELinux-Enforcing qualification solely by passing hosted container CI.

Do not widen the WSS listener, expose native NATS TCP 4222, disable TLS checks or weaken SSH algorithms to work around a limitation.

## Alpha test prerequisites

1. Use one disposable full Debian 13 systemd VM or bare-metal host with a recoverable snapshot. Do not use a production system or a host containing an existing Euryphos installation. The primary full-host acceptance profile requires SELinux Enforcing; do not switch it to permissive to obtain a pass.
2. Use a Linux amd64 administrator workstation for this first alpha. The Windows and macOS builds have only been cross-compiled.
3. Use OpenSSH 10.6+ on both the workstation and target. Setup requires hybrid KEX `mlkem768x25519-sha256` and composite host signature `ssh-mldsa44-ed25519`; public-key user authentication must use the same composite signature. Debian 13 stable OpenSSH 10.0p1 is too old; the runbook documents the supported backports path.
4. The target must have outbound HTTPS access to the Debian package mirrors, GitHub, `proxy.golang.org` and `sum.golang.org`. Keep Go checksum verification enabled and allow the pinned Go toolchain in `go.mod` to auto-select.
5. The operator must have root access or non-interactive `sudo -n`. Prepare a unique management IPv4 and the network values required by the runbook. For this server-only stage, do not expose Agent WSS externally.

See [the installer operator runbook](INSTALLER_OPERATOR_RUNBOOK.md) for the exact SSH configuration, composite key setup, candidate verification, workstation trust procedure and host preparation. Do not improvise alternate SSH algorithms.

## Alpha execution sequence

1. Snapshot the clean target. Confirm there is no prior Euryphos release, protected configuration/data footprint, service or partial installation. If the clean-target guard reports an existing or ambiguous footprint, stop.
2. On the workstation, obtain the exact candidate artifact from run #50835907829. Verify the included checksum manifest and run `./euryphos-setup-linux-amd64 -h`; then start Setup. Keep its terminal open.
3. Compare the temporary Setup root CA SHA-256 fingerprint printed by Setup with the certificate fingerprint before importing that temporary public root into the local browser trust store. Never bypass a browser certificate warning. Remove this temporary trust entry when Setup exits.
4. Connect to the Debian target from Setup. Independently verify the target's SSH host fingerprint before approving it. Confirm the negotiated hybrid KEX and composite host signature; do not accept classical fallback.
5. Review the clean-install plan. It must show one Server, local SQLite and mandatory co-located NATS. Confirm the target, account, port and host-key fingerprint are correct before approval.
6. Execute the first install once. Let Setup report each phase. Do not manually start services or edit protected files to force progress.
7. Complete the PKI steps in Setup. Confirm the NATS server certificate fingerprint before NATS activation. Confirm the Master mTLS peer fingerprints before Master activation. Verify readiness before creating the first administrator.
8. Record the final service and deployment state, manifest validation, SQLite integrity result, readiness outcome and Setup operation history. Keep logs redacted of keys, tokens, credentials and private certificate material.

## Stop and recovery rules

- On any unexpected error, interrupted SSH operation or `needs_inspection` result, stop. Do not blindly retry the install or start a second operation.
- Use Setup's read-only **Inspect first-install outcome** recovery path against the same SSH host, port, account and approved host-key fingerprint. Follow the UI's disposition. If it cannot prove the existing state, leave the host untouched and restore the VM snapshot.
- Do not remove the installer lock, delete recovery journals, edit the deployment manifest, hand-edit systemd units or manually rotate/revoke PKI material to recover.
- Restore the clean snapshot between destructive alpha repetitions unless Setup explicitly reports a validated recovery/rollback outcome.

## Alpha exit criteria

A successful first alpha pass requires all of the following on the real disposable target:
- Setup workstation/browser trust lifecycle is completed without bypassing certificate warnings.
- The SSH session negotiates only the required hybrid/composite algorithms and uses the independently approved host fingerprint.
- The protected first-install manifest and expected service identities/files are present and valid.
- Master, local SQLite and the pinned NATS service are installed and healthy.
- NATS activation and Master mTLS activation each follow explicit fingerprint confirmation.
- The Server independently reports required Master/NATS mTLS readiness.
- First administrator creation succeeds only after that readiness gate.
- A redacted evidence record is retained with the exact source SHA, candidate binary SHA, workstation OS/browser and target OS/OpenSSH versions, phase outcomes and test result.

A successful alpha pass is feedback for the next development iteration. It does not close the separate Gate 0, public WSS, Agent, full production, review or release-approval gates.
