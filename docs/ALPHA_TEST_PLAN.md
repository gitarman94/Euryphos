# Euryphos P0-A — Single-server / small-fleet Alpha Test Plan

**Status:** Alpha candidate available for controlled testing. This is not a production release or production-readiness approval.

**Integration order:** The owner directed that the CI-green P0-A implementation be merged before owner-host deployment testing. PR #190 is merged as `b01436660bb398701aef135eeb3dd0265e383f25`; PR #192 is merged as `ac9dc419aca4eb577fabba177a8d456b46a95dcc`. The merged #192 source branch head was `cab0e433726fbc6137106346d9d468f0af6cba42`; the application/source checkpoint is `fb829a5a1760c7d841981454899b30e2b79f3f39`. The preceding code/test head passed exact-head push Go [#50878086767](https://github.com/gitarman94/Euryphos/actions/runs/50878086767), PR Go [#50878094315](https://github.com/gitarman94/Euryphos/actions/runs/50878094315) and paired live NATS [#50878094063](https://github.com/gitarman94/Euryphos/actions/runs/50878094063); the final commit `cab0e433` changed documentation only. The exact merged source tree passed full push/PR validation at `cab0e433` (runs [#50887950269](https://github.com/gitarman94/Euryphos/actions/runs/50887950269) and [#50887958188](https://github.com/gitarman94/Euryphos/actions/runs/50887958188)); post-merge validate, supply-chain, seven image jobs and NATS passed, while duplicate OpenSSH/Setup container jobs were cancelled after the docs-only main follow-up. Paired NATS on docs-only main snapshot `6aed9fe9` passed [#50889258069](https://github.com/gitarman94/Euryphos/actions/runs/50889258069). Current main `3afa20d6` also passed paired NATS [#51025110720](https://github.com/gitarman94/Euryphos/actions/runs/51025110720); Go validation [#51025110690](https://github.com/gitarman94/Euryphos/actions/runs/51025110690) is still running, with supply-chain, OpenSSH hybrid/composite and seven image jobs passed while `validate` and Debian 13 Setup integration remain active. This merge is an integration step for disposable alpha only, not production authorization.

**Current source:** Server `main` with P0-A integrated at merge commit `ac9dc419aca4eb577fabba177a8d456b46a95dcc`; current documentation-only main commit is `3afa20d6990912974ea238c84631ff9496ef8629`. The immutable installer/source checkpoint used to build the existing candidate is `fb829a5a1760c7d841981454899b30e2b79f3f39`.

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

The workstation Setup UI is a separate temporary loopback-only HTTPS service on the administrator workstation. That loopback restriction applies to the Setup browser UI, not to the NATS Agent-facing WSS listener.

## Implementation versus qualification

The merged PR #192 source includes direct WSS configuration and Setup validation for the selected ingress IP. Unit tests cover SAN validation, explicit IP:443 rendering, no wildcard bind and listener separation. The paired live Agent/NATS CI test exercises the NATS enrollment and certificate lifecycle using a loopback WSS test fixture; it does **not** prove that the real Setup-configured listener is reachable from a different physical/virtual host through the operator's DNS, firewall and routing.

The owner alpha therefore needs to validate both:
1. The one-server installation and local Master/SQLite/NATS activation/readiness path.
2. The same NATS service's external Agent WSS path from separate endpoint hosts, including a five-Agent smoke test after the Server host passes.

The remaining work is real network/host qualification and Agent installer/package acceptance, not adding a second NATS server.

## Exact candidate and CI evidence

Use only the exact-source candidate associated with PR validation [run #50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829):
- GitHub Actions artifact: `euryphos-setup-test-candidate`, artifact ID `17453811376`.
- GitHub artifact digest: `sha256:b8b8d9e61b302f22e84f5f0b6c2dd093bd7cce6bd540f145c5d42cb2066582cc`.
- Artifact size: 25,587,125 bytes; retained until 2027-03-21.
- Embedded build metadata pins Setup's installer source to `fb829a5a1760c7d841981454899b30e2b79f3f39`; Linux amd64 is the native build and its `-h` invocation passed. Windows amd64 and macOS arm64 were cross-compiled, not natively runtime-tested.

Exact-source automation:
- Push Go validation [#50835896804](https://github.com/gitarman94/Euryphos/actions/runs/50835896804) — passed.
- PR Go validation [#50835907829](https://github.com/gitarman94/Euryphos/actions/runs/50835907829) — passed all 11 jobs, including tests/vet, supply-chain, hybrid/composite OpenSSH, installer-lock prerequisites across seven minimal images, Debian 13/systemd install, Setup-over-SSH and SSH-loss recovery.
- Paired live Agent/NATS certificate lifecycle [#50835907796](https://github.com/gitarman94/Euryphos/actions/runs/50835907796) — passed.

The artifact digest is GitHub's archive digest, not an individual executable checksum. Obtain the artifact through the linked run and verify its internal `SHA256SUMS` before executing the Linux binary. Do not use an artifact from an earlier run or a binary built from a moving branch.

## Alpha prerequisites

1. Use one disposable full Debian 13 systemd VM or bare-metal Server with a recoverable snapshot. Do not use production or a host containing an existing/partial Euryphos footprint. The primary full-host profile requires SELinux Enforcing; do not set permissive to obtain a pass.
2. Use a Linux amd64 administrator workstation for the first test. Windows and macOS Setup binaries have only been cross-compiled.
3. Use OpenSSH 10.6+ on workstation and Server. Setup requires hybrid KEX `mlkem768x25519-sha256` and composite host signature `ssh-mldsa44-ed25519`; public-key user authentication must use the same composite signature. Debian 13 stable OpenSSH 10.0p1 is too old; follow the documented backports procedure.
4. The Server needs outbound HTTPS access to Debian package mirrors, GitHub, `proxy.golang.org` and `sum.golang.org`. Keep Go checksum verification enabled and allow the pinned Go toolchain to auto-select.
5. The operator needs root or non-interactive `sudo -n` on the Server.
6. Select one local IPv4 address for NATS WSS. Give the Agent-facing DNS name an A record that resolves to the chosen ingress from the Agent network. The NATS server certificate must contain exactly one DNS SAN for that Agent-facing name plus the required loopback and ingress IP SANs.
7. Prefer NATS WSS on TCP4/443. For a one-IP/one-NIC host, bind Master HTTPS to another port (for example 8443). Open inbound TCP 443 only from the intended Agent networks and permit outbound TCP 443 from those Agents. Keep native NATS TCP 4222 bound to loopback; do not expose it. Allow SSH only from the Setup workstation.

See the [installer operator runbook](INSTALLER_OPERATOR_RUNBOOK.md) for workstation trust, composite SSH, IP/port layout, certificate SAN, firewall, activation and recovery detail.

## Alpha execution sequence

### Stage 1 — Install and qualify the single Server

1. Snapshot the clean target. Confirm there is no prior release, protected configuration/data, Euryphos service or partial install. Stop if clean-target detection is ambiguous.
2. On the workstation, obtain the candidate from run #50835907829, verify `SHA256SUMS`, and run `./euryphos-setup-linux-amd64 -h`. Start Setup and keep its terminal open.
3. Compare the temporary Setup root CA SHA-256 fingerprint with the certificate before importing that public root into the local browser trust store. Never bypass a browser certificate warning. Remove the temporary trust entry when Setup exits.
4. Connect to the Server through Setup. Independently verify the SSH host fingerprint and confirm hybrid KEX/composite host signature; reject classical fallback.
5. Generate and review the single-node plan: one Master, local SQLite and mandatory co-located NATS. Confirm the management IP:port, NATS ingress IP:443, target, account and host-key fingerprint before approving.
6. Execute the clean install once. Complete CA/CRL and service identities through Setup. Configure NATS with the Agent-facing DNS SAN and selected local ingress IP, then confirm the exact NATS certificate fingerprint and activate the broker.
7. Activate Master mTLS using both exact certificate fingerprints. Verify the authenticated publish/subscribe and readiness checks. Create the first administrator only after Master/NATS readiness is true.
8. Verify the actual listener addresses on the Server: NATS WSS on the selected ingress IPv4:443, native NATS TLS on loopback:4222, and Master HTTPS on its separately configured IP:port. Confirm the NATS server certificate DNS SAN matches the Agent URL.

### Stage 2 — Connect remote Agents to that same NATS service

Run this only after Stage 1's Server activation and readiness succeed.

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
