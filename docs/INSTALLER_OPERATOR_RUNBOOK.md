# Euryphos Server — First-install qualification runbook

**Status: DRAFT — NOT YET CLEARED FOR OWNER EXECUTION**

**Installer source/CI status:** Server PR [#192](https://github.com/gitarman94/Euryphos/pull/192) is a draft installer-readiness change stacked on Server PR [#190](https://github.com/gitarman94/Euryphos/pull/190). The exact candidate pinned by this runbook is `273d75b2a3d000049ed4202f594f50c544b0b199` on branch `p0a-installer-serialization`. It includes the host-wide non-blocking installer mutex, lock-path ownership/mode/symlink checks, inherited lock-descriptor lifetime across synchronous child operations, and the bounded pre-lock package-manager prerequisite bootstrap for minimal Debian/RHEL-family images. Exact-head GitHub Actions workflow [#49640601812](https://github.com/gitarman94/Euryphos/actions/runs/49635655863) passed all jobs: Go tests/vet and installer/systemd/SELinux/package checks; Linux release packaging; pinned NATS mTLS and subject-authorization integration; NATS/provenance fail-closed guards; Server/PKI/Setup builds; Chromium ML-DSA trust lifecycle; Setup cross-compilation; OpenSSH 10.6p1 hybrid KEX/composite signatures; supply-chain/SBOM/license/vulnerability checks; and all seven minimal-image lock-prerequisite tests (Debian 13 slim, RHEL UBI 9/10, Rocky 9/10 and AlmaLinux 9/10). This is hosted CI/container evidence only. No owner-workstation qualification or actual Debian 13/RHEL systemd/SELinux host install/upgrade/recovery run has occurred. Keep this runbook DRAFT and do not use it on production or owner hosts. The first-install artifact/NSS scan remains bounded to two minutes and 64 KiB per output stream. Follow-on manifest inspection uses a two-minute whole-SSH-exchange deadline and 1 MiB + 4096-byte per-stream cap; live Master/SQLite inspection uses a 60-second whole-exchange deadline and 16 KiB per-stream cap. The live-inspection parser requires exactly one of each 15 expected records and exactly one final newline; it rejects missing, duplicate, unknown, malformed, blank, diagnostic, extra trailing and unterminated/truncated records. All inspection exchanges bound SSH channel creation, exec acknowledgement and command execution. On timeout, Setup closes SSH, marks the target disconnected, closes/clears workstation authentication resources and preserves verified target identity for a fresh host-key-verified reconnect. Incomplete or oversized responses remain unverified and cannot infer installed state or unlock PKI.

The first-install artifact/NSS response parser now requires exactly one marker record and exactly one terminal newline. It no longer trims SSH stdout or skips blank lines. Regression cases reject banners/diagnostics, blank or extra records, missing terminators, CRLF, whitespace-padded values, unknown/duplicate artifact names and truncation; the real isolated clean-target scanner output is passed through this parser in the integration test.

The preceding strict live-inspection parser source/test candidate `549c2049a3877c35a28095c79ceb0a5a83d7e72c` passed exact-head push and PR Go validation [#49576377605](https://github.com/gitarman94/Euryphos/actions/runs/49576377605), [#49576391397](https://github.com/gitarman94/Euryphos/actions/runs/49576391397). The previously validated docs-only Server PR head `727586119cd6be4f506819c2676281324240b608` also passed push/PR validation and paired pinned-NATS lifecycle [#49577726604](https://github.com/gitarman94/Euryphos/actions/runs/49577726604), [#49577745037](https://github.com/gitarman94/Euryphos/actions/runs/49577745037), [#49577745029](https://github.com/gitarman94/Euryphos/actions/runs/49577745029). The subsequent status-only documentation revision `97778fcfa438aa5e5965ac7267b1e9b6f5035446` also passed exact-head push/PR/NATS validation [#49579197830](https://github.com/gitarman94/Euryphos/actions/runs/49579197830), [#49579218629](https://github.com/gitarman94/Euryphos/actions/runs/49579218629), [#49579218599](https://github.com/gitarman94/Euryphos/actions/runs/49579218599). All three jobs passed: Go tests/vet, installer/systemd/SELinux/package checks, Server/PKI/Setup builds, Chrome/NSS ML-DSA trust lifecycle and Setup cross-compilation; OpenSSH 10.6p1 hybrid/composite interoperability; and SBOM/license/vulnerability scanning. The source/test candidate is the pinned build revision; subsequent branch updates are documentation-only. The paired pinned-NATS Server/Agent certificate lifecycle also passed on this PR candidate in [#49576391359](https://github.com/gitarman94/Euryphos/actions/runs/49576391359). **These are hosted CI/fixture results only; they do not authorize operator execution or satisfy workstation/host qualification.** The runbook remains DRAFT pending maintainer review and actual owner-workstation qualification.

This document records the intended operator path for one disposable Debian 13 qualification host. It is being written as part of P0-A installer / first-install readiness. It has not yet passed a complete end-to-end host test. Do not use it on a production system, and do not treat an install command or a green CI run as proof that the deployment is Ready.

The operator should not begin the Debian 13 Gate 0 host test until this runbook is checked against the exact Setup build, automated install/activation tests pass, and the project explicitly changes this status to **READY FOR DISPOSABLE-HOST TEST**.

## Automated browser trust regression — CI evidence only

The exact PR #192 candidate pinned below, `273d75b2a3d000049ed4202f594f50c544b0b199`, passed the Setup browser trust-lifecycle validation in the complete exact-head workflow [#49640601812](https://github.com/gitarman94/Euryphos/actions/runs/49635655863). The validation job built Server, PKI helper and Setup; exercised Chromium/NSS ML-DSA trust lifecycle; cross-compiled Setup; and passed Go tests/vet, installer/systemd/SELinux/package tests, Linux packaging and live NATS mTLS integration. The isolated CI browser uses Playwright 1.66.0 and Google Chrome for Testing 159.0.8154.59. It verifies rejection before the matching temporary ML-DSA root is trusted, UI access after exact-root import, rejection after trust removal, and a new ephemeral root after Setup restart. The Chrome setup action is pinned to verified signed release commit `48ad923757ca74d66703209fe939badbdf80f2f4`. OpenSSH hybrid/composite interoperability, supply-chain scanning and all seven minimal-image prerequisite jobs also passed in the same workflow.

This is an automated headless CI regression, not a qualification of the operator's workstation, browser profile, local trust store, process restart/reconnect workflow, or a real Debian target. The owner-workstation steps below remain mandatory. The runbook remains DRAFT and is not authorized for execution.

## 1. What the installer currently is

There are two different programs involved:

- **Workstation Setup:** `cmd/euryphos-setup`, a temporary loopback-only HTTPS browser UI that runs on the administrator's workstation. It connects to the remote Linux server over SSH. It is not installed as a permanent service.
- **Target installer:** `scripts/install.sh`, which Setup transfers to the target over the verified SSH session. Setup pins the Server source commit and the exact installer-script SHA-256 in the reviewed plan. The target source-builds the Server.

This is a development/qualification source-build workflow, not a signed downloadable release.

The clean-install path has two stages:

1. Install the Master service, local SQLite layout, systemd units and pinned NATS Server v2.15.3 runtime.
2. Complete the required PKI/NATS setup. NATS stays disabled/stopped until its server identity and protected configuration are installed. Then NATS is activated by confirming its exact certificate fingerprint, the Master mTLS client is activated by confirming both exact fingerprints, readiness is verified, and only then can the first administrator be created.

**NATS is mandatory.** A base installer exit code is not a completed or Ready Euryphos deployment. The README's direct `curl | bash` development example is not a substitute for this Setup sequence.

Before taking the Euryphos mutex, the installer may perform one narrowly scoped package-manager bootstrap if a supported minimal OS image lacks the required lock tools or package-manager frontend. It installs only missing `util-linux` (for `flock`), `coreutils` (for `stat`), and—on a RHEL/Rocky/Alma minimal image that exposes `microdnf` but not full `dnf`—the `dnf` frontend required by the existing RHEL package adapter. Debian uses APT; RHEL-family hosts use DNF when available or `microdnf` on minimal images. The package manager's own transaction lock protects this prerequisite operation, and repository/package signature verification remains enabled. This pre-lock exception must not alter Euryphos release files, configuration, databases, identities, services, systemd state, or deployment manifests. Any package bootstrap failure aborts before Euryphos host-state mutation.

After that prerequisite transaction, the target installer serializes every Euryphos mutating action with the host-wide non-blocking lock `/run/euryphos-installer.lock`. It verifies that the lock directory is owned by the effective user and is not group/world-writable, rejects symlinked lock paths, verifies regular-file ownership, and keeps the lock file owner-only (`0600`). A concurrent operation or unsafe lock path must stop the installer; do not remove the lock file or bypass the check to force progress. The main installer shell retains FD 9; synchronous child processes inherit the same locked open-file description. If the owner shell is interrupted while a foreground child continues, that child keeps the mutex until it exits. The production regression kills the owner shell during a child operation, confirms a competing installer is still rejected, and confirms release after the child completes. The installer and sourced helpers were audited for detached/background operations; none was found.

## 2. Qualification target and network preparation

Use a disposable **full Debian 13 systemd VM** with a recoverable snapshot. The primary qualification profile requires SELinux Enforcing; do not use permissive mode to obtain a pass. Proxmox LXC is a separate compact-profile test, not a substitute for the full-system run.

Starting resource baseline: 2 vCPU, 2 GiB RAM, 10 GB total disk and 5 GB free. More capacity is recommended.

Prepare the following before Setup:

- The target is reachable from the workstation over SSH.
- The target can reach the Debian package mirrors, GitHub over HTTPS/TCP 443, and the configured Go module proxy/checksum services over HTTPS. With the default Go settings these are `proxy.golang.org` and `sum.golang.org`; allow the corresponding endpoints through your outbound policy. The source installer uses the Go package from the distribution only as a bootstrap (Go 1.23 or later), then selects the exact toolchain declared by the pinned Server `go.mod` (Go 1.27.5 on this PR branch) using `GOTOOLCHAIN=auto`. Go's normal module checksum verification must remain enabled: do not set `GOSUMDB=off` or force `GOTOOLCHAIN=local`.
- The operator has root access or a non-root account with non-interactive `sudo -n` privileges. Setup does not retain an interactive sudo prompt for remote commands.
- Reserve a management IPv4 address for Master HTTPS and a distinct Agent-ingress IPv4 address for NATS WSS. They may be two addresses on one NIC, including a configured IP alias; two physical NICs are not required for this single-node test.
- Preferred layout: Master HTTPS on `<management-ip>:443` and NATS WSS on `<agent-ingress-ip>:443`. The two processes cannot share one local IP:443. If only one IP is available, keep NATS WSS on that address at TCP 443 and place Master HTTPS on another port other than 80.
- Create one DNS A record for the NATS ingress FQDN, resolving exclusively to the selected Agent-ingress IPv4. For this initial run, do not publish extra A/AAAA records that point elsewhere. Create/confirm the Master HTTPS DNS name separately.
- Allow inbound TCP 443 to the target's NATS ingress IP and inbound SSH from the administrator workstation. Allow the test Agent host outbound TCP 443 to the NATS ingress. Do not expose native NATS TCP 4222 or other internal listeners publicly.

Example address plan (replace every documentation address/name):

| Purpose | Example |
|---|---|
| Master HTTPS | `192.0.2.10:443` |
| NATS WSS ingress | `192.0.2.11:443` |
| NATS DNS SAN / Agent URL | `nats.example.test` |
| Server hostname | `master.example.test` |

The example IPs above are documentation-only and must not be copied literally.

## 3. SSH prerequisites — target server only

Setup's SSH client is used only for administrator workstation → Server infrastructure installation/maintenance. **Agents never use SSH and receive no SSH keys, credentials or trust material.**

The current Setup branch requires:

- KEX: `mlkem768x25519-sha256`
- Host signature: `ssh-mldsa44-ed25519`
- If public-key user authentication is selected, the user key must also be `ssh-mldsa44-ed25519`.
- Password authentication is supported only inside the already-established hybrid-protected SSH session.

Debian 13 stable OpenSSH 10.0p1 is below the composite-signature requirement. Debian `trixie-backports` currently publishes OpenSSH 10.6p2. Use the official Debian backports instructions and package metadata:

- [Debian Backports instructions](https://backports.debian.org/Instructions/)
- [Debian trixie-backports openssh-server](https://packages.debian.org/trixie-backports/openssh-server)
- [Debian trixie-backports sshd_config(5)](https://manpages.debian.org/trixie-backports/openssh-server/sshd_config.5.en.html)
- [Debian trixie-backports ssh-keygen(1)](https://manpages.debian.org/trixie-backports/openssh-common/ssh-keygen.1.en.html)

On the disposable target, add the official backports source if it is not already configured:

```bash
sudo tee /etc/apt/sources.list.d/debian-backports.sources >/dev/null <<'EOF'
Types: deb
URIs: http://deb.debian.org/debian
Suites: trixie-backports
Components: main
Signed-By: /usr/share/keyrings/debian-archive-keyring.gpg
EOF

sudo apt-get update
sudo apt-get install -y -t trixie-backports \
  openssh-server openssh-client openssh-sftp-server openssh-common
```

Keep an existing SSH session open and ensure hypervisor/console access before changing the daemon configuration. Preserve existing host keys; add the required composite host key rather than replacing the existing keys:

```bash
sudo test -s /etc/ssh/ssh_host_mldsa44_ed25519_key || \
  sudo ssh-keygen -t mldsa44-ed25519 \
    -f /etc/ssh/ssh_host_mldsa44_ed25519_key -N ''

# Debian's default sshd_config includes this drop-in directory. Confirm it
# before relying on the file below.
grep -Fq 'Include /etc/ssh/sshd_config.d/*.conf' /etc/ssh/sshd_config || { echo 'Required Debian sshd_config.d include is missing; stop and inspect the SSH configuration.' >&2; exit 1; }

sudo tee /etc/ssh/sshd_config.d/90-euryphos-pqc.conf >/dev/null <<'EOF'
HostKey /etc/ssh/ssh_host_mldsa44_ed25519_key
KexAlgorithms mlkem768x25519-sha256
HostKeyAlgorithms ssh-mldsa44-ed25519
PubkeyAcceptedAlgorithms ssh-mldsa44-ed25519
EOF
sudo chmod 0644 /etc/ssh/sshd_config.d/90-euryphos-pqc.conf

sudo sshd -t
sudo sshd -T | grep -E '^(hostkey|kexalgorithms|hostkeyalgorithms|pubkeyacceptedalgorithms) '
sudo ssh-keygen -lf /etc/ssh/ssh_host_mldsa44_ed25519_key.pub
```

Confirm the effective output includes the ML-DSA host-key path, KEX `mlkem768x25519-sha256`, and singleton host/user signature policies `ssh-mldsa44-ed25519`. Confirm the host-key fingerprint through the hypervisor console or another trusted channel. Keep the existing SSH session open and ensure console access. Reload `ssh` only after the configuration validates:

```bash
sudo systemctl reload ssh
```

For the first Setup qualification, use a composite private-key file rather than assuming the workstation SSH agent supports this signature. The workstation must also have an OpenSSH 10.6+ `ssh-keygen` to create the key. Generate it on the workstation and install only its public half into the target account's `authorized_keys`:

```bash
ssh-keygen -t mldsa44-ed25519 -f ~/.ssh/euryphos-setup
```

Select **Private key on this workstation** in Setup and provide that private-key path. Password authentication is also possible only when the target sshd already permits it; it is still protected inside the required hybrid SSH session. Do not enable classical host/user signatures or weaken sshd algorithms to make an old client work.

## 4. Build and start Setup on the workstation

This runbook pins the complete Server PR #192 candidate at commit `273d75b2a3d000049ed4202f594f50c544b0b199` on branch `p0a-installer-serialization`. This exact head includes the artifact/NSS and live-inspection response parser hardening, real clean-target scanner regression, installer mutex and lock-path security checks, bounded package-manager bootstrap for minimal images, inherited lock-descriptor lifetime across synchronous child operations, and the corresponding regression tests. Its exact-head workflow [#49640601812](https://github.com/gitarman94/Euryphos/actions/runs/49635655863) passed the full Server validation job, OpenSSH 10.6p1 hybrid/composite interoperability, supply-chain/SBOM/license/vulnerability scanning, and all seven Debian/RHEL/Rocky/AlmaLinux minimal-image prerequisite jobs. It is unmerged draft-PR code, not a release artifact; the workflow is hosted CI/container evidence and does not authorize owner-workstation or real-host execution.

The pinned Setup source uses a short-lived ML-DSA-44 root CA and separately keyed ML-DSA-44 localhost server leaf; only the public root certificate is written to a temporary PEM file, and the CA private key remains in process memory. Setup closes pending SSH authentication material and remote sessions on graceful shutdown and unexpected listener failure. It removes its public root PEM on process exit, with an explicit terminal warning if removal fails. Browser trust-store removal remains a separate mandatory operator action. The read-only recovery scanner recognizes a genuinely clean target while retaining strict checks for partial installs; only `getent` status 2 means an identity is absent. Service-group isolation reuses verified passwd lookups. Setup journals inspection-only state for dirty or unverifiable targets, consumes/quarantines superseded plans, binds inspection to the exact SSH host/port/account/fingerprint, and repeats the scan before approval and pre-execution. The remote shell installer independently guards both first-install entry and service-account creation. Regressions cover partial NATS state, post-review artifact creation, malformed scanner output, exact-target recovery, journal persistence, NSS errors, group isolation, SSH timeout/output limits, Setup cleanup and temporary-root cleanup. The runbook remains DRAFT; hosted CI does not authorize operator execution.

Build exactly this source revision; do not follow a moving branch.

```bash
git clone --single-branch --branch p0a-installer-serialization \
  https://github.com/gitarman94/Euryphos.git
cd Euryphos
git checkout --detach 273d75b2a3d000049ed4202f594f50c544b0b199

test "$(git rev-parse HEAD)" = "273d75b2a3d000049ed4202f594f50c544b0b199"
go version

mkdir -p bin
go build -trimpath -o bin/euryphos-setup ./cmd/euryphos-setup
./bin/euryphos-setup
```
The repository pins Go toolchain 1.27.5. Build with that toolchain. A build may download the pinned Go toolchain and Go modules through the configured Go proxy; standard checksum-database verification remains enabled. The target installer follows the same pinned `go.mod` toolchain when source-building Server and PKI. The program prints:

- The local HTTPS URL to open in the workstation browser.
- The temporary Setup root CA SHA-256 fingerprint and its public PEM path. The fingerprint is calculated over the root certificate's DER encoding, not the PEM file bytes.
- The local SSH known-hosts path.

Keep the terminal open while using Setup. The local server leaf is signed by a temporary, path-length-zero ML-DSA-44 root CA. The root CA and server leaf each use ML-DSA-44 keys and signatures; the TLS handshake additionally requires TLS 1.3 with the configured X25519MLKEM768 hybrid key exchange. Chrome 150 or later supports ML-DSA certificates in private PKI hierarchies ([Google Chrome release notes](https://support.google.com/chrome/a/answer/10314655)); Mozilla reports Firefox post-quantum TLS authentication is usable for private certificate infrastructures ([Mozilla's post-quantum transition update](https://blog.mozilla.org/en/mozilla/post-quantum-transition/)). Verify the actual browser version/build on the workstation before use; the automated Go TLS test does not replace the browser test. Compare the root certificate SHA-256 fingerprint (the DER certificate fingerprint printed by Setup) against the exact imported root before trusting it. Never bypass a certificate warning, import a leaf as a trust anchor, or proceed when the fingerprint differs. A browser that cannot negotiate/validate the ML-DSA-44 chain and hybrid group must fail closed; there is no ECDSA or classical fallback.

**Chrome on Linux:** Open `chrome://certificate-manager` and use the local-trust/Authorities area to import the public root CA file printed by Setup. Inspect its certificate details and confirm the SHA-256 fingerprint equals the Setup terminal value before adding trust; enable trust only for TLS server authentication. Chrome's local trust decisions apply to TCP connections, which is what this loopback Setup listener uses. On Linux Chromium uses an NSS shared database; if the built-in manager is unavailable, use the NSS procedure below. Since Chromium M146 the default is `$HOME/.local/share/pki/nssdb`; if the older `$HOME/.pki/nssdb` already exists, Chromium continues using that database. See the [Chromium Linux certificate-management instructions](https://chromium.googlesource.com/chromium/src.git/+/dd6626cdd58e0ccd306599507de9a47e5a2573e9/docs/linux/cert_management.md).

```bash
sudo apt-get install -y libnss3-tools
if [ -f "$HOME/.pki/nssdb/cert9.db" ]; then
  NSS_DB="$HOME/.pki/nssdb"
else
  NSS_DB="$HOME/.local/share/pki/nssdb"
fi
mkdir -p "$NSS_DB"
if [ ! -f "$NSS_DB/cert9.db" ]; then
  certutil -d "sql:$NSS_DB" -N --empty-password
fi
ROOT_CERT='<paste the exact temporary public root PEM path printed by Setup>'
ROOT_FP='<paste the 64-character SHA-256 root fingerprint printed by Setup>'
ROOT_NICK="Euryphos-Setup-${ROOT_FP:0:16}"
# OpenSSL 3.5+ is required here for ML-DSA X.509 parsing. Fail closed if
# the DER fingerprint cannot be computed or differs from Setup's output.
OPENSSL_VERSION="$(openssl version | awk '{print $2}')"
case "$OPENSSL_VERSION" in
  3.5.*|3.6.*|4.*) ;;
  *) echo "ERROR: OpenSSL 3.5+ is required for ML-DSA X.509 fingerprint validation (found $OPENSSL_VERSION)" >&2; exit 1 ;;
esac
ACTUAL_ROOT_FP="$(openssl x509 -in "$ROOT_CERT" -outform DER | sha256sum | awk '{print $1}')"
if [ "$ACTUAL_ROOT_FP" != "$ROOT_FP" ]; then
  echo 'ERROR: temporary Setup root fingerprint does not match Setup output' >&2
  exit 1
fi
certutil -d "sql:$NSS_DB" -A -t 'C,,' -n "$ROOT_NICK" -i "$ROOT_CERT"
certutil -d "sql:$NSS_DB" -L -n "$ROOT_NICK"
```

The `C,,` trust flag marks this certificate as a CA trusted to issue TLS server certificates; do not use the self-signed-server `P,,` flag. This command-line fingerprint check requires OpenSSL 3.5 or newer with ML-DSA X.509 support. If unavailable, stop and use the browser certificate-details view to compare the fingerprint manually; do not skip the comparison or fall back to a classical certificate. Restart Chrome after the import. If the root cannot be imported or the resulting TLS chain is rejected, stop; do not use a warning bypass or another signature algorithm.

**Firefox:** Open Settings → Privacy & Security → Certificates → View Certificates → Authorities → Import. Select the public root PEM, enable only “Trust this CA to identify websites,” and confirm. Restart Firefox. After Setup exits, remove this exact root from Authorities and restart the browser again. Do not import the server leaf or enable email/object-signing trust.

**Cleanup is mandatory:** after closing Setup, remove the temporary root from the browser trust store. For the Linux Chrome NSS database, use the same `NSS_DB` and `ROOT_NICK` values from the import shell:

```bash
certutil -d "sql:$NSS_DB" -D -n "$ROOT_NICK"
if certutil -d "sql:$NSS_DB" -L -n "$ROOT_NICK" >/dev/null 2>&1; then
  echo 'ERROR: temporary Euryphos Setup root is still trusted' >&2
  exit 1
fi
```

Setup attempts to remove the temporary PEM file on every process exit. If filesystem permissions or another OS error prevents removal, Setup prints a visible warning with the exact path; verify that path is absent before considering workstation cleanup complete. The PEM contains only the public root certificate, but it is still temporary trust material and should not be left behind. Browser trust-store entries are separate and are not removed by Setup; verify removal of the exact root entry before considering workstation cleanup complete.

The Go `crypto/mldsa` package is part of the pinned Go 1.27.5 toolchain. Go documents that the package is unavailable in the Go FIPS 140-3 module v1.0.0 and available in v1.26.0 or later. Confirm the exact FIPS module/policy configuration used for the workstation build; if ML-DSA is unavailable under that policy, stop rather than substitute a classical certificate.

## 5. Connect, inspect and install the Basic profile

In the Setup browser UI:

1. Enter the target hostname/IP, SSH port (normally 22), and administrator account.
2. Select password, a workstation private key, or the workstation SSH agent. For public-key authentication, only the composite ML-DSA-44/Ed25519 key is accepted.
3. On the first connection, compare the displayed SSH host-key fingerprint with the value confirmed at the target console. Trust it only when it matches. A changed host key is rejected; do not bypass that check.
4. Inspect the target preflight. Resolve any OS, resource, package-mirror, GitHub/TCP443, sudo, systemd or management-port issue before continuing.
5. Select **Basic · single-node Master + SQLite + required NATS**. Enter the explicit Master HTTPS management IPv4:port. Use the selected management IP; do not use a wildcard address. Confirm the same IP:port is not assigned to NATS WSS.
6. Generate the plan, review its target, source commit, installer SHA-256, network binding and action list, then approve the exact plan.
7. Monitor the Setup installation progress and retain the complete terminal and browser logs. The target is not Ready when this base installation step finishes.

The target-side source build is pinned by the reviewed plan. Setup currently resolves the Server `main` commit at plan creation and pins the installer script bytes separately; the local Setup application's branch/commit is a distinct controller version. Record both source identities.

### 5.1 Recover after Setup is interrupted or restarted

Do not approve a replacement plan or rerun the old operation when a Setup install ends with an uncertain outcome.

1. Restart the same Workstation Setup build under the same workstation OS user/profile. Setup stores its durable journal at `<os.UserConfigDir()>/Euryphos/Setup/operations.json`; on Linux this is `${XDG_CONFIG_HOME:-$HOME/.config}/Euryphos/Setup/operations.json` (when `XDG_CONFIG_HOME` is unset, it defaults to `$HOME/.config`), and on Windows it is `%AppData%\Euryphos\Setup\operations.json`. On Unix-like workstations, Setup creates the containing directories with mode 0700 and the journal with mode 0600; on Windows, preserve the current user's profile ACLs. Do not run the restarted app under root or a different workstation user, delete/move the journal, or replace it with a backup; doing so changes or loses the operation history.
2. Reconnect to the original target using the same hostname/IP, SSH port, account and host-key fingerprint. If the fingerprint changed, stop and verify the host identity through the target console or another trusted channel. Confirm the supported browser validates the ML-DSA-44 server leaf through the temporary root CA and establishes TLS 1.3 X25519MLKEM768; after Setup exits, remove the exact root trust entry and verify it is gone. Never accept a classical certificate or group fallback.
3. Open **Recent Setup operations** and select **Inspect first-install outcome** for the interrupted operation. This is a read-only inspection; the consumed plan is never replayed.
4. Interpret the result:
   - **Clean:** Setup found no Euryphos install/config/data paths, systemd units, NATS runtime or service identities. The journal records `inspected_clean`. Generate a *new* plan, review its exact target/source/actions and approve it before another install attempt.
   - **Installed:** Setup validates the service-owned euryphos:euryphos mode-0600 deployment manifest and single-node SQLite profile; installer-created release/config/data parent directories and exact ownership/modes; the protected root-only environment file; the active current release link resolved to one direct child of the protected releases tree; active Server/PKI executable ownership/modes; the pinned NATS v2.15.3 runtime metadata, archive digest and exact architecture-specific upstream URL (including non-symlink metadata files and approved modes); service-account group isolation; protected NATS directories/systemd units; the enabled and active Master service; the running executable/release identity; explicit management-IP TLS health; and SQLite integrity. Setup restores only the verified base-install state. Continue through NATS configuration, fingerprint-confirmed NATS activation, fingerprint-confirmed Master mTLS activation and readiness; first-administrator creation remains blocked until those checks pass.
   - Before restoring installed state, Setup also validates that installer-created release, config and data parent directories are real non-symlink paths with expected owner/group/modes; checks the root-only environment file; constrains the resolved active release pointer to one direct child of the protected releases directory; and verifies active release directory and executable ownership/modes. The manifest is owned by euryphos:euryphos with mode 0600, not root-owned. Any mismatch remains partial/uncertain and is not automatically repaired.
   - **Partial/uncertain or inspection error:** Stop. Keep the host and workstation journal intact, retain the logs and obtain maintainer review. Do not delete files, remove service accounts, clean up NATS, manually edit the manifest or create a replacement plan.

For a clean-install plan request, Setup performs a full read-only artifact inventory before downloading the installer. A dirty or uninspectable target creates a durable inspection-only record (with no fabricated plan digest, source commit or installer hash), or consumes/quarantines the prior reviewed plan for the same connected target. The operation appears in Recent Setup operations with the read-only **Inspect first-install outcome** action. The scan covers Euryphos/NATS paths, systemd units and service identities. Inspection must use the exact original SSH host, port, account and verified host-key fingerprint. A partial result remains blocked; only an explicit clean disposition releases the target for a new reviewed plan. Setup then repeats the full inventory after the operator submits approval and immediately before it persists approval or transfers any installer bytes. A dirty or uninspectable second scan consumes/quarantines that plan. The Setup browser client refreshes Recent Setup operations after either blocked request and clears/disables the stale approval control when the server marks the plan inspection-required. The shell guard rejects unknown modes and only permits the internal upgrade state reached through reinstall --preserve-data; reinstall --purge becomes a guarded clean install. Do not bypass this gate by restarting Setup, reconnecting through another hostname, deleting journal entries, or creating another plan before inspection.

5. If the target is not the exact original SSH host/port/account/fingerprint, the inspection is rejected before a remote command is issued. Resolve the identity mismatch before continuing.

The recovery workflow, protected parent/release checks and manifest ownership checks passed exact-source-head CI on `2303409021886385fdf75dee8b74090a62017662`: Go validation, full tests/vet, Linux packaging, Server/PKI/Setup builds and cross-compilation, installer/deployment/systemd/SELinux and RHEL safety checks, OpenSSH 10.6p1 hybrid/composite interoperability and supply-chain/SBOM/license/vulnerability validation ([#49370120750](https://github.com/gitarman94/Euryphos/actions/runs/49370120750)); paired pinned-NATS Server/Agent integration ([#49370131478](https://github.com/gitarman94/Euryphos/actions/runs/49370131478)). The clean-target regression executes the real scanner through its inventory/clean branch with production paths redirected to a temporary filesystem and an isolated `getent` stub; it asserts the exact parseable `none` marker. The read-only scan also verifies the real non-symlink `/opt/euryphos`, releases and components parent directories, `/etc/euryphos`, and `/var/lib/euryphos`, deployment and backups directories with exact ownership/modes installed by `install.sh`; the root:root 0600 environment file; the active release pointer resolving to one direct protected releases child; active release directory and Server/PKI executable ownership/modes; the service-owned euryphos:euryphos mode-0600 manifest and protected data directories; dedicated Master/NATS primary and supplemental group isolation; `/etc/euryphos/nats` root:nats 0750, `/var/lib/nats` nats:nats 0700, root:root 0644 systemd unit files, and root-owned pinned NATS v2.15.3 runtime metadata, archive digest, exact architecture-specific upstream URL, non-symlink status for LICENSE, VERSION, ARCHIVE_SHA256 and UPSTREAM_URL, exact amd64/arm64 upstream URL mapping, file modes and binary version. Setup's read-only health probe uses the explicit configured Master management IPv4 and confirms that address is assigned on the target; wildcard fallback and loopback assumptions are not accepted. Runbook maintainer review and manual workstation restart/UI qualification are still pending. These steps are not authorized for owner execution and do not replace the required disposable Debian 13/systemd/SELinux test.

## 6. Complete required PKI and NATS activation

The next UI stage is not optional. Do not create the first administrator until Setup's NATS readiness inspection succeeds.

### 6.1 Master HTTPS identity

The base installer provisions a self-signed Master HTTPS identity if a valid existing/customer-issued identity is not supplied. Verify the server name/certificate identity from the target and explicitly establish trust in the matching public certificate or customer CA before opening the Main Console. Never bypass hostname or certificate verification.

### 6.2 Establish the Euryphos two-tier CA (when using Euryphos-managed PKI)

The Setup UI's **Optional: Euryphos two-tier private CA** workflow is for deployments using the Euryphos-managed CA. Customer-PKI deployments can instead use their existing customer-issued chain and trust root.

For the Euryphos-managed test path:

1. Run Setup on a trusted administrator workstation separate from the Master.
2. Create the offline root using a passphrase of at least 16 characters. Download the public root certificate and encrypted root-key export.
3. Back up the encrypted private-key export offline. Keep the passphrase separately. Never copy the offline root private key to the Master.
4. Generate/retrieve the online intermediate CSR on the Master; download it.
5. Sign the CSR locally on the trusted Setup workstation with the offline root.
6. Install the public issuing chain on the Master. The online intermediate signing key remains root-only on the Master; the offline root does not.

Do not proceed until the public root and intermediate chain are backed up and the operator can identify which trust bundle will be supplied to the external Agent.

### 6.3 Issue or import internal service certificates

After installation, Setup reads the protected manifest and displays the generated deployment ID and Master node ID in the PKI section. It pre-populates and locks the matching fields; use the displayed values and do not invent or substitute identifiers.

Create/provision the following role identities using Setup's **Internal service identities** panel:

| Role | Service / purpose | SAN requirements |
|---|---|---|
| NATS listener | `nats` / internal service server | Exactly one Agent-facing DNS SAN; IP SANs `127.0.0.1` and the dedicated NATS ingress IPv4 |
| Master NATS client | `master` / internal service client | No server SAN required |
| NATS auth-callout responder | `nats-auth` / internal service client | Setup's NATS configure operation provisions or verifies this dedicated identity before writing broker configuration |

For each required identity, generate/retrieve the CSR. When using the Euryphos-managed intermediate, use the Setup issuance action; with customer PKI, sign the CSR outside Euryphos and import the leaf-first certificate chain and matching trust bundle. Private keys are generated and retained on the Master; do not export them.

For the NATS listener identity, use the single DNS name that the Agent will connect to and exactly two IP SANs: loopback plus the selected NATS ingress IPv4. Native Master-to-NATS TLS stays on `127.0.0.1:4222`. NATS Agent WSS is the dedicated ingress IP at TCP 443.

### 6.4 Configure and activate NATS

1. In the NATS service configuration section, verify the service/deployment/node identity and SAN fields.
2. Click **Validate and write protected NATS configuration**. The expected target config path is `/etc/euryphos/nats/nats.conf`; Setup must report direct NATS TLS termination, local native listener `127.0.0.1:4222`, and the selected dedicated WSS ingress IP on TCP 443. This action writes configuration; it does not itself start the service.
3. Copy the SHA-256 fingerprint of the NATS server leaf certificate from the issuance/import result.
4. Enter that exact 64-character fingerprint and select **Confirm fingerprint and activate NATS service**.
5. Require Setup to report the NATS service enabled/active and the authorized mTLS publish/subscribe probe successful. If activation fails or is interrupted, use the explicit Setup recovery/inspection flow; do not hand-edit the activation journal or simply re-run activation.

### 6.5 Activate the Master mTLS client

1. Copy the exact SHA-256 fingerprints for the NATS server leaf and the Master→NATS client leaf.
2. Enter both in **Master NATS client activation**.
3. Select **Confirm both fingerprints and enable Master NATS client**.
4. Require the receipt to confirm `euryphos.service` active, `messaging=nats-mtls`, both exact fingerprints and a fresh authorized mTLS publish/subscribe probe.
5. Select **Inspect NATS readiness**. The deployment must not proceed to primary-admin creation while any readiness field is false or an activation journal is pending.

### 6.6 Create the first primary administrator

Only after NATS and Master mTLS readiness pass should the first-admin controls become available. Create the primary administrator through Setup, record the HTTPS Console URL and complete the first login using the verified Master certificate identity.

## 7. External Agent validation (after the Server is Ready)

The Agent installer is maintained separately. Use one disposable Linux endpoint outside the Server VM so the test proves the actual external DNS, firewall and TCP443 path.

Current Agent README install form (development/testing only; confirm #173 configuration cleanup before final release):

```bash
sudo apt-get update
sudo apt-get install -y ca-certificates curl

curl -fsSL https://raw.githubusercontent.com/gitarman94/Euryphos-Agent/main/scripts/install.sh | \
  sudo bash -s -- install \
    --server-url https://<verified-master-fqdn> \
    --nats-url wss://<nats-ingress-fqdn>:443 \
    --nats-ca-file /etc/euryphos/broker-ca.pem \
    --nats-deployment-id <deployment-id> \
    --nats-broker-identities spiffe://euryphos/<deployment-id>/<node-id>/nats
```

Before running this, copy only the public CA trust bundle required to validate the NATS certificate to the Agent host at the exact `--nats-ca-file` path. Never copy any private CA/service key. Supply the bootstrap credential through the Agent installer's hidden prompt or its documented environment variable; do not put it in shell history, command arguments or shared logs. The present Agent config/installer still requires the legacy `--server-url` value while #173 retires unused HTTP compatibility plumbing; this is not an approved Agent management fallback and must not be exercised as one.

Acceptance for this stage:
- The Agent resolves the NATS FQDN exclusively to the ingress IPv4 and connects outbound to TCP 443.
- NATS terminates WSS directly and the negotiated TLS profile is TLS 1.3 with the approved hybrid group `SecP384r1MLKEM1024`; classical-only and TLS 1.2 attempts fail.
- The Agent enrolls via the restricted NATS bootstrap, receives its Server-assigned identity and establishes a certificate-authenticated NATS session.
- Server readiness and Agent connection state are visible; no Agent-to-Master HTTPS management fallback is used.

## 8. Evidence to preserve and return

Retain evidence from the disposable target only. Do not include passwords, bootstrap credentials, private keys, encrypted-root passphrases, private certificate material or authorization tokens.

Record:

- Setup branch and exact Setup source SHA; Server source SHA pinned in the approved plan; installer SHA-256.
- Debian `/etc/os-release`, architecture, kernel, systemd version, Go version and OpenSSH package/version.
- Effective SSH KEX/host-signature lists and the out-of-band verified host-key fingerprint (public metadata only).
- Management and NATS ingress IPv4 addresses, DNS records/resolutions, firewall rules and public TCP443 reachability.
- Setup plan ID/digest, source actions and progress output.
- NATS binary version and SHA-256, NATS systemd status, active listeners and SELinux domain/port-label/AVC review.
- NATS and Master mTLS activation receipts with certificate fingerprints only, `/api/ready` result, and first-admin readiness result.
- External Agent installer exit status, enrollment/session result, actual negotiated TLS version/group, and evidence of downgrade rejection.
- Restart, reboot, interrupted-activation and recovery results. Preserve pending journals and logs when recovery is incomplete; do not delete them to produce a clean result.

Do not upload `/etc/euryphos/pki`, private-key files, secret environment files, full database contents or the Setup workstation's local journal to GitHub. Collect only approved public certificate metadata, fingerprints, redacted logs and command output.

## 9. Stop conditions

Stop and preserve evidence if any of the following occurs:

- Setup reports a changed/unverified SSH host key or fails hybrid KEX/composite host-signature negotiation.
- The target IP/port layout conflicts, DNS resolves to an unexpected address, or the NATS ingress certificate SAN does not match.
- NATS is not active and passing the authorized mTLS probe.
- Master health/readiness fails after NATS activation, or `messaging=nats-mtls` cannot be verified.
- A first-admin action is enabled while NATS/Master mTLS readiness is false.
- Setup/SSH is interrupted and a durable recovery journal remains pending or rollback is incomplete.
- An Agent attempts to use Master HTTPS as its management data plane, or the external WSS session negotiates a classical-only/TLS1.2 profile.

Do not force activation, edit private PKI/configuration files manually, delete recovery journals, disable certificate verification or change security settings to make the test pass.

## 10. Current execution instruction

**No operator execution is requested yet.** The current source/test candidate is Server PR #192 commit `273d75b2a3d000049ed4202f594f50c544b0b199` on branch `p0a-installer-serialization`. Exact-head workflow [#49640601812](https://github.com/gitarman94/Euryphos/actions/runs/49635655863) passed every job: full Go validation/tests/vet and installer regression; Linux packaging; pinned NATS mTLS/authorization integration; Server/PKI/Setup builds and Chromium/NSS ML-DSA trust lifecycle; Setup cross-compilation; checksum-pinned OpenSSH 10.6p1 hybrid/composite interoperability; supply-chain/SBOM/license/vulnerability checks; and all seven minimal-image prerequisite tests. This is an unmerged draft-PR CI candidate, not a release artifact or authorization to install. No owner-workstation or actual Debian 13/systemd/SELinux host qualification has been completed. Do not build or run it on an owner or production host.

Mandatory gates remain, in order: maintainer review/approval of this DRAFT runbook; actual owner-workstation/profile browser trust import/removal and Setup restart/reconnect; then full disposable Debian 13/systemd/SELinux-Enforcing installation, NATS/Master mTLS activation/readiness, first-admin gating, external Agent WSS/TCP 443, invalid-bootstrap rejection, retry/rollback, Setup/SSH interruption and reboot/recovery. Complete #22 before #53. Proxmox LXC and Windows are separate qualification classes. Only after these gates may an exact reviewed/merged source commit be pinned for disposable-host execution. The runbook remains DRAFT; no production host may be used.

## 2026-12-15 mutex security corrections — CI evidence only

The tested source head is `273d75b2a3d000049ed4202f594f50c544b0b199` (installer revision `2026-12-15.4`). Debian 13's `/run/lock` directory is sticky/world-writable mode 1777, so the implementation uses `/run/euryphos-installer.lock` under the root-owned, non-group/world-writable `/run` parent. The production routine rejects non-regular/FIFO paths before opening, rejects hard-linked lock files before chmod and rechecks link count after open, and verifies owner/mode. The test suite covers the real `/run` parent and verifies that a child operation retains the lock after the owner shell receives SIGTERM.

The exact-head PR workflow [#49640601812](https://github.com/gitarman94/Euryphos/actions/runs/49640601812) passed complete hosted CI, including Go tests/vet, first-install regressions, the seven-image Debian/RHEL/Rocky/Alma prerequisite matrix, Linux packaging, pinned NATS mTLS integration, Setup builds/browser trust lifecycle, OpenSSH 10.6p1 hybrid/composite interoperability and supply-chain checks. Push workflow [#49640596401](https://github.com/gitarman94/Euryphos/actions/runs/49640596401) was still running when this update was authored; exact push validation must be checked separately. These results are not native-host qualification and do not authorize operator execution.

The operator instructions below remain DRAFT. The supported native Debian/RHEL installer mode matrix, disposable Debian 13/systemd/SELinux-Enforcing full setup/recovery, owner-workstation trust-store import/removal and Setup restart/reconnect, and maintainer runbook approval remain mandatory. No owner or production host may be used.
