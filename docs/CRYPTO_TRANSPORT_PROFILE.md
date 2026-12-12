# Euryphos — Cryptographic Transport Profile and Exception Register

**Profile:** EPH-CRYPTO-1.0-draft  
**Status:** Engineering baseline for Gate 0 review; not a production approval  
**Owner:** Euryphos project owner  
**Last reviewed:** 2026-12-12  
**Applies to:** Server, Agent, Setup, PKI and managed NATS components

This document makes the current cryptographic boundaries explicit. It separates required behavior, observed implementation, and unresolved decisions. It does not authorize changing existing keys, certificate hierarchies, NATS identities, or deployed trust material.

## 1. Security invariants

1. TLS 1.3 is mandatory on every network TLS endpoint. TLS 1.2 and plaintext fallback are not accepted.
2. Required hybrid key establishment is fail-closed. A peer that cannot negotiate the endpoint's approved hybrid group is rejected; there is no automatic classical-only retry.
3. Certificate and peer identity validation is independent of key-exchange strength. A hybrid handshake does not excuse an untrusted CA, wrong DNS/SPIFFE identity, revoked certificate, or unauthorized device.
4. The endpoint must validate the expected TLS version, negotiated group, cipher suite, certificate chain, peer identity and applicable CRL before treating a connection as ready.
5. Negotiated-profile diagnostics may report TLS version, group, cipher-suite identifier, peer identity and connection outcome. They must never log private keys, credentials, tokens, bootstrap secrets, raw certificate private material or session secrets.
6. No production key hierarchy or persistent identity format is migrated until interoperability, recovery and rollback are tested.
7. Every classical cryptographic use must be either a documented compatibility exception with a bounded retirement gate or removed. An exception is not a PQC approval.

## 2. Endpoint profile

The groups below are the current engineering targets recorded in the source inventory. Final approval requires confirmation against the exact Go toolchain, crypto implementation, NATS binary and deployment profile.

| Endpoint / leg | Required TLS | Hybrid key-exchange target | Authentication / identity |
|---|---|---|---|
| Agent → NATS WSS, public TCP 443 | TLS 1.3 only | `SecP384r1MLKEM1024` | Broker DNS/SPIFFE identity and dedicated Agent trust; device mTLS after enrollment; bootstrap is narrowly scoped |
| Master → local NATS TCP | TLS 1.3 only | `SecP384r1MLKEM1024` | Purpose-bound Master client identity, broker identity and current CRL |
| NATS auth responder → NATS | TLS 1.3 only | `SecP384r1MLKEM1024` | Separate purpose-bound responder identity, protected XKey and current CRL checks |
| Browser/admin/Setup HTTPS | TLS 1.3 only | `X25519MLKEM768` | Server certificate and normal browser/admin authentication |
| Future NATS cluster / leaf-node / gateway legs | TLS 1.3 only | `SecP384r1MLKEM1024` unless a reviewed topology profile explicitly supersedes it | Mutual broker identity, per-node authorization and revocation |
| Local loopback Setup UI | TLS 1.3 only | Must be assessed against the selected Go TLS implementation; current ephemeral certificate is classical | Loopback-only, short-lived, explicit fingerprint trust; not a fleet data-plane endpoint |

**Topology constraint:** Agent WSS terminates directly in NATS. In the current all-in-one design, Master HTTPS and Agent WSS may both use TCP 443 only on distinct explicit local IP addresses. No wildcard overlap, same-IP port collision, or TLS-terminating proxy is implied. The current implementation supports one dedicated ingress IP per NATS process; multiple physical NICs, multiple independent NATS systems and topology-driven placement remain separate unfinished work (#171).

## 3. Observed implementation versus required proof

- Source and merged code configure TLS 1.3 and the target hybrid groups described above.
- The merged direct-listener change places NATS WSS on a dedicated ingress IPv4/TCP 443 and keeps native Master-to-NATS TCP loopback-only.
- A live pinned-broker test has recorded `SecP384r1MLKEM1024` and rejected a classical-only TLS 1.3 peer on an ephemeral non-loopback listener.
- The current test is not proof of the deployed public TCP 443 path, privileged bind capability, enforcing SELinux behavior, public DNS/routing/firewall reachability, or a disposable Debian 13 systemd installation.
- The latest default-branch Go and pinned-NATS checks passed on Server main `5a5de40b3b8ee344a0581483847f3266820e58fe` (runs 48974851452 and 48974851449) and Agent main `ea1b67aaca37e1b55a2ade18d8fbf56215575242` (Go runs 48975062837 and 48974855895). These are CI results, not host qualification.
- Draft Server PR #185 and Agent PR #81 add negotiated TLS-state verification and diagnostics to Master/Agent NATS sessions. They are not merged and must remain gated on Gate 0 approval and paired integration evidence. Do not describe their behavior as active on main.

## 4. Classical-crypto exception register

The entries below are known from the current source/handoff inventory. They are tracked as explicit gaps, not endorsed as the final cryptographic design. No indefinite exception is approved.

| ID | Current use | Current algorithm / format | Required disposition | Gate / status |
|---|---|---|---|---|
| CEX-01 | Device key generation, CSR and device certificate signatures | ECDSA P-256; X.509 / PKCS#8 | Design PQ-capable device identity and protected key storage; migrate with interoperability and recovery proof | Gate 2; open |
| CEX-02 | Issuing PKI and signed CRL | ECDSA-based signatures | Evaluate ML-DSA certificate/CRL issuance, verification, rotation and rollback | Gate 2; open |
| CEX-03 | Certificate rotation proof-of-possession | Detached ECDSA P-256 proof | Replace or formally justify within the approved PQ identity/signature design | Gate 2; open |
| CEX-04 | NATS NKEY/JWT identity and signing ecosystem | Ed25519-based NKEY/JWT | Resolve compatibility using a supported ecosystem design; do not invent a proprietary format | Gate 2; open |
| CEX-05 | Local ephemeral Setup UI certificate | ECDSA P-256 self-signed certificate | Decide whether local-only, short-lived bootstrap use is an acceptable bounded exception or should use a supported hybrid/PQ-capable certificate approach | Gate 0 profile decision; open |
| CEX-06 | Browser/admin HTTPS key exchange | X25519 + ML-KEM hybrid group is the configured target; certificate signature algorithm must be inventoried separately | Record the actual certificate signature algorithm and decide its Gate 2 migration | Gate 0 inventory / Gate 2; open |
| CEX-07 | Any remaining Agent HTTPS/device-mTLS compatibility paths | TLS/client-auth configuration exists during #173 retirement; no Agent HTTPS fallback is approved | Remove obsolete Agent API configuration/client and Server device-mTLS listener/routes after dependency audit | #173; release blocker |
| CEX-08 | Release, package, update and recovery artifact signing | Complete signer/verifier inventory not yet evidenced in the handoff | Inventory each producer, verifier, key location, algorithm, trust root, rotation/revocation and recovery path; classify every classical signer | Gate 0 inventory; open |
| CEX-09 | Additional Go/library, OS, database or operational crypto | Full transitive and runtime inventory not yet evidenced | Inventory actual algorithms and providers, not merely imports; classify TLS, signatures, hashes, KDFs, AEAD, random generation and key storage separately | Gate 0 inventory; open |

**Exception governance required before Gate 0 closes:** each retained exception needs an owner, exact scope, rationale, compensating controls, affected artifacts/platforms, replacement plan, acceptance test, and a retirement trigger/date. The owner has not yet approved exception expiry dates or an indefinite exception. Do not fabricate either.

## 5. Gate 0 closure checklist

- [ ] Owner reviews and approves this endpoint profile, including browser HTTPS and local Setup treatment.
- [ ] Complete source, dependency and runtime crypto inventory across Server and Agent, including release/update/recovery signing and certificate signature algorithms.
- [ ] Every classical use is entered in the exception register with a disposition; unresolved items remain blockers.
- [ ] Confirm the exact TLS implementation/toolchain and pinned NATS binary negotiate the required groups on each deployed leg.
- [ ] Confirm trusted CA, DNS/SPIFFE identity, device identity binding, CRL behavior and MITM/inspection rejection for every endpoint.
- [ ] Demonstrate downgrade rejection against the real pinned broker and public WSS listener; no classical retry or alternate Agent HTTPS path.
- [ ] Qualify the direct public TCP 443 listener, certificate SANs, systemd low-port capability, enforcing SELinux, DNS, firewall/routing and external Agent reachability on a disposable Debian 13 systemd host.
- [ ] Record sanitized evidence, exact host/software versions, commands, outcomes and failures in issue #183 and the regression inventory.
- [ ] Keep multi-NIC/multi-broker and arbitrary component placement claims explicitly unsupported until #171 is implemented and qualified.

## 6. Gate 1 entry criteria

Gate 1 implementation and qualification may proceed only after Gate 0 decisions are approved. It must verify negotiated TLS state on initial connect and every reconnect for Agent↔NATS and Master↔NATS, reject wrong TLS version/group/cipher/peer identity, exercise the real pinned broker, and cover broker restart, certificate rotation, renewal, CRL replacement, replay/downgrade negatives and performance. Server and Agent changes must be paired. Windows handshake experiments do not establish Windows device mTLS support; that remains dependent on the Gate 2 PQ identity and native key-storage design.

## 7. References

- Server issue [#183 — Mandatory PQC foundation](https://github.com/gitarman94/Euryphos/issues/183)
- Server issue [#171 — Multi-node / multi-NATS topology](https://github.com/gitarman94/Euryphos/issues/171)
- Server issue [#173 — Retire Agent HTTPS compatibility](https://github.com/gitarman94/Euryphos/issues/173)
- [RFC 10024 — Hybrid ML-KEM key agreement for TLS 1.3](https://www.rfc-editor.org/rfc/rfc10024.html)
