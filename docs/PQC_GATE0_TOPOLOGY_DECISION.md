# PQC Gate 0 — network endpoint and topology architecture

**Status:** Architecture direction approved by the owner; concrete deployment addresses and names remain deployment-specific.
**Scope:** One network model for single-machine installations through large, multi-NIC and clustered deployments.
**Security invariant:** Agent WSS and server-to-NATS sessions terminate TLS at the intended Euryphos endpoint. A routing component may pass encrypted TCP through, but must not terminate TLS, substitute certificates, or weaken the required cryptographic profile.

This record supersedes the earlier A/B/C-only topology proposal. It does not authorize changes to production addresses, DNS, certificates, keys, trust anchors, systemd capabilities, SELinux policy, or live services.

## 1. Architectural decision

Euryphos will configure **logical network endpoints by traffic role**, not by assuming a fixed server count, NIC count, IP count, or port layout.

The architecture must support all of these deployment shapes without changing the Agent protocol or cryptographic trust model:

1. One host, one NIC, one IP address.
2. One host, one NIC, multiple IP addresses.
3. One host with multiple physical NICs and/or VLANs.
4. Master and NATS on separate hosts.
5. Multiple NATS nodes with isolated cluster links and dedicated network capacity.

A physical NIC is never required merely to create another logical endpoint. Conversely, large deployments must be able to dedicate physical NICs and network segments to distinct traffic classes.

The preferred public port is TCP 443 for both Agent WSS and Master HTTPS where the selected address layout permits it.

## 2. Logical endpoint roles

Configuration and validation must treat these as independent endpoints. Each endpoint has its own enablement, bind address, port, advertised DNS name/URL, transport, TLS profile, peer identity policy, client-authentication policy, and firewall exposure.

| Endpoint role | Purpose | Exposure |
|---|---|---|
| Agent WSS | Agent-to-NATS connection | Public/designated Agent network; TCP 443 preferred |
| Master HTTPS | Browser UI and management API | Public/designated management network; TCP 443 preferred |
| Master-to-NATS | Master service connection to NATS | Loopback or private server network; independently authenticated TLS/PQC |
| NATS cluster/route | NATS node-to-node traffic | Private, explicitly designated cluster network only |
| NATS administration/monitoring | Operational health and administration | Disabled or restricted to management networks; never implicitly public |

A listener's **bind address** is not its **advertised address**. NATS and the Agent must advertise/use only names and endpoints reachable by the intended peer. Internal bind addresses, cluster addresses, and management URLs must not leak into Agent connection discovery.

The Master-to-NATS connection and NATS cluster links are separate traffic classes. They must not share permissions, trust assumptions, or a listener merely because they share a NIC.

## 3. Deployment profiles

### Profile S — single host, one NIC, one IP

Master, NATS, and SQLite run on the same host. SQLite remains a local database file and has no network listener.

When both Master HTTPS and Agent WSS must be reachable on the same public IP and TCP 443, use an optional local or edge **Layer-4 TCP dispatcher with TLS ClientHello SNI inspection and TLS passthrough**:

- Public `:443` is owned by the dispatcher.
- The dispatcher routes the raw TCP stream for the approved Master hostname to the Master HTTPS TLS listener.
- It routes the raw TCP stream for the approved NATS hostname to the NATS WSS TLS listener.
- Backends listen on distinct loopback/private ports. In this profile, Master HTTPS must bind to a local backend address/port rather than continuing to own the public `:443` socket; the current generated NATS WSS backend is `127.0.0.1:4223`. Backend ports remain configurable.
- The dispatcher does not terminate TLS, decrypt HTTP/WebSocket content, present a replacement certificate, or hold Euryphos service private keys.
- Agent certificate authentication and broker identity validation occur in the actual NATS TLS endpoint. Master TLS is likewise terminated by Master.
- The dispatcher must not add an unvalidated PROXY-protocol header or otherwise modify the byte stream. Client source-address preservation must use a separately verified mechanism if required.

This is **TCP routing with TLS passthrough**, not TLS inspection. It does reveal connection metadata such as destination hostname and timing, and it can deny or misroute traffic; end-to-end certificate and identity validation must detect a connection forwarded to the wrong TLS endpoint. SNI-based dispatch requires the hostname to be visible in ClientHello. If Encrypted ClientHello (ECH) or another future transport hides it, do not weaken client encryption or guess the backend: use separate IP addresses or an alternate port for that deployment.

If a deployment policy prohibits even a TLS-passthrough dispatcher, the one-IP fallback is to assign TCP `:443` to Agent WSS and a configured nonstandard port (for example, 8443) to Master HTTPS, preserving the preferred corporate-firewall path for Agents. An operator may explicitly reverse that assignment when required. Do not silently insert TLS termination.

Master-to-NATS uses a separate loopback NATS client endpoint with authenticated TLS/PQC. Loopback is a routing location, not a reason to disable encryption or peer authentication. SQLite stays local.

### Profile S2 — one NIC, multiple IP addresses

This is the simplest direct-listener option when the host can be assigned multiple stable IP addresses:

- Master HTTPS binds to its explicit IP on TCP 443.
- NATS WSS binds to a different explicit IP on TCP 443.
- No SNI dispatcher is required.
- Do not use wildcard binds that overlap the other service's address/port.
- A second physical NIC is not required.

The two addresses may be assigned to the same physical NIC, subject to the host/network configuration and routing policy.

### Profile M/L — multiple NICs, VLANs, and dedicated networks

Large deployments may assign dedicated physical or virtual interfaces and network segments to traffic roles, for example:

- Agent-facing ingress.
- Master-to-NATS service traffic.
- NATS cluster/route traffic.
- Administrative and monitoring access.

Each service binds only to its configured address. Firewalls enforce the permitted source/destination pairs. The operating system's routing configuration controls egress; Euryphos must support explicit destination and, where operationally required, source-address/interface routing constraints so Master-to-NATS and cluster traffic use the intended network.

Support must not assume that all NICs share one subnet, that the default route is on the Agent-facing interface, or that inbound binding alone guarantees the correct outbound path. Qualification must test asymmetric routing, source-address selection, failover, and interface loss.

Physical separation is an available capacity and isolation control, not a prerequisite for running Euryphos.

### Profile D — distributed and clustered

Master and NATS may run on separate hosts; NATS may have multiple nodes. Keep the same logical endpoint roles:

- Agents connect only to the advertised Agent WSS endpoint(s).
- Master connects to a designated private NATS client endpoint.
- NATS node routes use their own private endpoint and trust/authorization policy.
- Cluster and administration endpoints are never advertised to Agents.
- A load balancer or dispatcher in front of Agent WSS must use TCP/TLS passthrough unless a separately reviewed, explicitly authorized inspection design is implemented.
- Node discovery, certificates, SNI names, reconnect behavior, and advertised URLs must be tested together before enabling multiple public nodes.

Do not claim high availability or capacity from topology alone. Cluster operation, reconnect storms, routing failover, and durable-message recovery require measured integration evidence.

## 4. Port and listener policy

- Agent WSS: TCP 443 is the preferred default.
- Master HTTPS: TCP 443 is the preferred default.
- Master-to-NATS: private/loopback listener and port are configurable. Preserve the existing source defaults until the implementation phase verifies and deliberately changes them; 8443 is an option, not a mandatory architecture rule.
- NATS cluster/route, gateway, leaf-node, monitoring, and administration listeners: independently configurable; disabled or private by default; never expose them on the Agent-facing endpoint.
- Two independent services may use the same port on different explicit local IP addresses.
- Two services may share one public IP and port only when a declared TCP passthrough dispatcher owns that socket and routes to distinct backend listeners.
- Reject wildcard/address/port overlaps and ambiguous routing before writing service files or enabling services.
- Use the least privilege necessary for low-port binding. If NATS itself binds TCP 443, grant only the NATS service the required capability and narrowly scoped SELinux permission. If a dispatcher owns 443 and NATS uses a high backend port, do not grant NATS low-port capability without another demonstrated need.

Do not make 8443 the assumed Master-to-NATS port or require two IP addresses for every co-located deployment.

## 5. Network and configuration model

Setup and service configuration must represent endpoints by role and allow:

- Explicit IPv4 and IPv6 bind addresses.
- Interface selection or binding where supported by the OS and service.
- Multiple IP addresses on one NIC.
- Multiple physical NICs, VLAN interfaces, bonds/teams, and separate routing domains as configured by the host OS.
- Independent bind and advertised addresses.
- Independent ports and enablement for each traffic role.
- Explicit outbound target and optional source address/interface or routing-policy requirements for private server links.
- Per-endpoint TLS profile, trust bundle, expected DNS SAN, SPIFFE identity, client-certificate requirement, and authorization policy.
- Separate firewall exposure and health checks.

Setup should discover and display available interfaces and addresses, recommend a valid profile, and require explicit confirmation of advertised DNS names. It must not infer a public name from a local hostname or invent addresses.

Validation must detect:
- Same-IP/same-port conflicts, including IPv4/IPv6 wildcard overlaps.
- A wildcard listener colliding with a specific-address listener.
- Duplicate or ambiguous SNI hostname routes.
- Missing or inconsistent advertised DNS SANs and peer identities.
- A public endpoint accidentally bound only to loopback, or an internal endpoint exposed publicly.
- A private Master/cluster destination routed through an unintended interface.
- Any endpoint whose TLS profile is weaker than the required policy.

All generated configuration must be reviewable, deterministic, and safely reversible. A failed validation or service restart must leave the last known-good configuration intact.

## 6. PQC, mTLS, and MITM invariants

The network layout must not change the security requirements:

- Agent WSS, Master-to-NATS, and NATS cluster TLS links must use the approved TLS 1.3 hybrid post-quantum profile wherever those links are in scope. Gate 1's negotiated-state enforcement remains mandatory; topology changes must not bypass it.
- Continue exact service identity validation (DNS SAN plus the provisioned SPIFFE identity where currently required), dedicated Euryphos trust policy, certificate validity/revocation checks, and Agent device-certificate mTLS.
- No classical-only fallback, opportunistic downgrade, automatic trust of arbitrary operating-system roots, or implicit trust because a connection is on loopback/private networks.
- TLS-passthrough routing must forward the original handshake and encrypted stream unchanged. It must not terminate/re-encrypt TLS, replace certificates, or weaken client-certificate authentication.
- A corporate TLS-inspection appliance is a separate, explicitly authorized trust exception. It remains disabled by default and is not enabled by this topology design. PQC does not protect plaintext from a trusted TLS terminator.
- No NKEY/JWT, XKey, device certificate, trust-anchor, CA hierarchy, or stored-key migration is part of this topology change.

## 7. Implementation sequence

1. **Configuration model and validator:** introduce role-specific endpoint configuration, explicit bind/advertised identity separation, collision detection, safe rendering, and rollback.
2. **Single-IP proof:** on disposable Debian 13, demonstrate TCP 443 SNI-based TLS passthrough to Master and NATS; verify each end-to-end certificate, identity, Agent mTLS, TLS 1.3 hybrid negotiation, rejection of wrong-host/wrong-certificate routing, and reconnect behavior. Verify no TLS termination at the dispatcher.
3. **One-NIC/multiple-IP proof:** demonstrate direct Master-IP:443 and NATS-IP:443 listeners without a dispatcher.
4. **Multi-NIC proof:** bind traffic classes to designated addresses/interfaces; test source routing, firewall isolation, interface loss, failover, and asymmetric-routing behavior.
5. **Cluster proof:** qualify NATS node links, node identity, private routing, Agent endpoint discovery, rolling restart, reconnect storm, durable messaging, and recovery.
6. **Platform hardening:** verify least-privilege systemd capabilities, SELinux enforcing policy, firewall state, restart/reboot persistence, and rollback on the supported Debian 13 deployment target.

Do not implement every large-scale feature in the first topology increment. Build the endpoint model so it does not need redesign, then qualify each scale profile in dependency order.

## 8. Gate 0 acceptance evidence

Gate 0 remains open until the following evidence is recorded:

- Configuration schema and Setup validation tests cover all logical endpoint roles and all supported bind/address combinations.
- Single-IP TCP 443 passthrough proof demonstrates both services retain direct TLS termination and their own identities.
- One-NIC/multiple-IP proof demonstrates both services can bind TCP 443 without a physical NIC requirement.
- Multi-NIC testing demonstrates intended ingress and egress path selection and traffic isolation.
- Cluster-link PQC negotiation and identity validation are proven before clustered deployment is claimed supported.
- Negative tests reject wildcard collisions, ambiguous SNI, wrong SAN/SPIFFE identity, untrusted or substituted CA, expired/revoked certificates, classical-only peers, and hybrid downgrade.
- Device certificate authentication, CRL behavior, reconnect, broker restart, certificate rotation, and safe rollback remain intact.
- Disposable Debian 13 evidence records effective listeners, service ownership, systemd capabilities, SELinux decisions, firewall exposure, negotiated TLS group/cipher, and restart/reboot behavior.

Gate 1's negotiated-TLS code candidates remain draft and unmerged until Gate 0 qualification is complete. Passing unit tests or CI does not replace disposable-host evidence.

## 9. Explicit non-goals

- No TLS-terminating reverse proxy for default Agent or Master transport.
- No generic TLS inspection or automatic acceptance of enterprise interception roots.
- No mandatory second NIC, second IP, or fixed 8443 requirement.
- No public exposure of NATS cluster, route, administration, or monitoring listeners.
- No cryptographic downgrade or change to the approved PQC profile.
- No production identity/key migration or live deployment as part of the documentation decision.
