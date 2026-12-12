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

Master, NATS, and the SQLite engine run on the same host. In compact mode SQLite is a local database file and has no network listener; an optional local Storage service API may be introduced without changing the storage contract.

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

Master-to-NATS uses a separate loopback NATS client endpoint with authenticated TLS/PQC. Loopback is a routing location, not a reason to disable encryption or peer authentication. The SQLite file stays on the local persistent disk of its owning process/service; Masters access a remote storage node only through the authenticated Storage API.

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

## 6. Installer application — deployment orchestrator

The Euryphos installer is a **deployment orchestrator**, not a wizard that assumes every component runs on the machine where Setup is launched. One installer application must let an administrator describe the desired deployment, assign component roles to one or more target nodes, validate the complete topology, and install/configure the selected components in dependency order.

The same installer product and deployment model must cover small and large installations. Do not create separate small-edition and enterprise-edition installers or hardcode one host layout.

### 6.1 Component roles and node assignments

The deployment model must represent named target nodes and assign one or more supported roles to each:

- **Master:** Euryphos API, web console, control plane and server-side workers.
- **SQLite Storage service:** the authoritative owner of the SQLite database file and its local persistent storage. In a compact deployment it may be embedded/co-located with Master. In a distributed deployment it may run as a dedicated service on another node and expose a narrowly scoped, authenticated application-level storage API protected by the approved TLS 1.3 hybrid PQC profile. Masters must not directly open a remote file over a network filesystem.
- **NATS broker:** one or more NATS server nodes, with explicit cluster membership and Agent-facing / Master-facing endpoints.
- **Ingress dispatcher:** optional Layer-4 SNI-aware TCP passthrough component for a single-public-IP deployment where Master HTTPS and Agent WSS both need TCP 443.
- **PKI/identity support:** the approved PKI helper and enrollment/certificate provisioning components, with offline root-key operations remaining under administrator custody and outside ordinary unattended deployment.

The Agent is a separately installed endpoint product. The Server installer configures the reachable Agent broker endpoints and the Agent package/configuration deployment workflow; it must not treat Agents as NATS server nodes.

Every role is assigned explicitly. A node may host multiple roles, and a role may span multiple nodes where that component's clustering/HA behavior has been implemented and qualified.

### 6.2 Supported placement profiles and safety constraints

The installer should offer topology templates but must also allow advanced explicit node/role assignment:

| Profile | Placement | Status / constraint |
|---|---|---|
| All-in-one | Master + local SQLite engine/Storage service + one NATS node on one host | Core small-deployment target. One public IP with both services on TCP 443 requires the optional TLS-passthrough dispatcher; alternatively use separate IPs or an explicit alternate port. |
| Split broker | Master on one host; SQLite Storage may be co-located or on a dedicated storage host; NATS on a separate host | Target deployment shape. Master-to-NATS and Master-to-Storage use independent authenticated TLS/PQC endpoints where remote. |
| Broker cluster | Master on one host; SQLite Storage co-located or on a dedicated storage host; multiple NATS nodes form one logical cluster | Target scalable deployment. Each NATS node has its own persistent storage and node identity; cluster routes and JetStream replication/quorum must be configured and qualified. Do not share a JetStream store directory between nodes. |
| Dedicated networks | Master, SQLite Storage and one or more NATS nodes on separate hosts or role combinations, with dedicated Agent, service, cluster and management NICs/VLANs | Target large-deployment profile. Bind and route each traffic class explicitly and validate ingress and egress paths. |
| Multiple independent broker clusters | One Master deployment connects to more than one logically isolated NATS cluster/pool | Advanced target, only after Server broker selection, subject/account authorization, Agent assignment, failover and cross-cluster isolation are implemented and tested. Do not represent unrelated standalone brokers as one cluster. |
| Multiple active Masters | More than one Master application node serving one shared deployment | Target only after the shared SQLite Storage API supports concurrent Master clients, transaction isolation, idempotency and consistency, and the Master is qualified for multi-instance operation. One authoritative SQLite writer remains the initial model; active-active storage writers are not implied. |

**SQLite storage boundary:** The SQLite database file must be owned and opened by one SQLite Storage service on persistent local storage attached to that service's host. Never place the live database file on NFS/SMB or another shared/network filesystem. To support a separate SQLite host while retaining SQLite, implement a dedicated storage service that exposes a narrowly scoped, versioned application-level API over authenticated TLS 1.3 hybrid-PQC RPC. The Master talks to that API and never opens the remote file directly. The local compact mode may keep the SQLite engine embedded in Master or run the storage service over a local Unix-domain socket; both modes must preserve the same data-access contract.

The current code opens SQLite directly in the Server process; the remote storage-service boundary is therefore **not yet implemented**. The installer must support planning and validating the role placement, but it must refuse to apply a remote SQLite placement until the storage service and Master client adapter have passed their security, transaction, concurrency, backup and failure tests. Do not fake remote support with NFS/SMB, a shared volume, or a generic unauthenticated SQL endpoint. Do not silently replace SQLite with PostgreSQL or another database; an alternative engine is a separate owner-approved decision.

This enables the target distributed layout: Master on node A, SQLite Storage on node B, and one or more NATS nodes on nodes C…N, while retaining a single authoritative SQLite database service. Multiple active Masters are a later capability and require multi-client consistency, idempotency and failure semantics to be proven.

### 6.3 Deployment plan and orchestration workflow

The installer must turn the administrator's selections into a versioned, reviewable deployment manifest and a deterministic per-node action plan.

Required workflow:

1. **Design:** select single-node, split-broker, clustered-broker or advanced topology; add named hosts; assign roles; define public DNS names, bind addresses, advertised endpoints, ports, interfaces/VLANs and firewall paths.
2. **Preflight:** authenticate and verify each target node; check supported OS/version/architecture, privileges, disk and memory, time synchronization, DNS resolution, certificate prerequisites, port conflicts, address overlap, routing, SELinux mode/policy, systemd capabilities, and NATS compatibility. Never infer public DNS names or IP addresses.
3. **Plan preview:** show exactly which packages, services, listeners, firewall rules, certificates, files, permissions, and network paths will be installed or changed on each node. Explain blocked/unsupported combinations before applying anything.
4. **Provision identity:** create or enroll unique node/service identities using the approved PKI workflow. Private keys are generated/protected on their owning node wherever possible; do not copy one node's private key to another or distribute the offline root key through Setup.
5. **Stage:** install checksum/signature/provenance-verified release packages, create protected directories and service accounts, render role-specific configuration, and stage firewall/systemd/SELinux changes without prematurely advertising unready endpoints.
6. **Activate in dependency order:** establish private NATS node links and verify cluster health first; activate broker TLS and identity; activate Master-to-NATS authenticated connection; initialize/verify the SQLite Storage service (local or remote according to the approved profile); activate Master HTTPS and the optional ingress dispatcher; then publish Agent-facing endpoints/configuration.
7. **Verify:** test every intended connection from the correct source network, negotiated TLS version and hybrid group, exact peer identity, mTLS/client authorization, JetStream/cluster health when configured, database integrity/access, service readiness, and Agent bootstrap/reconnect path.
8. **Commit or recover:** record the deployment manifest and per-node results. If activation fails, stop dependent activation, restore the last known-good configuration on affected nodes, and provide a precise recovery report. Do not claim a globally atomic rollback across machines; use staged activation and explicit compensating actions.
9. **Maintain:** support idempotent reruns, upgrades, node replacement, certificate rotation, configuration drift detection, rollback and uninstall. Preserve data and identity material unless an explicit, separately approved destructive operation is selected.

Remote node management must use an authenticated, encrypted, auditable channel with strict host identity verification, least-privilege credentials and scoped operations. Do not embed long-lived administrator passwords or private signing keys in the deployment manifest. The concrete remote execution mechanism must be selected and security-reviewed as part of installer implementation.

### 6.4 Multi-NATS rules

The deployment manifest must distinguish:

- Multiple NATS **nodes in the same cluster**, which share one logical broker service and use explicit authenticated node-to-node routes.
- Multiple **independent NATS clusters/pools**, which are separate trust and routing domains and require explicit Master/Agent-to-cluster assignment.
- Multiple standalone NATS servers that are not clustered, which must not be shown as one highly available broker service.

For a cluster, Setup must validate unique node identities, route reachability, per-node certificates, private cluster listeners, persistent storage isolation, failure-domain placement, advertised Agent endpoints, and the selected JetStream replication/quorum policy. Never expose cluster routes, monitoring, or administration listeners on the Agent-facing endpoint. Do not claim HA until node-loss, rolling restart, quorum, reconnect-storm and durable-message recovery tests pass.

For multiple independent clusters, Setup must reject ambiguous device/broker assignment and accidental cross-cluster trust. Cross-cluster failover must be explicit and security-tested; a broker URL list is not sufficient proof of safe failover.

### 6.5 Implementation boundary and staged delivery

The installer architecture is approved as a product requirement; this does not mean every topology is already implemented or qualified.

Implement in this order:

1. Versioned topology manifest, role assignment model, deterministic plan preview, preflight and conflict validation.
2. Single-node all-in-one deployment, including optional TLS-passthrough ingress for one-IP TCP 443.
3. Split deployment: Master and SQLite Storage may share a host or use a dedicated remote Storage node; standalone NATS runs on another node with authenticated hybrid TLS on each network leg.
4. Multi-node NATS cluster installation, route identity, JetStream storage/replication and failure testing.
5. Multi-NIC/VLAN binding, egress route selection, firewall isolation and path-failure qualification.
6. Multiple independent NATS clusters only after Server/Agent broker-selection and isolation support is implemented.
7. Multiple active Master nodes only after the remote SQLite Storage API supports multi-client transactions, idempotency and consistency, and the Master is proven safe for multiple instances. The initial embedded/local SQLite mode remains single-Master.

The installer must hide or clearly mark unsupported combinations rather than generating a configuration that appears deployable but cannot operate safely. A topology may be represented in the planning model before its execution adapter is available, but Setup must label it **not yet supported** and refuse to apply it.

## 7. PQC, mTLS, and MITM invariants

The network layout must not change the security requirements:

- Agent WSS, Master-to-NATS, and NATS cluster TLS links must use the approved TLS 1.3 hybrid post-quantum profile wherever those links are in scope. Gate 1's negotiated-state enforcement remains mandatory; topology changes must not bypass it.
- Continue exact service identity validation (DNS SAN plus the provisioned SPIFFE identity where currently required), dedicated Euryphos trust policy, certificate validity/revocation checks, and Agent device-certificate mTLS.
- No classical-only fallback, opportunistic downgrade, automatic trust of arbitrary operating-system roots, or implicit trust because a connection is on loopback/private networks.
- TLS-passthrough routing must forward the original handshake and encrypted stream unchanged. It must not terminate/re-encrypt TLS, replace certificates, or weaken client-certificate authentication.
- A corporate TLS-inspection appliance is a separate, explicitly authorized trust exception. It remains disabled by default and is not enabled by this topology design. PQC does not protect plaintext from a trusted TLS terminator.
- No NKEY/JWT, XKey, device certificate, trust-anchor, CA hierarchy, or stored-key migration is part of this topology change.

## 8. Implementation sequence

1. **Configuration model and validator:** introduce role-specific endpoint configuration, explicit bind/advertised identity separation, collision detection, safe rendering, and rollback.
2. **Single-IP proof:** on disposable Debian 13, demonstrate TCP 443 SNI-based TLS passthrough to Master and NATS; verify each end-to-end certificate, identity, Agent mTLS, TLS 1.3 hybrid negotiation, rejection of wrong-host/wrong-certificate routing, and reconnect behavior. Verify no TLS termination at the dispatcher.
3. **One-NIC/multiple-IP proof:** demonstrate direct Master-IP:443 and NATS-IP:443 listeners without a dispatcher.
4. **Multi-NIC proof:** bind traffic classes to designated addresses/interfaces; test source routing, firewall isolation, interface loss, failover, and asymmetric-routing behavior.
5. **Cluster proof:** qualify NATS node links, node identity, private routing, Agent endpoint discovery, rolling restart, reconnect storm, durable messaging, and recovery.
6. **Platform hardening:** verify least-privilege systemd capabilities, SELinux enforcing policy, firewall state, restart/reboot persistence, and rollback on the supported Debian 13 deployment target.

Do not implement every large-scale feature in the first topology increment. Build the endpoint model so it does not need redesign, then qualify each scale profile in dependency order.

## 9. Gate 0 acceptance evidence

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

## 10. Explicit non-goals

- No TLS-terminating reverse proxy for default Agent or Master transport.
- No generic TLS inspection or automatic acceptance of enterprise interception roots.
- No mandatory second NIC, second IP, or fixed 8443 requirement.
- No public exposure of NATS cluster, route, administration, or monitoring listeners.
- No cryptographic downgrade or change to the approved PQC profile.
- No production identity/key migration or live deployment as part of the documentation decision.
