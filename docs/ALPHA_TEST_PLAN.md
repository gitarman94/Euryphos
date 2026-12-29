# Euryphos P0-A — Single-server / small-fleet Alpha Test Plan

**Status:** The previous remote-enabled candidate is superseded for browser trust because it requires a VM-side file-transfer path. The terminal-copy helper in Server PR #208 is under exact-source validation; no replacement artifact is available until that run passes. This remains controlled alpha testing, not production authorization.

**Integration order:** Server PR #190, P0-A PR #192 and remote-workstation PR #207 are merged. PR #208 adds the terminal-copy certificate helper and clarifies the browser-only / SSH boundary; its exact-source validation is pending. The previously published source pin `ee974d57363b49e8ceb43a1b1e42d86c74d84d16` does not include that helper and is not the candidate for the current browser-trust test.

**Current candidate source:** Pending PR #208 exact-source validation and replacement artifact publication. The previous product-code baseline is Server main `2d99e1c1e5ea855d078ac6c673cbc2bf03acfd09`.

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

The workstation Setup UI is a separate temporary HTTPS service. It binds to loopback by default; explicit `--remote` mode binds to one selected VM IPv4 address for access from the administrator's browser workstation. If more than one active IPv4 is present, Setup prompts for a numbered interface selection before opening the listener; `--ipv4 <address>` selects a local address directly for non-interactive startup. A second isolated HTTP listener serves only a static certificate-paste helper; it has no Setup token or API access. The VM terminal prints the public PEM block, which the operator copies into that page to create a local workstation download. The workstation verifies the downloaded DER SHA-256 against the terminal value before trusting the root. No SSH/SCP or VM file transfer is needed for trust bootstrap. This Setup access mode is independent of the NATS Agent-facing WSS listener.

## Implementation versus qualification

The merged PR #192 source includes direct WSS configuration and Setup validation for the selected ingress IP. Unit tests cover SAN validation, explicit IP:443 rendering, no wildcard bind and listener separation. The paired live Agent/NATS CI test exercises the NATS enrollment and certificate lifecycle using a loopback WSS test fixture; it does **not** prove that the real Setup-configured listener is reachable from a different physical/virtual host through the operator's DNS, firewall and routing.

The owner alpha therefore needs to validate both:
1. The one-server installation and local Master/SQLite/NATS activation/readiness path.
2. The same NATS service's external Agent WSS path from separate endpoint hosts, including a five-Agent smoke test after the Server host passes.

The remaining work is real network/host qualification and Agent installer/package acceptance, not adding a second NATS server.

## Previous candidate and CI evidence — superseded for browser-trust testing

The prior remote-enabled candidate from exact-source validation [run #52153005198](https://github.com/gitarman94/Euryphos/actions/runs/52153005198) is retained for its test evidence but does not contain the terminal-copy helper. Do not use its artifact for the current no-SSH browser trust test:
- GitHub Actions artifact: `euryphos-setup-test-candidate`, [artifact ID 17993746966](https://github.com/gitarman94/Euryphos/actions/runs/52153005198/artifacts/17993746966), [direct anonymous download](https://nightly.link/gitarman94/Euryphos/suites/141010245099/artifacts/17993746966).
- Binary source pin: `ee974d57363b49e8ceb43a1b1e42d86c74d84d16`; the exact tree is merged to Server main as `2d99e1c1e5ea855d078ac6c673cbc2bf03acfd09`.
- GitHub artifact ZIP SHA-256: `62fb3356d126ae64f193fe2c15cce69155f6f74214355725b40ddfd9ef00b4a7`; 25,637,360 bytes; expires 2027-03-27.
- Internal Linux amd64 executable SHA-256: `d0fc33d5fa2ad349b3ba424c3627b63ce8ed838f7eff2e636b46ec4610da88e6`.
- Exact-source CI [#52153005198](https://github.com/gitarman94/Euryphos/actions/runs/52153005198) passed Go tests/vet, supply-chain checks, Setup browser trust tests for loopback and remote IPv4, cross-platform Setup builds, OpenSSH hybrid/composite interoperability, Debian 13/systemd container first-install, Setup-over-SSH and SSH-loss/read-only recovery.
- Retained Debian 13 evidence: [systemd installer #17993446442](https://github.com/gitarman94/Euryphos/actions/runs/52153005198/artifacts/17993446442), [Setup-over-SSH #17993517785](https://github.com/gitarman94/Euryphos/actions/runs/52153005198/artifacts/17993517785), and [SSH-loss recovery #17993561922](https://github.com/gitarman94/Euryphos/actions/runs/52153005198/artifacts/17993561922).

The workflow built Setup from a clean checkout of the pinned source, verified the VCS revision and clean-tree flag, checked the binaries against the included `SHA256SUMS`, confirmed formats and ran Linux Setup help. The archive digest is the ZIP SHA-256, not the executable checksum. This is an unsigned disposable test candidate, not a signed release or production-approved installer.

## Alpha prerequisites

1. Use one disposable full Debian 13 systemd VM or bare-metal Server with a recoverable snapshot. Do not use production or a host containing an existing/partial Euryphos footprint. The primary full-host profile requires SELinux Enforcing; do not set permissive to obtain a pass.
2. Use a Linux amd64 administrator workstation for the first test. Windows and macOS Setup binaries have only been cross-compiled.
3. For browser-only Setup UI/trust testing, SSH is not required. OpenSSH 10.6+ on workstation and Server is required only when proceeding to target provisioning/management. Setup then requires hybrid KEX `mlkem768x25519-sha256` and composite host signature `ssh-mldsa44-ed25519`; public-key user authentication must use the same composite signature. Debian 13 stable OpenSSH 10.0p1 is too old; follow the documented backports procedure.
4. The Server needs outbound HTTPS access to Debian package mirrors, GitHub, `proxy.golang.org` and `sum.golang.org`. Keep Go checksum verification enabled and allow the pinned Go toolchain to auto-select.
5. The operator needs root or non-interactive `sudo -n` on the Server.
6. Select one local IPv4 address for NATS WSS. Give the Agent-facing DNS name an A record that resolves to the chosen ingress from the Agent network. The NATS server certificate must contain exactly one DNS SAN for that Agent-facing name plus the required loopback and ingress IP SANs.
7. Prefer NATS WSS on TCP4/443. For a one-IP/one-NIC host, bind Master HTTPS to another port (for example 8443). Open inbound TCP 443 only from the intended Agent networks and permit outbound TCP 443 from those Agents. Keep native NATS TCP 4222 bound to loopback; do not expose it. Allow SSH only from the Setup workstation when target provisioning is being tested; it is not needed for browser-only trust/UI testing.

See the [installer operator runbook](INSTALLER_OPERATOR_RUNBOOK.md) for workstation trust, composite SSH, IP/port layout, certificate SAN, firewall, activation and recovery detail.

## Alpha execution sequence

### Execution record and exact-source preflight

This checklist is for the owner on disposable hosts, not authorization for this coding workstation to install, reboot or alter trust. Record each row as **PASS / FAIL / BLOCKED / NOT RUN**, with timestamp, executor, exact command/UI action and redacted evidence filename. No row starts as passed. Stop on a failure or unavailable prerequisite; do not convert a skipped test into acceptance.

**Order:** actual owner workstation trust/restart acceptance → full Server #22 acceptance (including failures and reboot) → one separate Linux Agent → five separate Linux Agents under #53. Activation/readiness alone is not #22 acceptance. Independent source review and production runbook approval remain post-alpha gates. The runbook approval register is unchanged.

1. Download artifact **17993746966** from run **52153005198** using the [direct anonymous download](https://nightly.link/gitarman94/Euryphos/suites/141010245099/artifacts/17993746966). It is the remote-enabled candidate. Verify ZIP SHA-256 `62fb3356d126ae64f193fe2c15cce69155f6f74214355725b40ddfd9ef00b4a7` before extraction. A client that repackages files may produce a different ZIP: do not call that archive-digest verified.
2. In the extracted candidate directory on the Linux amd64 workstation:

   ```bash
   set -euo pipefail
   cat BUILD-INFO.txt
   grep -Fq 'ee974d57363b49e8ceb43a1b1e42d86c74d84d16' BUILD-INFO.txt
   sha256sum --check SHA256SUMS
   file euryphos-setup-linux-amd64
   chmod u+x euryphos-setup-linux-amd64
   ./euryphos-setup-linux-amd64 -h
   sha256sum euryphos-setup-linux-amd64 BUILD-INFO.txt SHA256SUMS
   ```

   Require ELF x86-64, exact installer source pin above and all manifest entries passing. GitHub artifact uploads do not preserve executable permission; restore it only after checksum verification, before invoking the binary. Retain metadata/hashes; no Windows/macOS native qualification is implied. The source-built target may have a different binary hash; record it separately with the source pin/installer digest from the reviewed Setup plan and protected manifest.
3. Fill the host record before execution: workstation OS/browser/OpenSSH versions; target image/kernel/architecture and console/snapshot ID; Server management IPv4/port; NATS local ingress IPv4, exclusive A record and exact DNS/IP/SPIFFE SANs; firewall rules; operator account and independently verified composite SSH host fingerprint. Linux baseline is 2 vCPU/2 GiB RAM/10 GB disk/5 GB free. Run target `cat /etc/os-release`, `uname -a`, `systemctl --version`, `getenforce`, `ip -4 address`, `df -h`, `free -h`, `ss -ltnp`, `ssh -V`, `sudo -n true` and `sudo sshd -T`. Require full Debian 13/systemd, SELinux **Enforcing**, OpenSSH 10.6+ effective hybrid/composite policy and snapshot/console recovery. Do not install packages or change sshd until the owner follows runbook §3 with a rollback plan.
4. Verify package/GitHub/Go proxy/checksum access, with checksum verification enabled. Inspect existing Euryphos state only through Setup clean-target scan. Any prior/partial footprint or ambiguous scan blocks installation; never purge it to make preflight pass.

| ID / owner | Execute using the unchanged runbook | Required evidence / successor |
|---|---|---|
| W1 — workstation owner | §4 and **Owner-workstation profile acceptance**: verify default mode binds loopback only; start `--remote` on the VM, confirm sole-IP auto-selection or numbered multi-interface selection occurs before bind; confirm both the static HTTP helper and HTTPS Setup listeners bind only the selected IPv4; copy the public PEM block from the VM terminal into the browser helper, download locally and verify its DER SHA-256 against the terminal value before trust; check helper Host/method/path rejection, lack of Setup token/API, no certificate-text upload, HTTPS Host/origin rejection; verify the 256-bit token appears only in the terminal-printed URL fragment, is absent from the initial HTTP request and Referer, is moved into tab-scoped `sessionStorage`, is removed from the address bar and served HTML, and is sent on API calls only in `X-Euryphos-Setup-Token`; verify missing/wrong-token API rejection and that stopping the Setup process invalidates the token (closing the tab alone does not); verify the browser rejects before import, accepts only after exact-root import, rejects after removal, checks normal/forced-exit PEM cleanup and accepts a new root only after its own verified import. This browser-only W1 test requires no SSH; leave the optional target-connection form collapsed on the Setup browser session page. Never bypass certificate warnings. Restrict both remote ports to the workstation IP. | OS/browser/binary/source, helper/HTTPS ports, fingerprint, selected interface/address, helper/Host/origin/token checks and trust lifecycle record. |
| W2 — workstation owner | §5.2/owner restart case: interrupt at the documented initial-CRL transaction boundary on the disposable target; restart as same user; reconnect only to same host/port/account/fingerprint; read-only inspection, fresh proof rotation, no bearer persistence or consumed-plan replay. | Redacted operation ID, before/after receipt, restart/reconnect result; keep raw private journal local. W1/W2 acceptance permits S1, not Agents. |

The separate [W2 interruption procedure review draft](W2-REVIEW-DRAFT.md) is **not approved and has not been executed**. It does not change the runbook approval register. The owner and an independent maintainer must approve the exact observer, process identity, synchronization boundary and stop/restart method before W2 begins.
| S1 — host owner, #22 | §§5–6.6: clean target, approve exact pinned-source/digest plan, install once; verify staged NATS, protected manifest/service identities, initial signed CRL #1 and SELinux labels. First-admin remains blocked before readiness. Confirm NATS fingerprint, then Master/server fingerprints and authorized ACL probe, then readiness and first login. | Plan/manifest public metadata, account/mode/label observations, activation/readiness/first-admin receipts; no keys/env secrets. |
| S2 — host owner, #22 | §6.7 **every failure row**: unavailable NATS, wrong fingerprints, rejected mTLS/ACL probe, restart failure, actual Setup/SSH interruption and active-installer inspection refusal. Compare exact prior state with restored state or protected blocked pending state. Run malformed-journal case only in the isolated fixture; do not corrupt real journals. | One dated result per injection with service/readiness before/after and rollback evidence. Unsafe/unavailable injection stays NOT RUN and blocks acceptance. |
| S3 — host owner, #22 | §6.7 valid pending-journal reboot, then separate successful-install actual reboot. Recheck services/SQLite integrity/CRL/certificates/admin/audit and SELinux Enforcing. `sudo systemctl status euryphos.service euryphos-nats.service --no-pager`; `sudo ss -ltnp`; `sudo ausearch -m AVC,USER_AVC -ts boot`. Inspect public certificate metadata and readiness through Setup; do not dump protected env, journal or DB contents into logs. | New boot ID, before/after state, integrity result and AVC review. #22 acceptance record must cover S1–S3, not just a successful install. |
| A1 — endpoint owner, #53 | Only after #22 acceptance: resolve ingress A record from a separate disposable Linux host, prove TCP4/443 routing, exact SAN/trust/hybrid profile, NATS-only bootstrap, Server UUID/local key/per-device ACL, wrong credential/cross-device authorization negatives, presence/inventory/authorized Job/result, disconnect/restart/renewal/revocation/recovery. Never enable HTTPS or SSH on Agent as fallback. | Exact Agent provenance and network/lifecycle record. A1 acceptance permits A5. |
| A5 — endpoint owner, #53 | Repeat for four more separate Linux hosts against the **same** broker. Confirm five unique identities, isolated work/results and reconnect/service-restart outcomes. | Per-device records and five-Agent smoke result; not capacity, Windows parity or HA acceptance. |

**Agent provenance before A1:** no exact-source Agent installer artifact is selected by this plan. This is an explicit pre-execution dependency, not permission to install the scanner/runtime dirty trees. The owner must select a policy-accepted exact Agent SHA/package and retain checksum/build/workflow/license evidence. Agent main observed 2026-12-22 is `23658c320f33d19acd055c323b9b533d9aa73e99`; #86 remains supply-chain blocked. If building an owner-approved source candidate, use a clean detached checkout of its full SHA, run readonly tests/vet/build and `scripts/test-installer.sh`, record `go version -m`/SHA-256 of the actual binary and installer. Run the installer from that complete checkout so it cannot bootstrap moving `main`; do not use the runbook's development `curl | bash` example for exact-source qualification. Use `install --help` from that same source for supported options and hidden credential entry. Main still needs the legacy `--server-url` configuration, which is not an approved HTTP transport; #87 removes it. Do not mix installer options across sources or claim #173 closed.

**Credential semantics:** the shared bootstrap credential is reusable under the current architecture, not an approved one-time token design. Record wrong-credential and cross-device certificate/proof rejection; do not assume that a second valid enrollment using the shared credential must fail. Scope/reuse/rotation/quotas remain owner decisions. No secrets in command arguments/history/evidence.

**Evidence record:** store locally in a new private directory per run; redact before any separately authorized GitHub publication. Include artifact/run/source SHA, archive-versus-binary hashes, `BUILD-INFO`, host/snapshot/version/network metadata, each row's result, command/action/time, redacted log paths, public fingerprints, failure/recovery/reboot records and explicit missing/skip reason. Owner signs workstation acceptance, then records #22 acceptance, then #53 results; no automatic issue closure. Keep raw journals on their hosts, not in the evidence upload. Hash the redacted evidence set. A FAIL/BLOCKED/NOT RUN required row prevents its stage acceptance.

### Stage 1 — Install and qualify the single Server

1. Snapshot the clean target. Confirm there is no prior release, protected configuration/data, Euryphos service or partial install. Stop if clean-target detection is ambiguous.
2. On the workstation, obtain the remote-enabled candidate from run #52153005198, verify the ZIP digest and internal `SHA256SUMS`, and run `./euryphos-setup-linux-amd64 -h`. Start Setup and keep its terminal open.
3. Compare the temporary Setup root CA SHA-256 fingerprint with the certificate before importing that public root into the local browser trust store. Never bypass a browser certificate warning. Remove the temporary trust entry when Setup exits.
4. Connect to the Server through Setup. Independently verify the SSH host fingerprint and confirm hybrid KEX/composite host signature; reject classical fallback.
5. Generate and review the single-node plan: one Master, local SQLite and mandatory co-located NATS. Confirm the management IP:port, NATS ingress IP:443, target, account and host-key fingerprint before approving.
6. Execute the clean install once. Complete CA/CRL and service identities through Setup. Configure NATS with the Agent-facing DNS SAN and selected local ingress IP, then confirm the exact NATS certificate fingerprint and activate the broker.
7. Activate Master mTLS using both exact certificate fingerprints. Verify the authenticated publish/subscribe and readiness checks. Create the first administrator only after Master/NATS readiness is true.
8. Verify the actual listener addresses on the Server: NATS WSS on the selected ingress IPv4:443, native NATS TLS on loopback:4222, and Master HTTPS on its separately configured IP:port. Confirm the NATS server certificate DNS SAN matches the Agent URL.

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

Retain a redacted evidence record with exact Server/Agent source SHAs, Setup/Agent binary hashes, workstation/target/Agent OS and OpenSSH versions, DNS/IP/port and firewall observations, certificate fingerprints, per-Agent identity IDs, phase outcomes and pass/fail. Never record private keys, tokens, passwords or private certificate material.

A successful five-Agent alpha proves this small single-server use case only. It does not close Gate 0, full production qualification, Windows/macOS native qualification, distributed/HA support or release approval.
