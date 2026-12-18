# Euryphos Server — First-install qualification runbook

**Status: DRAFT — NOT CLEARED FOR OWNER OR PRODUCTION EXECUTION**

This is the qualification procedure for one disposable Linux Server host. It does not replace installer implementation. The immediate implementation priority is Server PR #192: a repeatable clean install of Master + local SQLite + mandatory co-located NATS.

PR #192 is open/draft/unmerged, stacked on PR #190 head d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e. Current source/test head: bd02c3e719213ed69a6fe1c5615c7a5058247678. Exact-head push Go #50176016005 and PR Go #50176024305 passed; PR validation reports 23/23 successful checks. Paired live Agent/NATS integration #50176022914 passed with NATS Server v2.15.3 and Agent source pin 1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec. The Agent main is now 85d62384a7e7c5d45b1cef7b16937199c82d4690; comparison confirms the six intervening Agent commits change only its handoff documentation, not Agent source code.

Current PR artifacts: direct installer [17173190364](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17173190364), Setup-over-SSH [17172962391](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17172962391), and SSH-loss recovery [17173321076](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17173321076). Direct-install evidence verifies Master + local SQLite + mandatory NATS, protected identities/files, manifest/CRL, fingerprint-confirmed NATS and Master mTLS activation/readiness. Setup-over-SSH evidence uses OpenSSH 10.6p1 with hybrid KEX and composite host/user signatures; it passes CA/intermediate issuance, signed CRL #1 bootstrap, Setup restart after mutation but before result receipt, exact-peer reconnect, read-only state verification, fresh same-operation root-proof authorization, audit reconciliation, activation interruption/recovery and first-admin gating. The separate SSH-loss artifact records real TCP transport loss, durable retry quarantine, exact-host reconnect and read-only recovery.

The latest source hardening also verifies that /dev/shm is a real non-symlink tmpfs directory owned by root and rejects unsafe permissions before storing a scoped bearer. The bearer arrives over verified SSH stdin, is written only to a one-operation 0600 curl config file, is absent from remote command/process arguments and is removed by cleanup. Current-head unit/security checks and Debian integration passed.

These are privileged Debian 13/systemd **container CI** results, not full-system VM/bare-metal, SELinux-Enforcing or actual-reboot qualification. Earlier artifacts remain historical; do not treat them as evidence for a newer source head.

Do not begin operator qualification until implementation is reviewed independently and this runbook is explicitly approved for disposable-host execution. A command exit code or green CI is not proof that a deployment is Ready.

## 1. What the installer currently is

There are two different programs involved:

- **Workstation Setup:** `cmd/euryphos-setup`, a temporary loopback-only HTTPS browser UI that runs on the administrator's workstation. It connects to the remote Linux server over SSH. It is not installed as a permanent service.
- **Target installer:** `scripts/install.sh`, which Setup transfers to the target over the verified SSH session. Setup pins the Server source commit and the exact installer-script SHA-256 in the reviewed plan. The target source-builds the Server.

This is a development/qualification source-build workflow, not a signed downloadable release.

The clean-install path has two stages:

1. Install the Master service, local SQLite layout, systemd units and pinned NATS Server v2.15.3 runtime.
2. Complete the required PKI/NATS setup. NATS stays disabled/stopped until its server identity and protected configuration are installed. Then NATS is activated by confirming its exact certificate fingerprint, the Master mTLS client is activated by confirming both exact fingerprints, readiness is verified, and only then can the first administrator be created.

**NATS is mandatory.** A base installer exit code is not a completed or Ready Euryphos deployment. The README's direct `curl | bash` development example is not a substitute for this Setup sequence.

The target install summary identifies the HTTPS address as the **Management Console** only. It identifies Agent transport as authenticated NATS WSS/TLS on TCP 443; it must not label the Master HTTPS URL as an Agent API or provide the Master HTTPS certificate as Agent broker trust. On a clean install, the summary states that the deployment is not Ready until Setup completes NATS and Master mTLS activation. Setup also verifies the staged installer file's SHA-256 on the target against the digest stored in the reviewed plan before invoking it; transfer integrity is not inferred solely from the local pre-transfer hash.

The final Setup administrator-creation request runs on the target through the verified SSH session but uses the configured Master management HTTPS IP, so the Server sees its own assigned interface address rather than a loopback source. `POST /api/v1/auth/setup` therefore permits only loopback or an exact IP currently assigned to a local interface (interface-enumeration failure denies access); it does not trust a subnet or forwarded client header. The handler independently checks live Master/NATS mTLS readiness, including both required connections and subscriptions. Before readiness it records a denial and returns HTTP 503 without creating an account. These checks are enforced server-side; the Setup UI check is not the security boundary.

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

Build only the exact source/test candidate recorded for the reviewed PR; do not follow a moving branch. Current validated candidate: `6e7b3d5ee88267b94a0012233042f6fafd96b90a`. Exact-head PR [#50023721352](https://github.com/gitarman94/Euryphos/actions/runs/50023721352) and push [#50023709784](https://github.com/gitarman94/Euryphos/actions/runs/50023709784) validation passed all 11 jobs; paired current-Agent live NATS [#50023721477](https://github.com/gitarman94/Euryphos/actions/runs/50023721477) passed. This candidate is still in a draft PR and is not authorized for execution. Use the linker setting below so Setup downloads `scripts/install.sh` from the same commit that built Setup. The container evidence is not a full-system SELinux-Enforcing result; the operator/host qualification sections below remain mandatory.

Setup uses a temporary ML-DSA-44 root CA and separately keyed ML-DSA-44 localhost leaf. Only the public root PEM is written to disk; the CA private key remains in process memory. Setup attempts to remove its temporary PEM on exit. Browser trust-store entries require separate manual removal. Remote recovery is inspection-only, bound to the exact SSH host/port/account/fingerprint; consumed plans are not replayed.

Build exactly this source revision; do not follow a moving branch.

```bash
git clone --single-branch --branch p0a-installer-serialization \
  https://github.com/gitarman94/Euryphos.git
cd Euryphos
git checkout --detach 6e7b3d5ee88267b94a0012233042f6fafd96b90a

test "$(git rev-parse HEAD)" = "6e7b3d5ee88267b94a0012233042f6fafd96b90a"
go version

mkdir -p bin
go build -trimpath \
  -ldflags "-X main.setupInstallerSourceCommit=6e7b3d5ee88267b94a0012233042f6fafd96b90a" \
  -o bin/euryphos-setup ./cmd/euryphos-setup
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

### Owner-workstation profile acceptance — mandatory; not covered by headless CI

The CI script `scripts/test-setup-browser.sh` deliberately replaces `HOME` and `XDG_CONFIG_HOME`, creates a temporary NSS database and launches headless Chrome. It proves the product trust lifecycle in an isolated profile; it does **not** test the owner's real browser profile, OS certificate manager, desktop session, journal ownership or SSH reconnect.

Perform this procedure on the actual administrator workstation, under the normal desktop account (never with `sudo`):

1. Build the exact reviewed Setup source revision in Section 4 and launch it from a terminal that remains open. Record the printed HTTPS loopback URL, temporary root-CA DER SHA-256 fingerprint and public PEM path. Confirm that the PEM is mode 0600 and contains only the public certificate.
2. Before importing trust, open the printed URL in the actual supported browser profile. It must reject the connection as an untrusted root. Do not click through a warning.
3. Import only the printed root CA into the actual browser/OS trust store, for TLS server authentication only. Compare the imported certificate's DER SHA-256 fingerprint to the exact value printed by Setup. Restart the real browser process and verify that the Setup UI loads. Do not import the leaf, enable email/object-signing trust, or add a classical fallback.
4. Stop Setup normally. Verify the printed temporary PEM path no longer exists. Remove the exact root entry from the same browser profile/OS trust store. Restart the browser and verify the former Setup URL is rejected again. Record the browser version, trust-store/profile used, fingerprint, import result, removal result and restart evidence.
5. Restart Setup under the same OS account and profile. Verify the new root fingerprint differs from the previous run and that the removed root does not trust it. Import the new root, restart the real browser, and verify the UI loads. Stop Setup, verify PEM cleanup, remove the new root, restart the browser and verify the URL is rejected.
6. For the reconnect portion, use the disposable target from Section 5.2. Start an approved, non-production Setup operation, interrupt the Setup process/session at a documented transaction boundary, then restart Setup under the same workstation account. Verify the existing `operations.json` journal is read rather than replaced; reconnect only to the original SSH host, port, account and out-of-band verified host-key fingerprint; select **Inspect first-install outcome**; and verify the consumed plan is not replayed. Preserve the journal and logs if the state is partial or uncertain.
7. Verify that no temporary root entry remains in the actual trust store and no temporary root PEM remains on disk. Do not upload the private Setup journal, private keys, passwords, bootstrap credentials or unredacted authorization material.

**Pass criteria:** the actual profile rejects before import, accepts only after exact-root import, rejects again after exact-root removal, accepts a new ephemeral root only after its own verified import, and successfully restarts/reconnects to the exact original target without replaying a consumed plan. Any fingerprint mismatch, retained trust entry, missing PEM cleanup, changed SSH identity, lost journal or non-read-only recovery action is a fail. Attach redacted evidence to Server issue #22. The Gate 0 host test must not start until this workstation gate and independent runbook review are signed off.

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

## 5.2 Native installer operation matrix — mandatory on every supported host class

Run this matrix on **native full-system VMs or bare-metal hosts**, not Docker/Podman/OCI containers, LXC, or an Ubuntu-hosted CI runner. Use a disposable VM with a restorable snapshot and no customer data. The currently supported Linux qualification rows are Debian 13, RHEL 9, RHEL 10, Rocky Linux 9, Rocky Linux 10, AlmaLinux 9 and AlmaLinux 10. Use a separate clean host/snapshot for each distribution and version. On every RHEL-family target, SELinux must remain **Enforcing**; do not switch to Permissive to obtain a pass.

Before each row, record the exact OS ID/version, architecture, kernel, systemd, SELinux mode, package-manager version, source SHA, installer SHA-256, target snapshot ID and test evidence directory. Start from a clean snapshot. Use the exact pinned source checkout and adjacent helper files; never pull a moving `main` branch for a qualification run. Keep all confirmations interactive on the target console. Do not set `EURYPHOS_CONFIRM_UPGRADE=1` for this manual acceptance.

The installer exposes these public action semantics:

- `install` is the clean first-install path. Use the Setup-reviewed plan from Sections 4–5, with the independent target clean-state guard intact.
- A direct `upgrade` argument is intentionally rejected before host mutation. The supported upgrade/preserve-data entry point is `reinstall --preserve-data`, which internally selects the guarded upgrade path and requires one explicit maintenance approval. Test the direct rejection as a negative case; do not bypass it.
- `reinstall --purge` requires typing the exact destructive confirmation `DELETE EURYPHOS DATA`, removes the prior Euryphos deployment/data/service identities, then enters the clean-install path.
- `restore-database <verified-backup-file-name>` accepts only a timestamped Euryphos backup/pre-restore name, requires the exact restore confirmation, validates the restored database, and retains a pre-restore rollback snapshot.
- `uninstall` removes binaries and services while preserving configuration, accounts, SQLite data, backups, device credentials and NATS data. `uninstall --purge` is a separate destructive action and requires the same exact data-deletion confirmation.

On the target, from the pinned source checkout, the maintenance command forms are:

```bash
sudo bash scripts/install.sh upgrade                         # negative test: must reject before mutation
sudo bash scripts/install.sh reinstall --preserve-data       # supported upgrade/preserve-data path
sudo bash scripts/install.sh restore-database '<exact-verified-backup-filename>' # replace with an existing verified filename
sudo bash scripts/install.sh reinstall --purge               # destructive purge followed by clean install
sudo bash scripts/install.sh uninstall                       # remove binaries/services; preserve data
sudo bash scripts/install.sh uninstall --purge               # destructive final cleanup
```

Use a real, non-secret application-level sentinel record created through the UI/API to prove preservation and restore. Do not edit SQLite tables or deployment manifests directly. The exact sequence for each native target is:

1. **First install:** from the clean snapshot, complete the Setup plan and Basic single-node install. Confirm the expected service accounts, protected files, releases, manifest, SQLite integrity and service units. Record deployment ID, node ID, database path, active release and NATS runtime version. Do not treat the base install as Ready; complete Section 6 before creating the first primary administrator.
2. **Direct-upgrade negative test:** invoke the `upgrade` command shown above from the pinned source checkout. It must fail with the unsupported-action diagnostic before package-manager bootstrap, helper download, lock creation or Euryphos state mutation. Compare the before/after service, filesystem, configuration and database evidence.
3. **Upgrade / preserve-data reinstall:** create a unique application-level sentinel and record its immutable ID and relevant state. Run `reinstall --preserve-data` and approve its single maintenance window. Verify the sentinel, primary administrator, device/group data, deployment ID, node ID, configuration, NATS identity and database contents remain. Verify the new release is active and the service passed its trusted HTTPS/SQLite health checks. An incomplete upgrade must restore the previous release/service state or retain its recovery evidence and stop.
4. **Database restore:** create a verified backup while the known sentinel is present. Add a second unique sentinel after that backup. Run `restore-database` against the exact verified filename and type the required restore confirmation. Verify the pre-restore snapshot was retained, SQLite integrity passes, the first sentinel is restored, and the later sentinel is absent. Verify the service health check succeeds; otherwise confirm the transaction restores the pre-restore snapshot and leaves the service safely stopped if rollback fails.
5. **Purge reinstall:** create a final unique sentinel, then run `reinstall --purge` and type `DELETE EURYPHOS DATA`. Verify the old database, backups, accounts, credentials, deployment manifest and old identity are gone; the clean installation receives a new deployment/node identity and does not inherit the old primary administrator or application data. Complete the full Section 6 setup again before declaring it Ready.
6. **Non-purge uninstall:** run `uninstall`. Verify binaries and both Euryphos systemd units are removed/disabled, while `/etc/euryphos`, `/var/lib/euryphos`, `/var/lib/nats`, service accounts, SQLite, backups and device credentials remain. Record the exact preserved ownership and modes.
7. **Purge uninstall:** from the same pinned source checkout, run `uninstall --purge` and type `DELETE EURYPHOS DATA`. Verify `/opt/euryphos`, `/etc/euryphos`, `/var/lib/euryphos`, `/var/lib/nats`, service units and Euryphos/NATS service accounts are absent; on RHEL-family targets verify the Euryphos SELinux module is removed. Record remaining OS dependency packages; the installer does not perform a general OS package cleanup.

Take a fresh snapshot before each destructive sub-case if a prior failure leaves the host uncertain. Preserve logs and journals on failure; never delete evidence to make a subsequent case pass. Do not perform unrelated OS upgrades or package cleanup. A native row passes only when every applicable action, preserved/deleted data assertion, health check and recovery check passes. Record a separate PASS/FAIL and evidence path for every action on every host:

| Native target | First install | Direct upgrade rejected | Preserve-data reinstall | DB restore/rollback | Purge reinstall | Uninstall preserve | Uninstall purge | SELinux |
|---|---|---|---|---|---|---|---|---|
| Debian 13 full systemd | Pending | Pending | Pending | Pending | Pending | Pending | Pending | Enforcing required |
| RHEL 9 full systemd | Pending | Pending | Pending | Pending | Pending | Pending | Pending | Enforcing required |
| RHEL 10 full systemd | Pending | Pending | Pending | Pending | Pending | Pending | Pending | Enforcing required |
| Rocky Linux 9 full systemd | Pending | Pending | Pending | Pending | Pending | Pending | Pending | Enforcing required |
| Rocky Linux 10 full systemd | Pending | Pending | Pending | Pending | Pending | Pending | Pending | Enforcing required |
| AlmaLinux 9 full systemd | Pending | Pending | Pending | Pending | Pending | Pending | Pending | Enforcing required |
| AlmaLinux 10 full systemd | Pending | Pending | Pending | Pending | Pending | Pending | Pending | Enforcing required |

Hosted minimal-image tests qualify only the lock-tool bootstrap prerequisites. They do not count as any row above.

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
5. Require Setup to report the NATS service enabled/active and the authorized mTLS publish/subscribe probe successful. The implementation uses a short-lived, one-use systemd start permit bound to the pending activation journal; systemd consumes it automatically for the intended start. Operators must not create, copy, or modify permits. If activation fails or is interrupted, use the explicit Setup recovery/inspection flow; do not hand-edit the activation journal or simply re-run activation.

### 6.5 Activate the Master mTLS client

1. Copy the exact SHA-256 fingerprints for the NATS server leaf and the Master→NATS client leaf.
2. Enter both in **Master NATS client activation**.
3. Select **Confirm both fingerprints and enable Master NATS client**.
4. Require the receipt to confirm `euryphos.service` active, `messaging=nats-mtls`, both exact fingerprints and a fresh authorized mTLS publish/subscribe probe. The one-use systemd permit is bound to the durable journal and exact enabled protected environment; systemd consumes it automatically. After restart or reboot with an incomplete journal and no volatile permit, the pre-start recovery hook restores the prior disabled environment.
5. Select **Inspect NATS readiness**. The deployment must not proceed to primary-admin creation while any readiness field is false or an activation journal is pending.

### 6.6 Create the first primary administrator

Only after NATS and Master mTLS readiness pass should the first-admin controls become available. Create the primary administrator through Setup, record the HTTPS Console URL and complete the first login using the verified Master certificate identity.

### 6.7 Full Debian 13/systemd/SELinux-Enforcing acceptance and failure injection

This is the primary P0-A/#22 host qualification. Use a **full disposable Debian 13 systemd VM or bare-metal target** with SELinux Enforcing, a recoverable snapshot and the same two-address/one-NIC-capable layout in Section 2. A container, isolated systemd unit fixture, Proxmox LXC or green CI workflow is not a substitute. Do not use a production host.

Complete the positive transaction first:

1. Complete Sections 4–6.6 on the actual workstation/target pair. Before NATS activation, record that `/api/ready` is not Ready and that the first-primary-admin action is unavailable.
2. Configure NATS with the exact listener identity and protected config. Record the NATS server leaf DER fingerprint, DNS/IP/SPIFFE SANs, listener bindings, unit state, process identity and SELinux domain/port labels.
3. Activate NATS using the exact fingerprint. Verify the service is enabled/active and the authorized mTLS publish/subscribe plus scoped ACL probe succeeds.
4. Activate the Master mTLS client with both exact fingerprints. Verify the receipt reports `euryphos.service` active, `messaging=nats-mtls`, both fingerprints and a fresh authorized probe.
5. Inspect readiness and require every NATS, subscription and Master-client field true. Only now create the first primary administrator and complete a real first login over verified HTTPS. Save redacted receipts and fingerprints, not key material.

Run each failure case from a fresh snapshot or a known restored baseline; capture the exact prior environment values and service active/enabled states before injecting the failure:

| Failure case | Controlled injection | Required result |
|---|---|---|
| NATS unavailable before activation | On the disposable host only, stop `euryphos-nats.service`; attempt the explicit Setup activation. | Activation fails closed; Master NATS client remains disabled; no Ready state or first-admin action; no HTTPS Agent fallback. Restore NATS and prove readiness only after a fresh valid activation. |
| Wrong NATS server or Master client fingerprint | Supply a deliberately incorrect test fingerprint (not a modified certificate). | Setup rejects before mutation; exact previous environment/service state remains unchanged. |
| mTLS/ACL probe rejection | Use a separate CA-valid test identity with the wrong service role/subject for a negative probe; do not export or replace a production key or weaken TLS/ACL policy. | Broker rejects the wrong identity/operation; no unauthorized publish/subscribe; activation does not report success or Ready. Then verify the correct identity still passes. If the product preflight rejects before reaching the broker, record that earlier fail-closed boundary instead of bypassing it. |
| Master service restart failure | On a disposable snapshot only, add a temporary systemd drop-in for `euryphos.service` containing `[Service]` and `ExecStartPre=/usr/bin/false`, then `systemctl daemon-reload`. Attempt the Master mTLS activation and capture the transaction result. | The service restart fails. If automatic rollback cannot restore the prior active state while the injected failure remains, the protected journal must remain and unattended startup must stay blocked. Remove the drop-in, run `systemctl daemon-reload`, and use Setup's explicit inspect/recovery workflow to restore the exact prior state. Verify no override remains. |
| Setup/SSH/process interruption | Interrupt Setup or the verified SSH session at an activation transaction boundary on a disposable snapshot; do not kill or edit the journal file manually. | The original operation remains journaled and consumed; Setup reconnects only to the exact host/port/account/fingerprint, inspects read-only, never replays the old plan, and either proves exact rollback or retains the journal for explicit recovery. |
| Reboot with valid pending activation journal | Create a real pending journal through the interrupted transaction above, preserve it, then reboot the disposable VM. | Pre-start recovery restores the exact prior environment and service active/enabled state before systemd starts the application. A successful recovery leaves no pending marker; an incomplete recovery keeps the service blocked and the journal intact. |
| Malformed/insecure journal | Run the existing isolated systemd recovery harness `sudo bash scripts/qualify-master-nats-systemd.sh` against its temporary `BindPaths` fixture. Do not corrupt the real protected journal. | Malformed or insecure fixture journals fail closed before `ExecStart`; the fixture journal/environment remain preserved. Record this as isolated systemd fixture evidence, not as a real reboot test. |
| Broker fails after activation | After the positive activation path, stop NATS on the disposable host and inspect readiness/Agent connectivity. | Readiness becomes degraded/not Ready, no Agent HTTPS fallback is used, and recovery proceeds through NATS/Setup only. Restore the broker and confirm authenticated NATS recovery. |

After each injected failure, compare the post-test environment file, journal, service enabled/active state, NATS listener, Master mTLS identity and readiness against the recorded prior state. Do not force a pass by editing the protected activation journal, changing trust roots, disabling certificate verification, enabling classical TLS fallback, or leaving the SELinux policy non-Enforcing. If a failure cannot be injected without editing protected state, record it as not tested and stop rather than improvise.

The real Debian 13 host evidence package must include the OS/kernel/systemd/SELinux versions; exact Setup, Server and installer source hashes; target host-key fingerprint; management/NATS addresses and DNS; plan ID/digest; redacted install/activation receipts; public certificate fingerprints/SANs; service active/enabled state before and after every case; `/api/ready`; SQLite integrity; SELinux AVC review; restart/reboot recovery output; and a dated PASS/FAIL for every row above. Never include private keys, passwords, bootstrap credentials, private environment files, full database contents or workstation journal contents.

External Agent WSS/TCP 443 enrollment is a dependent acceptance stage under Server #53 and must run only **after #22's local NATS and Master mTLS readiness passes**. Its separate endpoint/DNS/firewall and NATS-only bootstrap requirements are in Section 7 and #53; do not mark #53 host-qualified before its own evidence is recorded.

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

Current source/test head is bd02c3e719213ed69a6fe1c5615c7a5058247678 on PR #192, stacked on #190 head d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e. Push Go #50176016005, PR Go #50176024305 (23/23 checks) and paired live Agent/NATS #50176022914 passed.

Current-head PR artifacts:
- Direct installer [17173190364](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17173190364).
- Setup-over-verified-SSH [17172962391](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17172962391).
- SSH-loss/read-only recovery [17173321076](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17173321076).

The Setup-over-SSH artifact confirms hybrid/composite OpenSSH 10.6p1 negotiation, Setup-driven CA/intermediate and signed initial CRL #1 bootstrap, recovery after Setup was terminated after CRL mutation but before the result receipt, exact-host reconnect, read-only installed-state inspection, fresh root-helper proof for the same audit operation, central audit reconciliation, activation journal recovery and exactly one first administrator after NATS and Master mTLS readiness.

The separate SSH-loss artifact confirms the transport was actually lost during remote installation, Setup durably blocked blind retry, reconnected only to the exact approved host key and completed read-only inspection with disposition=clean. The production guard refuses inspection while the target-side bootstrap remains active.

The new bearer-storage boundary is covered at this head: /dev/shm must be a real non-symlink root-owned tmpfs; its mode must parse correctly, and group/world-writable permissions require sticky protection. The scoped bearer travels over verified SSH stdin, is absent from remote command/curl arguments, is written to a 0600 one-operation curl config file and is cleaned up.

**Evidence class: hosted privileged Debian 13/systemd container CI only.** It does not qualify a full-system VM/bare-metal host, SELinux Enforcing, an actual reboot/recovery cycle or the owner workstation. Do not use this runbook on an owner or production host while its status remains DRAFT.

The base synchronization remains correct: PR #192 is based on PR #190 head d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e. PRs #190 and #192 remain draft/open and unmerged; no independent maintainer review is recorded. Explicit runbook approval is pending. The immediate next work is independent review/approval, owner-workstation trust/reconnect qualification, then #22 full-system acceptance. Keep #53 blocked until #22 passes.

## Approval and qualification evidence register — 2026-12-17

This runbook cannot approve itself. An independent Server maintainer must review the exact runbook/installer source head and record the decision on PR #192 before owner-workstation or host execution is authorized.

| Gate | Required evidence | Status | Reviewer / evidence reference |
|---|---|---|---|
| Exact-head automated installer CI | Source/test head bd02c3e719213ed69a6fe1c5615c7a5058247678; direct install, Setup-over-SSH restart/audit reconciliation, active bootstrap guard and TCP SSH-loss recovery | **PASS — CI ONLY** | Push [#50176016005](https://github.com/gitarman94/Euryphos/actions/runs/50176016005), PR [#50176024305](https://github.com/gitarman94/Euryphos/actions/runs/50176024305) (23/23 checks), paired Agent/NATS [#50176022914](https://github.com/gitarman94/Euryphos/actions/runs/50176022914); PR artifacts [direct](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17173190364), [Setup SSH](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17172962391), [SSH-loss](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17173321076). |
| Current Agent interoperability | NATS bootstrap and device-certificate rotation against Server workflow Agent pin 1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec; Agent main is 85d62384a7e7c5d45b1cef7b16937199c82d4690 (six documentation-only commits ahead) | **PASS — CI ONLY; SOURCE MATCH VERIFIED** | Paired live NATS [#50176022914](https://github.com/gitarman94/Euryphos/actions/runs/50176022914); current Agent main validation [#50157917876](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50157917876) |
| Stacked prerequisite #190 and base synchronization | Initial CRL bootstrap and audit API compile contract; #192 based on current #190 head `d9a8ebc9d051c3faa78f5dc92c5d921ac7d1548e` | **PASS — CI / SYNC ONLY** | #190 exact-head push [#49931609398](https://github.com/gitarman94/Euryphos/actions/runs/49931609398); live NATS [#49931618517](https://github.com/gitarman94/Euryphos/actions/runs/49931618517); #192 base comparison has zero commits behind |
| Independent maintainer review | Review runbook, destructive semantics, failure-injection safety and exact source SHA; approve on PR #192 | **PENDING** | Not recorded |
| Owner-workstation trust/reconnect | Actual browser profile import/removal, fingerprint checks, Setup restart, PEM cleanup and SSH journal reconnect | **PENDING** | Not recorded |
| Native Debian/RHEL lifecycle matrix | Section 5.2 operations on each supported full-system target with data and rollback assertions | **PENDING** | Not recorded |
| Full Debian 13 activation/recovery | Section 6.7 positive/negative cases on full-system target with SELinux Enforcing and actual reboot/pending-journal recovery | **PENDING** | Not recorded |
| External Agent WSS/TCP 443 | Separate endpoint, NATS-only enrollment, hybrid TLS and downgrade-negative evidence after #22 | **BLOCKED BY #22** | Not recorded |

No status may be changed to PASS from hosted CI, container/image matrices, mocked tests or the isolated systemd `BindPaths` fixture alone. Attach redacted host/workstation evidence to #22 and #53. Keep the runbook DRAFT and do not authorize production execution until the independent maintainer changes the decision explicitly.

## 10.1 First-install CRL bootstrap — security boundary

The one-time initial CRL bootstrap is part of Setup's existing verified SSH install-intermediate action. It is not a general refresh API and must not be invoked directly as an installer shortcut. It may create CRL #1 with zero revoked entries only during the journaled first-install CA publication. The helper stores the CA chain, creates and reads back the protected CRL, and publishes the trust-root marker only after successful readback; a retry can resume if interrupted before that marker. It returns issuer metadata, validity dates, number/count and the SHA-256 of the exact protected CRL file. Setup checks the receipt against the offline-signed intermediate, independently fetches CRL metadata/hash from the target's protected inventory, requires exact equality, and records intent/result or an uncertain outcome in its durable workstation operation journal before continuing.

A current existing CRL is read and returned unchanged. An expired, malformed, wrong-issuer or otherwise invalid CRL is not replaced. If the CA chain and trust root were already installed but the CRL is absent, this first-install path refuses initialization; stop for inspection and the approved recovery process. Existing-deployment CRL refresh and revocation remain on the authenticated, centrally audited Maintenance workflow. Do not relax the Maintenance handoff, synthesize a capability, change CRL numbers, clear revoked entries or manually write the protected CRL file to obtain a pass.

The first-install integration test calls Setup's POST /api/pki/install-intermediate, validates the returned initial_crl and SHA-256 fields, then calls Setup's read-only GET /api/pki/crl to verify that the target inventory reports a current CRL #1 with zero revoked entries. The latest current-head Setup-over-SSH artifact [17172962391](https://github.com/gitarman94/Euryphos/actions/runs/50176024305/artifacts/17172962391) records successful first-install bootstrap, Setup process restart after the CRL helper mutation but before the result receipt, exact-peer reconnect, read-only installed-state inspection and same-operation audit reconciliation.

## 10.2 Scoped Maintenance bearer storage — CI-qualified boundary

The scoped Setup/Maintenance bearer is transported to the target only as the first line of the verified SSH session's stdin stream; the remaining stream carries the request body where applicable. It is not embedded in the remote command string or curl process arguments.

Before creating its temporary curl configuration, the root-executed remote command verifies that /dev/shm is a real directory and not a symlink, its filesystem type is tmpfs, it is root-owned and its permission string is valid octal. A directory writable by group/other is accepted only with the sticky bit; unsafe or unverifiable state fails closed. The config file is created by mktemp in /dev/shm, mode 0600, contains the Authorization header, and is removed by the shared cleanup trap. The bearer shell variable is unset after the file is written.

This boundary passed source/test head bd02c3e719213ed69a6fe1c5615c7a5058247678 in push #50176016005 and PR #50176024305 (23/23 checks). This is CI qualification, not a claim about every native target's /dev/shm mount or owner-workstation behavior. The actual qualification host must satisfy the same runtime checks or the operation must fail closed.

## 2026-12-17 Setup bearer-storage hardening — exact-head validation passed

The scoped bearer storage implementation is covered by current source/test head bd02c3e719213ed69a6fe1c5615c7a5058247678. The implementation verifies /dev/shm is a real non-symlink tmpfs directory owned by root, rejects invalid permission strings and group/world-writable modes without sticky protection, creates a one-operation 0600 curl config file, removes bearer material from the shell variable and remote process arguments, and cleans up the temporary file on exit/signals.

Commits: 807b649f (root-owned tmpfs requirement), 5c671a86 (verified storage tests), cdeddbcf (unsafe permission rejection), bd02c3e (permission-policy test assertions).

Exact-head evidence:
- Push Go validation [#50176016005](https://github.com/gitarman94/Euryphos/actions/runs/50176016005) — success.
- PR Go validation [#50176024305](https://github.com/gitarman94/Euryphos/actions/runs/50176024305) — success, 23/23 check runs.
- Paired live Agent/NATS [#50176022914](https://github.com/gitarman94/Euryphos/actions/runs/50176022914) — success.

The PR remains draft/open; no runbook or host acceptance criteria are waived. Independent review, runbook approval, owner-workstation trust/reconnect and full-system Debian 13/systemd/SELinux-Enforcing VM/bare-metal qualification including failure/rollback/interruption and actual reboot/recovery remain pending. Agent #53 remains blocked by #22.
