# Euryphos P0-A — Single-server / small-fleet Alpha Test Plan

**Status: BLOCKED pending Server issue [#210](https://github.com/gitarman94/Euryphos/issues/210).** The currently published replacement candidate still requires the browser workstation to import a self-signed Euryphos Setup root and requires SSH User CA trust to be preinstalled on the target. That violates the approved browser-only/controller-managed trust model. Do not use it for remote owner testing. This is not a production release or production-readiness approval.

**Integration order:** Server PR #190, P0-A PR #192, remote-browser PR #207, and controller-originated certificate SSH PR #209 are merged. PR #209 is merged into Server `main` as `07ec85d07645300012ea868a1ae81b2669b07110`. The current Setup candidate was built from a clean checkout of that exact source commit; this is an unsigned disposable alpha, not production authorization.

**Candidate source:** Server `main` / binary source pin `07ec85d07645300012ea868a1ae81b2669b07110`.

## Existing public Setup candidate — provenance only; blocked for remote use

- [Direct public download](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate.zip) — no GitHub account required.
- [Public prerelease page](https://github.com/gitarman94/Euryphos/releases/tag/setup-alpha-07ec85d07645) and [SHA-256 manifest](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate-SHA256SUMS.txt).
- Public release ZIP SHA-256: `3a44279eb04a18a040f1079b81a7b5d01db6ec6ecd2bee4c8e52acb321c983f2`; size 25,266,866 bytes.
- Linux amd64 executable SHA-256: `a8f45b714d413071aab062ad5448856dfc3f0d9da76f27db647da47e9b9020c8`.
- Exact-source [Go validation #52839179621](https://github.com/gitarman94/Euryphos/actions/runs/52839179621) passed all 41 validation steps, including Go tests/vet, release/package checks, headless Chrome remote/loopback trust, Setup builds, hybrid/composite OpenSSH 10.6p1 interoperability and Debian 13/systemd first-install, Setup-over-SSH and SSH-loss/read-only recovery.
- Paired [NATS/Agent lifecycle #52839179574](https://github.com/gitarman94/Euryphos/actions/runs/52839179574) passed.
- Retained artifacts: [candidate bundle](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18277682654), [Debian 13 installer](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18276788196), [Setup-over-SSH](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18277827938), [SSH-loss recovery](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18277147575).

This is hosted CI/container evidence only. The browser trust CI validates the rejected temporary-root-import design; it does not validate the required browser-only workflow. Full-system Debian 13 VM/bare-metal qualification, SELinux-Enforcing host acceptance, actual reboot, corrected controller trust bootstrap and external Agent reachability remain pending. Do not use the current published binary for remote Setup until #210 is resolved.

## Intended topology

**One Euryphos Server is sufficient for a small fleet.** The supported single-node layout co-locates all server-side roles on one Linux host:

- Euryphos Master.
- Local embedded SQLite.
- Mandatory NATS Server v2.15.3.

The managed machines run Euryphos Agent separately. Each Agent opens an outbound authenticated WSS/TLS connection to the co-located NATS service. Five managed machines do not require five brokers, a separate NATS host, a NATS cluster, multiple Masters or a remote database.

On merged Server `main`, Setup and the PKI helper support the direct Agent-facing NATS WSS listener:
- NATS native TLS for the local Master connection stays on `127.0.0.1:4222`.
- Agent WSS binds directly to the selected local ingress IPv4 on TCP 443; TLS terminates in NATS.
- Setup validates that the selected ingress IPv4 is assigned to a local interface, requires the NATS DNS/IP SAN identity and rejects a collision with the Master HTTPS listener.
- No proxy or separate NATS host is required by this single-node layout.

**One NIC and one IPv4 address are sufficient.** Recommended simple layout: NATS WSS on `SERVER_IP:443`; Master HTTPS Console on the same `SERVER_IP` using another port such as `8443`. Both services cannot bind the same `IP:443`. When Master HTTPS must also use TCP 443, assign a second local IPv4 to the same NIC (or another NIC) and bind each service to its own IP. This is an address/port separation requirement, not a requirement for two physical network adapters.

The Setup UI is a temporary HTTPS service on the infrastructure controller. The workstation provides only a browser and must not import, store or remove an Euryphos CA certificate or other infrastructure trust material. The unique URL and high-entropy fragment token remain the session authorization mechanism, but the controller must also present a browser-trusted HTTPS identity for the exact URL host; the URL token does not authenticate the TLS server. The current source instead exports a self-signed Setup root and requires workstation trust-store changes, so remote Setup is blocked by [#210](https://github.com/gitarman94/Euryphos/issues/210). Do not use HTTP or bypass certificate warnings. Controller-managed infrastructure node trust is separate from browser TLS: in a one-node topology, install only trust required locally; in multi-node topologies, distribute only required public trust anchors to nodes that must authenticate peers. Node private keys remain unique and on their owning nodes.

## Implementation versus qualification

The merged PR #192 source includes direct WSS configuration and Setup validation for the selected ingress IP. Unit tests cover SAN validation, explicit IP:443 rendering, no wildcard bind and listener separation. The paired live Agent/NATS CI test exercises the NATS enrollment and certificate lifecycle using a loopback WSS test fixture; it does **not** prove that the real Setup-configured listener is reachable from a different physical/virtual host through the operator's DNS, firewall and routing.

The owner alpha therefore needs to validate both:
1. The one-server installation and local Master/SQLite/NATS activation/readiness path.
2. The same NATS service's external Agent WSS path from separate endpoint hosts, including a five-Agent smoke test after the Server host passes.

The remaining work is real network/host qualification and Agent installer/package acceptance, not adding a second NATS server.

## Exact candidate and CI evidence

Use only the current public release from exact-source [run #52839179621](https://github.com/gitarman94/Euryphos/actions/runs/52839179621), built from `07ec85d07645300012ea868a1ae81b2669b07110`.

- Public prerelease: [setup-alpha-07ec85d07645](https://github.com/gitarman94/Euryphos/releases/tag/setup-alpha-07ec85d07645).
- Anonymous download: [euryphos-setup-test-candidate.zip](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate.zip).
- SHA-256 manifest: [euryphos-setup-test-candidate-SHA256SUMS.txt](https://github.com/gitarman94/Euryphos/releases/download/setup-alpha-07ec85d07645/euryphos-setup-test-candidate-SHA256SUMS.txt).
- Public ZIP SHA-256: `3a44279eb04a18a040f1079b81a7b5d01db6ec6ecd2bee4c8e52acb321c983f2`; Linux amd64 executable SHA-256: `a8f45b714d413071aab062ad5448856dfc3f0d9da76f27db647da47e9b9020c8`.
- `BUILD-INFO.txt` records the exact Server source pin, workflow event commit, clean-tree flag and test-candidate-only status.
- Main validation [#52839179621](https://github.com/gitarman94/Euryphos/actions/runs/52839179621) passed all 41 steps. Paired NATS/Agent lifecycle [#52839179574](https://github.com/gitarman94/Euryphos/actions/runs/52839179574) passed. Hosted checks include remote browser trust, certificate-only controller SSH, OpenSSH 10.6p1 hybrid/composite interoperability, seven distro lock checks, supply-chain checks, package/build validations and Debian 13/systemd install, Setup-over-SSH and injected SSH-loss/recovery.
- Retained evidence: [first install](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18276788196), [Setup-over-SSH](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18277827938), and [SSH-loss recovery](https://github.com/gitarman94/Euryphos/actions/runs/52839179621/artifacts/18277147575).

The public release ZIP and GitHub Actions candidate artifact are distinct archives and do not share a checksum. Verify the downloaded public ZIP against the public manifest, then verify extracted binaries with the included `SHA256SUMS`. The candidate is unsigned and is not production-approved. Hosted CI containers do not replace owner workstation or full-system host qualification.

## Alpha prerequisites

1. Use one disposable full Debian 13 systemd VM or bare-metal Server with a recoverable snapshot. Do not use production or a host containing an existing/partial Euryphos footprint. The primary full-host profile requires SELinux Enforcing; do not set permissive to obtain a pass.
2. Run Setup on a Linux amd64 infrastructure controller host for the first test. Open its HTTPS UI from the separate administrator browser workstation. Windows and macOS Setup binaries have only been cross-compiled.
3. Use OpenSSH 10.6+ on the Setup infrastructure controller and target Server. Setup requires hybrid KEX `mlkem768x25519-sha256` and composite host signature `ssh-mldsa44-ed25519`; public-key user authentication must use the same composite signature. Debian 13 stable OpenSSH 10.0p1 is too old; follow the documented backports procedure.
4. The Server needs outbound HTTPS access to Debian package mirrors, GitHub, `proxy.golang.org` and `sum.golang.org`. Keep Go checksum verification enabled and allow the pinned Go toolchain to auto-select.
5. The configured SSH account needs root or non-interactive `sudo -n` on the target Server.
6. Select one local IPv4 address for NATS WSS. Give the Agent-facing DNS name an A record that resolves to the chosen ingress from the Agent network. The NATS server certificate must contain exactly one DNS SAN for that Agent-facing name plus the required loopback and ingress IP SANs.
7. Prefer NATS WSS on TCP4/443. For a one-IP/one-NIC host, bind Master HTTPS to another port (for example 8443). Open inbound TCP 443 only from the intended Agent networks and permit outbound TCP 443 from those Agents. Keep native NATS TCP 4222 bound to loopback; do not expose it. Allow SSH only from the Setup infrastructure controller.

See the [installer operator runbook](INSTALLER_OPERATOR_RUNBOOK.md) for the #210 blocker, browser-only HTTPS requirements, controller-to-target composite SSH, node trust distribution, IP/port layout, certificate SAN, firewall, activation and recovery detail.

## Alpha execution sequence

### Execution record and exact-source preflight

This checklist is for the owner on disposable hosts, not authorization for this coding workstation to install, reboot or alter trust. Record each row as **PASS / FAIL / BLOCKED / NOT RUN**, with timestamp, executor, exact command/UI action and redacted evidence filename. No row starts as passed. Stop on a failure or unavailable prerequisite; do not convert a skipped test into acceptance.

**Order:** resolve #210 (browser-trusted HTTPS without workstation trust changes, plus controller-managed SSH/service-CA bootstrap and distribution) → validate the corrected Setup controller and trust lifecycle → full Server #22 acceptance (including failures and reboot) → one separate Linux Agent → five separate Linux Agents under #53. The current release is blocked and W1 is not an instruction to modify the workstation trust store. Activation/readiness alone is not #22 acceptance. Independent source review and production runbook approval remain post-alpha gates. The runbook approval register is unchanged.

1. **BLOCKED:** do not use the currently published `setup-alpha-07ec85d07645` binary for remote owner testing. It includes the rejected browser-root import and preinstalled-target-CA assumptions. Wait for the new source-pinned candidate that closes [#210](https://github.com/gitarman94/Euryphos/issues/210). The earlier `setup-alpha-8a5edc7f0d55` release is also superseded. Do not use a moving-branch build or an earlier Actions artifact.
2. Install and execute the replacement Setup binary on the Linux amd64 **infrastructure controller host**. Open its authenticated HTTPS UI from the separate administrator browser workstation. The browser workstation must not provide an SSH agent, SSH private-key file or network route to target SSH.
3. Verify the replacement's build metadata and SHA256SUMS against its immutable release manifest before execution. Record the exact release URL, source pin, ZIP and executable checksums. Do not use a moving branch build or any prior Actions artifact.

4. Fill the host record before execution: controller OS/OpenSSH versions; separate browser-workstation OS/browser version; target image/kernel/architecture and console/snapshot ID; Server management IPv4/port; NATS local ingress IPv4, exclusive A record and exact DNS/IP/SPIFFE SANs; firewall rules; operator account and independently verified composite SSH host fingerprint. Linux baseline is 2 vCPU/2 GiB RAM/10 GB disk/5 GB free. Run target `cat /etc/os-release`, `uname -a`, `systemctl --version`, `getenforce`, `ip -4 address`, `df -h`, `free -h`, `ss -ltnp`, `ssh -V`, `sudo -n true` and `sudo sshd -T`. Require full Debian 13/systemd, SELinux **Enforcing**, OpenSSH 10.6+ effective hybrid/composite policy and snapshot/console recovery. Do not install packages or change sshd until the owner follows runbook §3 with a rollback plan.
5. Verify package/GitHub/Go proxy/checksum access, with checksum verification enabled. Inspect existing Euryphos state only through Setup clean-target scan. Any prior/partial footprint or ambiguous scan blocks installation; never purge it to make preflight pass.

| ID / owner | Execute using the unchanged runbook | Required evidence / successor |
|---|---|---|
| W1 — controller/browser boundary owner | After #210 provides a corrected build: open the unique Setup URL in an ordinary supported browser with no Euryphos trust-store import, file copy, local private key or SSH capability. Verify browser-trusted HTTPS for the exact URL host, TLS 1.3/hybrid policy, URL-fragment token removed from the address bar and absent from HTML/referrers, token rejection/acceptance, Host/origin checks, and no workstation trust or filesystem mutation. Separately verify controller-side target trust bootstrap on the selected infrastructure node(s), including public-CA placement, unique node keys, sshd validation/reload, certificate reconnect, cleanup and rollback. | Browser/OS version, URL host, certificate chain metadata, controller/target fingerprints and per-node trust inventory; no workstation CA fingerprints/import record. |
| W2 — controller owner | §5.2/owner restart case: interrupt at the documented initial-CRL transaction boundary on the disposable target; restart on the controller as the same controller OS user; reconnect only to the same host/port/account/fingerprint; read-only inspection, fresh proof rotation, no bearer persistence or consumed-plan replay. | Redacted operation ID, before/after receipt, restart/reconnect result; keep raw private journal local. Corrected W1/W2 acceptance permits S1, not Agents. |

The separate [W2 interruption procedure review draft](W2-REVIEW-DRAFT.md) is **not approved and has not been executed**. It does not change the runbook approval register. The owner and an independent maintainer must approve the exact observer, process identity, synchronization boundary and stop/restart method before W2 begins.
| S1 — host owner, #22 | §§5–6.6: clean target, approve exact pinned-source/digest plan, install once; verify staged NATS, protected manifest/service identities, initial signed CRL #1 and SELinux labels. First-admin remains blocked before readiness. Confirm NATS fingerprint, then Master/server fingerprints and authorized ACL probe, then readiness and first login. | Plan/manifest public metadata, account/mode/label observations, activation/readiness/first-admin receipts; no keys/env secrets. |
| S2 — host owner, #22 | §6.7 **every failure row**: unavailable NATS, wrong fingerprints, rejected mTLS/ACL probe, restart failure, actual Setup/SSH interruption and active-installer inspection refusal. Compare exact prior state with restored state or protected blocked pending state. Run malformed-journal case only in the isolated fixture; do not corrupt real journals. | One dated result per injection with service/readiness before/after and rollback evidence. Unsafe/unavailable injection stays NOT RUN and blocks acceptance. |
| S3 — host owner, #22 | §6.7 valid pending-journal reboot, then separate successful-install actual reboot. Recheck services/SQLite integrity/CRL/certificates/admin/audit and SELinux Enforcing. `sudo systemctl status euryphos.service euryphos-nats.service --no-pager`; `sudo ss -ltnp`; `sudo ausearch -m AVC,USER_AVC -ts boot`. Inspect public certificate metadata and readiness through Setup; do not dump protected env, journal or DB contents into logs. | New boot ID, before/after state, integrity result and AVC review. #22 acceptance record must cover S1–S3, not just a successful install. |
| A1 — endpoint owner, #53 | Only after #22 acceptance: resolve ingress A record from a separate disposable Linux host, prove TCP4/443 routing, exact SAN/trust/hybrid profile, NATS-only bootstrap, Server UUID/local key/per-device ACL, wrong credential/cross-device authorization negatives, presence/inventory/authorized Job/result, disconnect/restart/renewal/revocation/recovery. Never enable HTTPS or SSH on Agent as fallback. | Exact Agent provenance and network/lifecycle record. A1 acceptance permits A5. |
| A5 — endpoint owner, #53 | Repeat for four more separate Linux hosts against the **same** broker. Confirm five unique identities, isolated work/results and reconnect/service-restart outcomes. | Per-device records and five-Agent smoke result; not capacity, Windows parity or HA acceptance. |

**Agent provenance before A1:** no exact-source Agent installer artifact is selected by this plan. This is an explicit pre-execution dependency, not permission to install the scanner/runtime dirty trees. The owner must select a policy-accepted exact Agent SHA/package and retain checksum/build/workflow/license evidence. Agent main observed 2026-12-22 is `23658c320f33d19acd055c323b9b533d9aa73e99`; #86 remains supply-chain blocked. If building an owner-approved source candidate, use a clean detached checkout of its full SHA, run readonly tests/vet/build and `scripts/test-installer.sh`, record `go version -m`/SHA-256 of the actual binary and installer. Run the installer from that complete checkout so it cannot bootstrap moving `main`; do not use the runbook's development `curl | bash` example for exact-source qualification. Use `install --help` from that same source for supported options and hidden credential entry. Main still needs the legacy `--server-url` configuration, which is not an approved HTTP transport; #87 removes it. Do not mix installer options across sources or claim #173 closed.

**Credential semantics:** the shared bootstrap credential is reusable under the current architecture, not an approved one-time token design. Record wrong-credential and cross-device certificate/proof rejection; do not assume that a second valid enrollment using the shared credential must fail. Scope/reuse/rotation/quotas remain owner decisions. No secrets in command arguments/history/evidence.

**Evidence record:** store locally in a new private directory per run; redact before any separately authorized GitHub publication. Include artifact/run/source SHA, archive-versus-binary hashes, `BUILD-INFO`, host/snapshot/version/network metadata, each row's result, command/action/time, redacted log paths, public fingerprints, failure/recovery/reboot records and explicit missing/skip reason. Owner signs workstation acceptance, then records #22 acceptance, then #53 results; no automatic issue closure. Keep raw journals on their hosts, not in the evidence upload. Hash the redacted evidence set. A FAIL/BLOCKED/NOT RUN required row prevents its stage acceptance.

### Stage 1 — Install and qualify the single Server — blocked pending #210

**Do not execute this stage with the existing `setup-alpha-07ec85d07645` binary.** It creates a self-signed Setup browser root that requires workstation trust-store modification and does not bootstrap target SSH User CA trust. The candidate is retained only for provenance. Server [#210](https://github.com/gitarman94/Euryphos/issues/210) must be complete and a corrected exact-source release must be published before this stage can start.

After #210 is accepted, execute the following acceptance sequence with only the replacement candidate and its published checksums:

1. Verify exact release URL, source SHA, clean-tree build metadata, public archive digest and extracted binary checksums. Confirm the replacement has no browser-root PEM export/import path.
2. Start Setup on the infrastructure controller. From a fresh browser profile, open only the unique URL. Verify the browser-trusted HTTPS certificate identity matches the URL host, TLS 1.3 and the approved hybrid group are negotiated, and no workstation certificate file or trust-store changes are made. Confirm token fragment removal, no token in served HTML/referrers, invalid-token rejection, valid session access and Host/origin enforcement.
3. Connect only from the infrastructure controller to the disposable target over hybrid/composite SSH. Verify Setup bootstraps the public SSH User CA trust on the target, validates sshd configuration before reload, preserves recovery access, proves certificate-authenticated reconnect and removes the bootstrap credential. Verify the Host CA validates the target's unique host key/principals; never copy private host keys.
4. For the single-node profile, verify only the local service trust required by Master, SQLite and co-located NATS is installed; there must be no unnecessary remote/inter-node trust. If and when multi-node deployment is enabled under #171, separately verify that only the required public CA anchors are installed on every node requiring peer authentication.
5. Inspect the clean target and verify there is no prior release, protected configuration/data, Euryphos service or partial installation. Stop if the scan is ambiguous.
6. Generate and review the single-node plan: one Master, local SQLite and mandatory co-located NATS. Confirm management IP:port, NATS ingress IP:443, target, account, SSH host identity, trust placement and exact source/artifact digests before approval.
7. Execute the clean install once. Complete deployment CA/CRL and service identities through Setup. Configure NATS with the Agent-facing DNS SAN and selected local ingress IP; confirm the exact NATS certificate fingerprint and activate the broker.
8. Activate Master mTLS using both exact certificate fingerprints. Verify authenticated publish/subscribe and readiness. Create the first administrator only after Master/NATS readiness is true.
9. Verify actual listener addresses: NATS WSS on selected ingress IPv4:443, native NATS TLS on loopback:4222, and Master HTTPS on its separately configured IP:port. Record failure injection, SSH interruption, rollback, reboot and recovery evidence under #22.

### Stage 2 — Connect remote Agents to that same NATS service

Run this only after the complete #22 Server host acceptance (S1–S3 above), not merely activation/readiness, is recorded.

1. From a separate disposable endpoint, resolve the NATS Agent-facing DNS name and verify it reaches the selected Server ingress. Confirm TCP4/443 connectivity through the actual LAN/VPN/cloud routing and firewall path.
2. Install one Agent using the approved NATS-only bootstrap path. Supply the NATS WSS URL, dedicated broker CA, deployment identity, broker SPIFFE identity and the deployment bootstrap credential using the documented protected/interactive path. Do not supply SSH credentials to Agents.
3. Confirm the Server allocates a unique device UUID and certificate; the Agent retains its private key locally and connects outbound to the same co-located NATS broker using per-device authorization.
4. Validate presence, inventory, a simple authorized Job/result round trip, disconnect/reconnect and Agent service restart. Confirm there is no Agent HTTPS enrollment/management fallback and no Agent SSH.
5. Repeat for four more separate endpoint machines. Confirm five distinct Agent identities are connected to the one Server/NATS instance and each device receives only its own authorized work/results. This is a five-device alpha smoke test, not a fleet-capacity or million-endpoint claim.

Do not create another NATS instance for each endpoint. Do not expose native NATS TCP 4222, widen the WSS listener to a wildcard, weaken TLS, or hand-edit the generated NATS configuration to force connectivity.

## Stop and recovery rules

- On unexpected error, interrupted SSH or `needs_inspection`, stop. Do not blindly retry installation or start a second operation.
- Use Setup's read-only **Inspect first-install outcome** recovery against the same SSH host, port, account and approved host-key fingerprint. If the existing state cannot be proved, leave the host untouched and restore the snapshot.
- Do not remove the installer lock, delete recovery journals, edit the deployment manifest or protected files, hand-edit systemd units, or manually rotate/revoke PKI material to recover.
- Restore the clean snapshot between destructive alpha repetitions unless Setup explicitly reports a validated recovery/rollback outcome.

## Alpha exit criteria

The alpha pass records separate results for both stages.

**Server stage:**
- Workstation temporary-trust lifecycle and hybrid/composite SSH pass.
- Protected manifest, expected service identities/files and SELinux labels are correct.
- Master, local SQLite and one co-located NATS service install and remain healthy.
- NATS WSS binds the selected local interface IPv4 on TCP 443; Master HTTPS does not collide; native NATS TLS remains loopback-only.
- Exact-fingerprint NATS activation, Master mTLS activation, authorized readiness and first-admin gating pass.

**Five-Agent stage:**
- At least five separate endpoint machines establish outbound TLS 1.3 hybrid WSS/TCP 443 sessions to the same NATS server.
- Each Agent receives a unique Server-assigned identity and uses its per-device certificate/ACL.
- Presence, inventory, Job/result, disconnect/reconnect and service restart work for all five.
- Wrong bootstrap credentials are rejected; no Agent HTTPS or SSH fallback occurs.

Retain a redacted evidence record with exact Server/Agent source SHAs, Setup/Agent binary hashes, controller/browser-workstation/target/Agent OS and OpenSSH versions, DNS/IP/port and firewall observations, certificate fingerprints, per-Agent identity IDs, phase outcomes and pass/fail. Never record private keys, tokens, passwords or private certificate material.

A successful five-Agent alpha proves this small single-server use case only. It does not close Gate 0, full production qualification, Windows/macOS native qualification, distributed/HA support or release approval.
