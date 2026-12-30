## Current source-pinned Setup alpha candidate

The following public release is retained for provenance only and is blocked for remote owner use under #210. Do not execute it for a remote Setup session:
- [Direct public download](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate.zip) — no GitHub account required.
- [Prerelease page](https://github.com/gitarman94/Euryphos/releases/tag/setup-alpha-07ec85d07645) and [SHA-256 manifest](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate-SHA256SUMS.txt).
- Exact binary source pin: `07ec85d07645300012ea868a1ae81b2669b07110`; `BUILD-INFO.txt` records the matching Go VCS revision, workflow event commit and a clean source tree.
- Public release ZIP SHA-256: `3a44279eb04a18a040f1079b81a7b5d01db6ec6ecd2bee4c8e52acb321c983f2`; 25,266,866 bytes.
- Linux amd64 executable SHA-256: `a8f45b714d413071aab062ad5448856dfc3f0d9da76f27db647da47e9b9020c8`.
- Exact-source validation [#52839179621](https://github.com/gitarman94/Euryphos/actions/runs/52839179621) passed all 41 validation steps, including tests/vet, browser ML-DSA trust, OpenSSH 10.6p1 hybrid/composite certificate interoperability, release/package checks, supply-chain checks and Debian 13/systemd first-install, Setup-over-SSH and SSH-loss/read-only recovery. Paired [NATS/Agent lifecycle #52839179574](https://github.com/gitarman94/Euryphos/actions/runs/52839179574) passed.
- Retained Debian 13 CI artifacts: [first installer](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18276788196), [Setup-over-SSH](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18277827938), and [SSH-loss recovery](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18277147575).

This is an unsigned alpha prerelease for historical validation only; it is blocked for remote owner use under #210. Hosted CI/container results do not qualify the corrected browser-only workflow, controller-managed node trust, a full-system Debian 13 VM/bare-metal host, SELinux-Enforcing host behavior or actual reboot.

> **P0 BLOCKER — DO NOT USE THIS CANDIDATE FOR REMOTE SETUP.** The published source pin `07ec85d07645300012ea868a1ae81b2669b07110` creates a self-signed Setup HTTPS root and tells the operator to install it in the browser workstation. That is the wrong trust boundary. It also requires the target's SSH User CA to be preinstalled. Server issue [#210](https://github.com/gitarman94/Euryphos/issues/210) tracks removal of workstation trust handling and controller-managed infrastructure trust bootstrap. The candidate and its historical CI results are retained for provenance only; they are not approval to perform the owner alpha remotely. Do not copy/import any Setup root into the workstation, and do not bypass browser certificate warnings.

# Euryphos Server — First-install qualification runbook

**Status: ALPHA TEST ONLY — LIMITED OWNER EXECUTION ON DISPOSABLE TEST SYSTEMS; NOT APPROVED FOR PRODUCTION**

This is the controlled alpha procedure for one disposable Linux Server host. It does not authorize production use. Independent review, full production qualification and release approval remain later gates.

PR #190 merged as `b01436660bb398701aef135eeb3dd0265e383f25`; P0-A PR #192 merged as `ac9dc419aca4eb577fabba177a8d456b46a95dcc`. The merged #192 tree is identical to fully validated PR head `cab0e433726fbc6137106346d9d468f0af6cba42`; installer/source checkpoint `fb829a5a1760c7d841981454899b30e2b79f3f39`. Exact-head push and PR workflows [#50887950269](https://github.com/gitarman94/Euryphos/actions/runs/50887950269) and [#50887958188](https://github.com/gitarman94/Euryphos/actions/runs/50887958188) passed Go, seven minimal images, supply chain, OpenSSH hybrid/composite and Debian 13/systemd Setup-over-SSH; paired NATS [#50887958533](https://github.com/gitarman94/Euryphos/actions/runs/50887958533) passed. Server main `3afa20d6990912974ea238c84631ff9496ef8629` passed the full push validation: Go `validate`, supply chain, OpenSSH hybrid/composite interoperability, Debian 13/systemd Setup-over-SSH integration and all seven minimal-image prerequisite jobs [#51025110690](https://github.com/gitarman94/Euryphos/actions/runs/51025110690). Paired live NATS [#51025110720](https://github.com/gitarman94/Euryphos/actions/runs/51025110720) also passed. Owner workstation and full-system host qualification remain outstanding.

The validated source checkpoint `fb829a5a` passed push Go [#50835896804](https://github.com/gitarman94/Euryphos/actions/runs/50835896804), PR Go [#50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829), and paired live Agent/NATS lifecycle [#50835907796](https://github.com/gitarman94/Euryphos/actions/runs/50835907796). Before this documentation synchronization, branch tip `7c4e00763e6034ea81d4aa5b99dce18d1365293e` also passed exact-head push Go [#50868874445](https://github.com/gitarman94/Euryphos/actions/runs/50868874445), PR Go [#50868886487](https://github.com/gitarman94/Euryphos/actions/runs/50868886487) and paired live Agent/NATS lifecycle [#50868886288](https://github.com/gitarman94/Euryphos/actions/runs/50868886288). Hosted CI covered Go tests/vet, supply-chain, hybrid/composite OpenSSH, seven installer-lock images, clean-source Setup build, Debian 13/systemd container first install/readiness, Setup-over-SSH and SSH-loss/read-only recovery. These are hosted CI/container results only; they do not qualify an owner workstation or full-system host. Independent review remains deferred as the owner directed.

- Setup remote-browser PR #207 remains merged in `main`; it provides numbered active-interface selection, `--ipv4` non-interactive selection, IP-SAN TLS identity and token-authenticated remote browser access. The controller-originated certificate-only SSH flow from PR #209 is merged as `07ec85d`; use only the current public candidate documented above.

The first real-host test is **one full Debian 13 systemd VM or bare-metal Server**, with Master + local SQLite + co-located NATS. This is also the intended small-fleet topology: separate Agents connect outbound to the NATS WSS listener on that same Server; they do not need a separate broker host. The merged Server `main` implementation already provides the explicit local-interface WSS bind on TCP4/443. First pass the Server install/activation/readiness stage, then qualify the selected DNS, firewall/routing and remote Agent connection under [#53](https://github.com/gitarman94/Euryphos/issues/53). The merged direct-ingress code is implemented; external host/network qualification remains outstanding. Do not hand-edit the generated NATS config or use a wildcard bind.

## 1. What the installer currently is

There are two different programs involved:

- **Setup controller:** `cmd/euryphos-setup` runs on an infrastructure host or VM and serves a temporary HTTPS configuration UI. The administrator's workstation runs only the browser. The Setup controller originates SSH connections to infrastructure targets. By default the UI is loopback-only; remote browser access is an explicit, token-authenticated mode described below. Setup is not installed as a permanent service.
- **Target installer:** `scripts/install.sh`, which Setup transfers to the target over the verified SSH session. Setup pins the Server source commit and the exact installer-script SHA-256 in the reviewed plan. The target source-builds the Server.

This is a development/qualification source-build workflow, not a signed downloadable release.

### Running Setup on a VM with a remote browser — blocked pending #210

The current published candidate is not acceptable for the remote-browser workflow. Its unique URL contains a high-entropy session bearer token, but the candidate presents a self-signed TLS certificate and asks the workstation to install a temporary Euryphos root CA. A URL token authorizes a Setup session; it does not authenticate the HTTPS server. The browser must be able to validate the controller's HTTPS identity using trust it already has. Without that server authentication, a network attacker could impersonate Setup and capture the bearer URL or submitted credentials.

**Do not** create a PEM file on the workstation, import an Euryphos root certificate, modify the workstation trust store, use HTTP, or bypass a certificate warning. Issue [#210](https://github.com/gitarman94/Euryphos/issues/210) blocks remote Setup until a corrected controller-side browser HTTPS identity path and node-trust bootstrap are implemented and validated. If the controller cannot provide a browser-trusted HTTPS identity for the exact URL host, Setup must fail closed.

The eventual workflow keeps the unique URL and its short-lived/high-entropy fragment token. Browser TLS identity is separate from deployment PKI and SSH CAs. The controller owns all infrastructure SSH sessions and trust provisioning. For one physical host, provision only the local/service trust required by that single-node layout; do not create artificial inter-node trust. For multiple selected infrastructure hosts, distribute only the required public trust anchors to each node that must authenticate peer services. Each node retains its own unique private service and SSH host keys. SSH User CA, SSH Host CA and deployment service-identity CA remain distinct authorities; CA private keys are never copied to target nodes. Agents never receive SSH trust material.

The current source candidate remains available for reproducibility and code review only. Do not use it for owner workstation or full-system qualification. Wait for a new source-pinned release explicitly marked as clearing #210.


The clean-install path has two stages:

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

- The target SSH endpoint is reachable from the infrastructure controller host. The administrator's browser workstation does not need target SSH network access.
- The target can reach the Debian package mirrors, GitHub over HTTPS/TCP 443, and the configured Go module proxy/checksum services over HTTPS. With the default Go settings these are `proxy.golang.org` and `sum.golang.org`; allow the corresponding endpoints through your outbound policy. The source installer uses the Go package from the distribution only as a bootstrap (Go 1.23 or later), then selects the exact toolchain declared by the pinned Server `go.mod` (Go 1.27.5 on this PR branch) using `GOTOOLCHAIN=auto`. Go's normal module checksum verification must remain enabled: do not set `GOSUMDB=off` or force `GOTOOLCHAIN=local`.
- The operator has root access or a non-root account with non-interactive `sudo -n` privileges. Setup does not retain an interactive sudo prompt for remote commands.
- Choose one local IPv4 address for the single-node host. A second local IPv4 is optional and is needed only when Master HTTPS and NATS WSS must both bind TCP 443 on the same host.
- Preferred simple layout for one NIC/one IPv4: NATS WSS on `<server-ip>:443` and Master HTTPS on the same `<server-ip>` using a different port such as `8443`. If Master HTTPS must also use TCP 443, assign a second local IPv4 (which may be an IP alias on the same NIC) and bind each process to its own IP. The two processes cannot share one local IP:443.
- Create one DNS A record for the NATS ingress FQDN, resolving exclusively to the selected Agent-ingress IPv4. For this initial run, do not publish extra A/AAAA records that point elsewhere. Create/confirm the Master HTTPS DNS name separately.
- Allow inbound TCP 443 to the target's NATS ingress IP and inbound SSH from the Setup infrastructure controller. Allow the test Agent host outbound TCP 443 to the NATS ingress. Do not expose native NATS TCP 4222 or other internal listeners publicly.

Example address plan (replace every documentation address/name):

| Purpose | Example |
|---|---|
| Master HTTPS | `192.0.2.10:8443` |
| NATS WSS ingress | `192.0.2.10:443` |
| NATS DNS SAN / Agent URL | `nats.example.test` |
| Server hostname | `master.example.test` |

The example IPs above are documentation-only and must not be copied literally.

## 3. SSH prerequisites — target server only

Setup's SSH client runs on the infrastructure controller and is used only for controller → target-server installation/maintenance. The administrator's browser workstation is never an SSH endpoint. **Agents never use SSH and receive no SSH keys, credentials or trust material.**

The current Setup branch requires:

- KEX: `mlkem768x25519-sha256`
- Host signature: `ssh-mldsa44-ed25519`
- If public-key user authentication is selected, the user key must also be `ssh-mldsa44-ed25519`.
- The current candidate disables password authentication and requires the target to pre-trust the User CA; this is an unresolved blocker, not the accepted trust workflow. Under #210, implement a bounded bootstrap over the required hybrid SSH transport to install only the public User CA trust, validate the staged sshd configuration, preserve recovery access, verify composite certificate reconnect and remove bootstrap access. Do not use the current candidate for owner remote testing.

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

Setup generates a fresh composite ML-DSA-44/Ed25519 SSH client keypair on the infrastructure controller for each Setup process. The private key remains in the controller process memory, is not written to disk, and is never sent to the browser. The authenticated UI displays only the public key and its SHA-256 fingerprint. Copy that exact public key to the offline SSH User CA signing environment and issue a short-lived user certificate for the target account. Paste the signed certificate and the User CA public key into Setup. Setup validates the composite subject/CA algorithms, CA signature, account principal, finite validity window and certificate-to-controller-key match before connecting. Restarting Setup creates a new keypair and invalidates the prior session's certificate.

For the current single-target alpha, provision the User CA public key to the target before using certificate authentication. The target sshd must trust that key through `TrustedUserCAKeys`. The target's own composite host key remains unique and its fingerprint must be verified out-of-band on first connection. Do not copy a server host private key between machines. Shared CA trust and automated distribution/rotation across a fleet are part of the distributed deployment work under #171, not yet implemented.

Example offline issuance on the SSH User CA system, after securely copying the controller's public key into `euryphos-controller.pub`:

```bash
ssh-keygen -s /secure/offline/ssh-user-ca \
  -I "euryphos-setup-$(date -u +%Y%m%dT%H%M%SZ)" \
  -n root -V +10m -O clear euryphos-controller.pub
```

Use the actual target account in `-n`; use a short validity period and `-O clear` so the certificate grants no agent/port/X11 forwarding or interactive-PTY extensions. Keep the CA private key offline. The current certificate-only alpha requires the User CA public key to be preinstalled on the target; this is not the owner-approved bootstrap flow and blocks remote qualification under #210. The corrected Setup must provision the public CA trust from the infrastructure controller, validate sshd configuration, preserve recovery access, prove certificate reconnect and remove the bounded bootstrap path. Never transfer private CA keys or node private keys to the browser or target fleet. Never enable classical KEX or signatures or weaken sshd policy to make an old client work.

## 4. Build and start Setup on the infrastructure controller

**BLOCKED — no remote execution with the currently published alpha.** Issue [#210](https://github.com/gitarman94/Euryphos/issues/210) must be implemented, reviewed and released before the first owner remote Setup run.

The current candidate remains available as historical provenance:
- [Existing public prerelease](https://github.com/gitarman94/Euryphos/releases/tag/setup-alpha-07ec85d07645) (source pin `07ec85d07645300012ea868a1ae81b2669b07110`).
- [Existing direct ZIP](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate.zip); ZIP SHA-256 `3a44279eb04a18a040f1079b81a7b5d01db6ec6ecd2bee4c8e52acb321c983f2`.
- This build contains the rejected workstation-root workflow. Do not run it remotely or treat its browser CI as acceptance for the corrected design.

The corrected Setup must continue to run on the infrastructure controller and keep the workstation browser-only. It must preserve the unique URL and session-token protections while serving HTTPS with a certificate already trusted by the browser for the exact URL host. The TLS identity must be provisioned/managed on the controller or by an approved trusted ingress; a self-signed Euryphos root must not be exported to the workstation. A bearer token is not a substitute for authenticated TLS. If a trusted HTTPS identity cannot be established, Setup must stop rather than offer HTTP or certificate-warning bypasses.

Infrastructure trust is established separately by Setup over controller-originated hybrid/composite SSH. The controller provisions the appropriate public trust anchors to the infrastructure nodes selected in the deployment plan, validates SSH/service identities and reloads only after configuration checks pass. A one-node topology gets only the trust required on that node. Multi-node topologies receive the relevant public trust anchors on every participating node that must authenticate peer services. Each node retains unique private keys; public CA material may be distributed, never CA private keys. SSH User CA, SSH Host CA and deployment service-identity CA have separate roles.

Do not continue with §5 until a replacement candidate explicitly records the #210 implementation commit, trusted-HTTPS behavior, node-trust bootstrap tests, and release/checksum provenance. Once that candidate is available, this section must be replaced with its exact commands and acceptance steps.


## 5. Connect, inspect and install the Basic profile

In the Setup browser UI:

1. Enter the target hostname/IP, SSH port (normally 22), and administrator account. Setup on the infrastructure controller opens the SSH connection to that target.
2. The current alpha's certificate-only flow requires the target to have the SSH User CA public key preinstalled. That is an unresolved trust-bootstrap blocker, not an operator workstation task. The corrected Setup must provision the public User CA trust from the infrastructure controller through a bounded hybrid-SSH bootstrap, validate the target sshd configuration, preserve recovery access, prove certificate-authenticated reconnect, and remove bootstrap access. Do not proceed on the current candidate; see [#210](https://github.com/gitarman94/Euryphos/issues/210).
3. The current alpha pins each target's composite SSH host-key fingerprint out-of-band. The corrected multi-node design must use the distinct SSH Host CA to validate each target's own unique host key and DNS/IP principals; never copy one node's host private key to another. Do not bypass identity validation.
4. Inspect the target preflight. Resolve any OS, resource, package-mirror, GitHub/TCP443, sudo, systemd or management-port issue before continuing.
5. Select **Basic · single-node Master + SQLite + required NATS**. Enter the explicit Master HTTPS management IPv4:port. Use the selected management IP; do not use a wildcard address. Confirm the same IP:port is not assigned to NATS WSS.
6. Generate the plan, review its target, source commit, installer SHA-256, network binding and action list, then approve the exact plan.
7. Monitor the Setup installation progress and retain the complete terminal and browser logs. The target is not Ready when this base installation step finishes.

The target-side source build is pinned by the reviewed plan. Setup currently resolves the Server `main` commit at plan creation and pins the installer script bytes separately; the local Setup application's branch/commit is a distinct controller version. Record both source identities.

### 5.1 Recover after Setup is interrupted or restarted

Do not approve a replacement plan or rerun the old operation when a Setup install ends with an uncertain outcome.

1. Restart the same Setup controller build under the same infrastructure-controller OS user/profile. Setup stores its durable journal at `<os.UserConfigDir()>/Euryphos/Setup/operations.json`; on Linux this is `${XDG_CONFIG_HOME:-$HOME/.config}/Euryphos/Setup/operations.json` (when `XDG_CONFIG_HOME` is unset, it defaults to `$HOME/.config`), and on Windows it is `%AppData%\Euryphos\Setup\operations.json`. On Unix-like controller hosts, Setup creates the containing directories with mode 0700 and the journal with mode 0600; on Windows, preserve the controller service account's profile ACLs. Do not run the restarted app under root or a different infrastructure-controller OS user, delete/move the journal, or replace it with a backup; doing so changes or loses the operation history.
2. Reconnect to the original target using the same hostname/IP, SSH port, account and host-key fingerprint. If the fingerprint changed, stop and verify the host identity through the target console or another trusted channel. Browser access in the corrected Setup must validate a browser-trusted HTTPS identity for the exact URL host and preserve TLS 1.3 with the approved hybrid group. No Euryphos root may be copied to or imported on the workstation. The current candidate cannot satisfy this requirement and must not be used for remote recovery; wait for the corrected candidate under #210. Never accept an untrusted certificate or classical fallback.
3. Open **Recent Setup operations** and select **Inspect first-install outcome** for the interrupted operation. This is a read-only inspection; the consumed plan is never replayed.
4. Interpret the result:
   - **Clean:** Setup found no Euryphos install/config/data paths, systemd units, NATS runtime or service identities. The journal records `inspected_clean`. Generate a *new* plan, review its exact target/source/actions and approve it before another install attempt.
   - **Installed:** Setup validates the service-owned euryphos:euryphos mode-0600 deployment manifest and single-node SQLite profile; installer-created release/config/data parent directories and exact ownership/modes; the protected root-only environment file; the active current release link resolved to one direct child of the protected releases tree; active Server/PKI executable ownership/modes; the pinned NATS v2.15.3 runtime metadata, archive digest and exact architecture-specific upstream URL (including non-symlink metadata files and approved modes); service-account group isolation; protected NATS directories/systemd units; the enabled and active Master service; the running executable/release identity; explicit management-IP TLS health; and SQLite integrity. Setup restores only the verified base-install state. Continue through NATS configuration, fingerprint-confirmed NATS activation, fingerprint-confirmed Master mTLS activation and readiness; first-administrator creation remains blocked until those checks pass.
   - Before restoring installed state, Setup also validates that installer-created release, config and data parent directories are real non-symlink paths with expected owner/group/modes; checks the root-only environment file; constrains the resolved active release pointer to one direct child of the protected releases directory; and verifies active release directory and executable ownership/modes. The manifest is owned by euryphos:euryphos with mode 0600, not root-owned. Any mismatch remains partial/uncertain and is not automatically repaired.
   - **Partial/uncertain or inspection error:** Stop. Keep the host and infrastructure-controller operation journal intact, retain the logs and obtain maintainer review. Do not delete files, remove service accounts, clean up NATS, manually edit the manifest or create a replacement plan.

For a clean-install plan request, Setup performs a full read-only artifact inventory before downloading the installer. A dirty or uninspectable target creates a durable inspection-only record (with no fabricated plan digest, source commit or installer hash), or consumes/quarantines the prior reviewed plan for the same connected target. The operation appears in Recent Setup operations with the read-only **Inspect first-install outcome** action. The scan covers Euryphos/NATS paths, systemd units and service identities. Inspection must use the exact original SSH host, port, account and verified host-key fingerprint. A partial result remains blocked; only an explicit clean disposition releases the target for a new reviewed plan. Setup then repeats the full inventory after the operator submits approval and immediately before it persists approval or transfers any installer bytes. A dirty or uninspectable second scan consumes/quarantines that plan. The Setup browser client refreshes Recent Setup operations after either blocked request and clears/disables the stale approval control when the server marks the plan inspection-required. The shell guard rejects unknown modes and only permits the internal upgrade state reached through reinstall --preserve-data; reinstall --purge becomes a guarded clean install. Do not bypass this gate by restarting Setup, reconnecting through another hostname, deleting journal entries, or creating another plan before inspection.

5. If the target is not the exact original SSH host/port/account/fingerprint, the inspection is rejected before a remote command is issued. Resolve the identity mismatch before continuing.

The recovery workflow, protected parent/release checks and manifest ownership checks passed exact-source-head CI on `2303409021886385fdf75dee8b74090a62017662`: Go validation, full tests/vet, Linux packaging, Server/PKI/Setup builds and cross-compilation, installer/deployment/systemd/SELinux and RHEL safety checks, OpenSSH 10.6p1 hybrid/composite interoperability and supply-chain/SBOM/license/vulnerability validation ([#49370120750](https://github.com/gitarman94/Euryphos/actions/runs/49370120750)); paired pinned-NATS Server/Agent integration ([#49370131478](https://github.com/gitarman94/Euryphos/actions/runs/49370131478)). The clean-target regression executes the real scanner through its inventory/clean branch with production paths redirected to a temporary filesystem and an isolated `getent` stub; it asserts the exact parseable `none` marker. The read-only scan also verifies the real non-symlink `/opt/euryphos`, releases and components parent directories, `/etc/euryphos`, and `/var/lib/euryphos`, deployment and backups directories with exact ownership/modes installed by `install.sh`; the root:root 0600 environment file; the active release pointer resolving to one direct protected releases child; active release directory and Server/PKI executable ownership/modes; the service-owned euryphos:euryphos mode-0600 manifest and protected data directories; dedicated Master/NATS primary and supplemental group isolation; `/etc/euryphos/nats` root:nats 0750, `/var/lib/nats` nats:nats 0700, root:root 0644 systemd unit files, and root-owned pinned NATS v2.15.3 runtime metadata, archive digest, exact architecture-specific upstream URL, non-symlink status for LICENSE, VERSION, ARCHIVE_SHA256 and UPSTREAM_URL, exact amd64/arm64 upstream URL mapping, file modes and binary version. Setup's read-only health probe uses the explicit configured Master management IPv4 and confirms that address is assigned on the target; wildcard fallback and loopback assumptions are not accepted. Runbook maintainer review and corrected browser-only/no-workstation-trust plus controller-managed node trust qualification are still pending. These steps are not authorized for owner execution and do not replace the required disposable Debian 13/systemd/SELinux test.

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

1. Run Setup on the infrastructure controller, separate from the Master; access its HTTPS interface from a trusted administrator workstation.
2. Create the offline root using a passphrase of at least 16 characters. Download the public root certificate and encrypted root-key export.
3. Back up the encrypted private-key export offline. Keep the passphrase separately. Never copy the offline root private key to the Master.
4. Generate/retrieve the online intermediate CSR on the Master; download it.
5. Submit the encrypted offline-root export, passphrase and CSR through the authenticated Setup UI. The Setup controller decrypts the root key in process memory, signs the CSR, and returns the intermediate certificate. Do not persist the unencrypted root key or copy it to the target.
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

This is the primary P0-A/#22 host qualification. Use a **full disposable Debian 13 systemd VM or bare-metal target** with SELinux Enforcing, a recoverable snapshot and the one-address/one-NIC layout or optional two-address/one-NIC layout in Section 2. A container, isolated systemd unit fixture, Proxmox LXC or green CI workflow is not a substitute. Do not use a production host.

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


**Direct ingress is implemented on merged Server `main` (PR #192).** Setup's `configure-nats` operation validates the NATS server identity, requires the selected ingress IPv4 to be assigned to a local interface, rejects a Master HTTPS IP:port collision, and writes a direct NATS WSS listener on the selected ingress IPv4 at TCP 443. The native Master-to-NATS TLS listener remains on `127.0.0.1:4222`; do not expose it. NATS terminates WSS/TLS directly; no proxy or separate broker host is needed for this single-node profile.

**External reachability is still an acceptance test.** A separate Agent host must resolve the NATS DNS SAN to the intended ingress, reach TCP4/443 through the actual network/firewall path, and complete TLS 1.3 hybrid WSS plus NATS-only bootstrap. The direct bind/render path has source-level tests, but the paired live CI broker fixture binds its WSS listener to loopback; it is not a substitute for the separate-host test under Server [#53](https://github.com/gitarman94/Euryphos/issues/53), after the Server activation/host gate [#22](https://github.com/gitarman94/Euryphos/issues/22). Issue [#171](https://github.com/gitarman94/Euryphos/issues/171) remains the wider deployment-profile/scale-out workstream, not a requirement to install a separate NATS server for the first five Agents.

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

**Owner alpha execution is BLOCKED pending Server issue [#210](https://github.com/gitarman94/Euryphos/issues/210).** Do not use the currently published source pin `07ec85d07645300012ea868a1ae81b2669b07110` for remote owner testing: it asks the browser workstation to trust an ad-hoc root and requires the target to pre-trust the SSH User CA. No owner workstation trust-store change, PEM copy, root import/removal or certificate-warning bypass is permitted.

**Current state:**
- The published release and its checksum/build evidence remain available for provenance only. They are not an approved remote Setup candidate.
- Historical exact-source CI [#52839179621](https://github.com/gitarman94/Euryphos/actions/runs/52839179621) exercised the old browser-root import design. The Debian 13 results are hosted-container tests, not full-system host qualification.
- The controller-to-target composite SSH user-certificate primitive passed OpenSSH 10.6p1 interoperability, but target-side User CA pre-provisioning remains a bootstrap gap.
- The workstation is browser-only. The unique URL/token remains session authorization; Setup must separately authenticate its HTTPS identity using trust already present in the supported browser. If trusted HTTPS cannot be established for the URL host, fail closed.
- Setup must provision only required public trust anchors from the controller. One physical node receives only local service trust needed for its profile; multiple infrastructure nodes receive the public anchors necessary for peer authentication. Node private keys stay unique and local. No Agent receives SSH trust.

**Next acceptance sequence after #210 is merged and a corrected release is published:**

1. Verify the replacement source pin, build metadata, archive checksum and executable checksums. Confirm there is no root PEM export or workstation trust-store procedure.
2. Run Setup on the infrastructure controller. Open the unique URL in a fresh browser profile; verify browser-trusted HTTPS, TLS 1.3/hybrid policy, token fragment removal, token exclusion from HTML/referrers, and Host/origin checks without any workstation certificate/file/trust-store changes.
3. Configure the deployment inventory and target roles. Verify controller-originated hybrid/composite SSH, target identity and preflight before any mutation.
4. Bootstrap the required public deployment/SSH CA trust on the selected infrastructure nodes. Validate sshd/service configuration before reload, preserve recovery access, prove certificate-authenticated reconnect, remove bounded bootstrap access and verify rollback on interrupted/failed steps.
5. For the currently supported one-node profile, confirm that no unnecessary inter-node trust is installed. Multi-node role placement remains disabled until #171 acceptance; its future tests must verify public trust placement on each node requiring peer authentication and unique per-node private keys.
6. Only after those checks pass, execute the first-install runbook on a disposable full Debian 13/systemd VM or bare-metal Server under #22. Complete NATS/Master activation, all failure cases, SELinux Enforcing, interruption, reboot and recovery.
7. Record exact host/source/package evidence and redacted results against #22. Only after #22 passes may separate Agent qualification under #53 begin.

**Later gates, not prerequisites to #210 or #22:**
- Independent review of merged #190/#192 source and explicit production runbook approval remain deferred until after the alpha and remain production gates.
- External Agent WSS reachability and separate-host enrollment under #53 follow #22. One co-located NATS broker serves the supported single-node profile.
- Gate 0 remains open; Gate 1 remains blocked. No production readiness, multi-node/HA support or PQC Gate 0 closure is implied.

**Current known limits:** No corrected browser-only Setup run or controller-managed node trust bootstrap has passed. No full-system Debian 13 host result has been recorded. Production execution is not authorized.

## Approval and qualification evidence register — 2026-12-30## Approval and qualification evidence register — 2026-12-30

| Gate | Required evidence | Status | Reviewer / evidence reference |
|---|---|---|---|
| Existing Setup candidate | Remote-enabled exact-source pin, clean build, public/internal checksums, formats, Linux help | **PASS — PROVENANCE ONLY; BLOCKED FOR REMOTE USE** | Run [#52839179621](https://github.com/gitarman94/Euryphos/actions/runs/52839179621); source `07ec85d07645300012ea868a1ae81b2669b07110`; ZIP digest `3a44279eb04a18a040f1079b81a7b5d01db6ec6ecd2bee4c8e52acb321c983f2`; binary digest `a8f45b714d413071aab062ad5448856dfc3f0d9da76f27db647da47e9b9020c8`. |
| Installer source-head automation | Go/vet, browser trust, hybrid/composite OpenSSH, release/package, supply-chain, Debian 13/systemd install/Setup-over-SSH/recovery | **PASS — HOSTED CI ONLY** | [#52839179621](https://github.com/gitarman94/Euryphos/actions/runs/52839179621); paired NATS [#52839179574](https://github.com/gitarman94/Euryphos/actions/runs/52839179574). This does not validate #210 or replace full-system VM qualification. |
| Browser-only Setup + node trust bootstrap | Browser-trusted HTTPS with no workstation trust changes; controller provisions required node public CA trust and proves certificate reconnect/rollback | **BLOCKED — ISSUE #210** | No workstation PEM, CA import or trust-store modification. |
| Full Debian 13/systemd Server | Full-system VM/bare metal, SELinux Enforcing, activation/failure/rollback/interruption and reboot/recovery | **PENDING — ISSUE #22** | Hosted container CI is not a substitute. |
| Independent review and production runbook approval | Review #190 then #192; approve exact source/runbook for production use | **DEFERRED UNTIL AFTER ALPHA** | No independent review submitted. |
| Direct NATS WSS configuration | Source binds selected local ingress IPv4:443; native NATS TLS remains loopback; identity SAN and IP:port separation are validated | **IMPLEMENTED — PR #192** | `internal/natsconfig` direct-ingress renderer; Setup configure/activation path; unit tests. |
| External Agent connectivity | DNS, firewall/routing, separate-host TLS 1.3 hybrid WSS and NATS-only bootstrap | **PENDING — ISSUE #53** | Must be exercised after #22 Server activation/host acceptance. One NATS service can serve multiple Agents. |

## 10.1 First-install CRL bootstrap — security boundary

The one-time initial CRL bootstrap is part of Setup's verified SSH install-intermediate operation. It is not a general refresh API or installer shortcut. It may create CRL #1 with zero revoked entries only during journaled first-install CA publication. The helper publishes the issuing chain, creates and reads back the protected CRL, and publishes the trust-root marker only after CRL validation. Retries may resume only the same interrupted first-install operation and must never replace an existing different CA chain, trust root or CRL. If CA/root publication is complete but CRL is missing, fail closed and use centrally audited recovery. Existing-deployment CRL refresh/revocation remains in authenticated Maintenance. No manual CRL writes, reset of revocation entries or synthetic capabilities.

## 10.2 Scoped Setup/Maintenance bearer storage

The scoped bearer travels only through the verified SSH stdin stream, not in remote command strings or curl process arguments. Before use, the remote command verifies /dev/shm is a real, non-symlink root-owned tmpfs directory and its permissions parse safely. Group/other write permission is accepted only with sticky protection. The temporary curl config is created under tmpfs, mode 0600, removed by the cleanup trap, and the shell variable is unset after writing. Unverifiable/unsafe storage fails closed.

These source guards and regressions are in the current PR #192 tree. Full-system runtime behavior still must be qualified under issue #22; a CI/container pass does not replace that host evidence.
