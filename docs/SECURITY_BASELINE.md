# Euryphos Security and Cryptographic Baseline

**Status:** Required product security target; implementation and independent qualification are incomplete.  
**Applies to:** Euryphos Server, Master, NATS, Agent, Setup, Console, installers, update pipeline and release artifacts.  
**Baseline date:** 2026-12-05

## 1. Security objective and assurance boundary

Euryphos is to be engineered as a high-assurance enterprise systems-management product suitable for evaluation by defense contractors and other sensitive enterprise operators. Post-quantum cryptography (PQC) is a product requirement, not an optional add-on.

The design target is **CMMC 2.0 Level 2 control coverage, with Level 3-relevant safeguards designed in where practical, and a CNSA 2.0-aligned cryptographic profile for customers whose contracts or system categorization require it**. This is a product engineering target, not a statement that Euryphos is CMMC-certified, FIPS-validated, approved for classified use, or authorized to process CUI. A customer's contract, system boundary, assessment scope and applicable DoD direction determine the actual obligation. CMMC Level 2 is based on NIST SP 800-171 Rev. 2 in the current 32 CFR Part 170 rule; Level 3 adds selected NIST SP 800-172 requirements. The CMMC rule specifically requires FIPS-validated encryption to protect CUI.

CNSA 2.0 is NSA's approved quantum-resistant suite for National Security Systems; it is not automatically the contractual requirement for every defense contractor. Euryphos nevertheless targets its algorithm strength where the protocol and validated implementation ecosystem permit it. Do not claim CNSA 2.0 conformance from a hybrid key exchange alone.

## 2. Governing standards and source references

- NSA, [CNSA Suite 2.0 and Quantum Computing FAQ](https://www.nsa.gov/Portals/75/documents/CNSA%20Suite%20documents%2009-2026/CSI_CNSA_2.0_FAQ_.pdf): AES-256, ML-KEM-1024, ML-DSA-87 and SHA-384/ SHA-512 for general-purpose use; LMS/XMSS for specified firmware/software signing use cases.
- NSA, [Immediate PQC transition advisory, 2 December 2026](https://www.nsa.gov/Press-Room/Press-Releases-Statements/Press-Release-View/Article/4662430/nsa-advises-immediate-transition-to-post-quantum-cryptography-to-protect-nation/): inventory quantum-vulnerable dependencies, prioritize firmware signatures and roots of trust, implement cryptographic agility, and plan modernization now.
- NIST, [FIPS 203 — ML-KEM](https://csrc.nist.gov/pubs/fips/203/final), [FIPS 204 — ML-DSA](https://csrc.nist.gov/pubs/fips/204/final), and [FIPS 205 — SLH-DSA](https://csrc.nist.gov/pubs/fips/205/final).
- NIST, [IR 8547 — Transition to Post-Quantum Cryptography Standards](https://csrc.nist.gov/pubs/ir/8547/final): prioritizes quantum-resistant key establishment, particularly TLS/IKE, and describes hybrid ML-KEM key exchange during transition.
- NIST, [SP 800-171 Rev. 3](https://csrc.nist.gov/pubs/sp/800/171/r3/final) and [FIPS 140-3](https://csrc.nist.gov/pubs/fips/140-3/final).
- DoD, [32 CFR Part 170 / CMMC Program](https://www.govinfo.gov/content/pkg/CFR-2025-title32-vol1/xhtml/CFR-2025-title32-vol1-part170.html) and [CMMC Model Overview](https://dodcio.defense.gov/Portals/0/Documents/CMMC/ModelOverviewv2.pdf).
- NIST, [CMVP validated-module database](https://csrc.nist.gov/projects/cryptographic-module-validation-program/validated-modules).
- NIST, [November 2026 SP 800-52 Rev. 2 revision notice](https://www.nist.gov/news-events/news/2026/11/nist-revise-sp-800-52-rev-2-guidelines-selection-configuration-and-use): planned TLS guidance prioritizes TLS 1.3, PQ algorithms, AEAD and at least 128-bit security. The revised publication is not yet final.

## 3. Required cryptographic profile

### 3.1 Transport

- TLS 1.3 is the required default and target for all Euryphos-controlled network paths: browser/API/Setup HTTPS, Agent NATS-over-WSS, Master-to-NATS, and private NATS cluster/gateway/leaf links.
- TLS 1.0 and 1.1 are prohibited. TLS 1.2 is not an ordinary fallback. If a customer contract or required integration forces TLS 1.2, it must be a separately named, disabled-by-default compatibility profile with an explicit exception, restricted strong AEAD suites, an expiry date and audit visibility. It is not PQC-protected.
- The required TLS 1.3 key-establishment target is the **hybrid P-384 + ML-KEM-1024 group** (Go name `tls.SecP384r1MLKEM1024`) where both peers support it. The pure ML-KEM-1024 group may be evaluated where interoperable and approved. Do not silently fall back to ML-KEM-768 or classical-only key exchange in the CNSA-aligned profile.
- **Browser interoperability profile:** the browser HTTPS listener currently uses TLS 1.3 with `X25519MLKEM768` only, with no classical fallback, because this is the broadly interoperable browser hybrid group. This remains post-quantum hybrid key establishment but is **not the CNSA 2.0-aligned profile**. Customers whose contract/system category requires CNSA 2.0 must use a P-384 + ML-KEM-1024-only profile and compatible clients; do not silently treat the browser compatibility profile as CNSA-aligned. Controlled Agent mTLS and Master-to-NATS links use P-384 + ML-KEM-1024 only.
- Required symmetric protection is AES-256-GCM; SHA-384 or SHA-512 is used for the associated hash/KDF/signature profile. TLS negotiation must be tested to prove the actual cipher suite and key-exchange group. Go's TLS 1.3 `CipherSuites` setting does not control TLS 1.3 cipher suites; do not claim AES-256-GCM enforcement based only on setting that field. If the selected TLS implementation cannot enforce the required suite, select a provider/stack that can or report the profile as unavailable.
- Use forward-secret ephemeral key establishment. Disable TLS 0-RTT/early data for authenticated management operations, enrollment, commands, policy changes and any request with side effects.
- Disable weak/obsolete algorithms and parameters: RSA key exchange, static DH/ECDH, SHA-1 signatures, DSA, 3DES, RC4, unauthenticated encryption modes and weak DH groups. No plaintext fallback.

### 3.2 Certificate and peer identity verification

- Keep `InsecureSkipVerify=false`. Standard PKIX chain building, certificate validity, constraints, purpose/EKU and revocation policy are mandatory.
- **Broker server identity uses two independent checks:** normal DNS hostname/SAN verification against the configured broker endpoint (and SNI name), plus exact match of the provisioned SPIFFE URI SAN. Both must pass. A DNS name used for SNI is not merely a routing hint; it is also verified as the intended server identity.
- Agent mTLS uses the unique Server-issued device certificate, exact device UUID/SPIFFE identity and narrow per-device NATS subject permissions. Broker certificates use a dedicated NATS server-authentication profile and trust chain. Do not share browser, broker, device-client and code-signing private keys.
- External load balancers may route new connections using SNI only with TLS passthrough. They must not terminate and re-originate Agent TLS or replace the authenticated Agent identity.
- Certificate rotation, revocation, compromised-key response, offline trust updates and CA recovery are security-critical product functions. Missing, expired, untrusted, wrong-purpose or revoked credentials fail closed.

**Supersession:** This dual-verification rule replaces the earlier DEC-085 no-DNS-hostname/SAN-matching constraint. The previous rule created a Go TLS API conflict and was not required for stronger security. Normal hostname verification plus exact SPIFFE URI verification is the selected fail-closed model; it avoids custom verification bypasses and preserves SNI routing. The former request for a custom verifier with a blank ServerName is obsolete.

### 3.3 Post-quantum signatures and software trust

- Use **ML-DSA-87** for Euryphos release manifests, signed update metadata, policy/instruction packages, scripts and other artifacts whose authenticity controls privileged execution. Verify signatures before installation, activation or execution; bind signatures to canonical manifests, version, target, digest and expiry/rollback metadata.
- Keep content hashes and signatures separate: a digest detects changes; the signature identifies the trusted signer and authorizes the exact content.
- Migrate TLS certificate and PKI signatures to ML-DSA-87 as interoperable X.509, CA, TLS and customer PKI ecosystems support the required profile. During the transition, classical certificate signatures may remain only in the documented hybrid-transition profile; the connection must still use PQ hybrid key establishment. Do not describe classical certificate authentication as post-quantum.
- Evaluate LMS/XMSS for firmware/software signing only where the stateful-signature lifecycle can be safely managed. Do not use stateful signatures without durable monotonic state, backup/recovery design and anti-rollback controls.
- Signing keys must be protected separately from transport keys, preferably by HSM or customer KMS in production deployments. Root signing keys remain offline or under equivalent strong custody.

### 3.4 Cryptographic modules and FIPS profile

- A CMMC/FIPS deployment must use a **CMVP-validated cryptographic module** in the exact validated version and operating environment, with the module's security policy and certificate number recorded in the release evidence. Algorithm validation alone, a vendor statement, or a generic “FIPS mode” switch is not sufficient.
- The product must provide a provider boundary so validated cryptographic modules can be selected without changing Euryphos protocol contracts. Build and qualify a FIPS profile separately from the general PQC profile.
- A PQC algorithm being a NIST FIPS standard does not mean a particular library/module's implementation is CMVP-validated. In particular, verify that the exact validated module certificate covers the ML-KEM and ML-DSA operations and the deployed operating environment before claiming that the combined PQC/TLS implementation is FIPS validated.
- If the required validated module does not yet cover a required PQC operation, report the exact limitation and do not claim FIPS-compliant PQC. Do not silently mix unvalidated cryptographic providers inside a profile advertised as fully validated.
- Go 1.27 provides native ML-KEM-1024 hybrid TLS groups and ML-DSA TLS/signature support, but this is not by itself proof that a built Euryphos binary is using a CMVP-validated module for every required operation. The exact Go Cryptographic Module version, certificate scope, algorithms and operating environment must be verified against CMVP evidence.

## 4. Key management and data at rest

- Use AES-256-GCM or another approved authenticated-encryption mode for protected data at rest; use SHA-384/512 and approved KDFs. Encrypt database backups, secrets, signing material, enrollment material, NATS durable data and sensitive Agent journals.
- SQLite remains the authoritative database, but a plain SQLite file is not encryption. Production deployments must use encrypted persistent volumes and/or a qualified SQLite encryption provider, with separately protected keys and tested backup/restore. Do not put encryption keys beside the database they protect.
- Support customer-managed keys/HSM/KMS integration for production and defense-contractor deployments. Define key generation, access control, rotation, escrow/recovery, destruction, audit and separation of duties.
- Root and issuing CA keys, policy-signing keys, update-signing keys, NATS server keys and per-device keys have distinct purposes and access boundaries. Agent private keys are generated and retained locally; shared bootstrap credentials are enrollment-only and never normal identity.
- Cryptographic agility is mandatory: algorithm identifiers, protocol versions, certificate profiles, trust anchors, key rotation and migration must be updatable without redesigning the product. Unknown algorithms and downgrade attempts fail closed.

## 5. Security controls beyond TLS

TLS/PQC does not substitute for application security. The product design and evidence must cover at least:

- MFA for administrators, role-based access control, least privilege, separation of duties and per-device authorization.
- Secure enrollment, identity proof, credential rotation/revocation and recovery.
- Tamper-evident audit records for authentication, authorization, configuration changes, policy/instruction creation and deployment, privileged actions, certificate lifecycle and security failures.
- Secure defaults, hardened services, protected secrets, OS permissions, sandboxing/least-privilege execution where feasible, and explicit user-context controls.
- Signed releases and updates, verified build provenance, reproducible/reviewable release process, dependency vulnerability management and FOSS license review.
- Backup/restore, incident response, key compromise procedures, security monitoring, vulnerability disclosure and supported-version patch policy.
- Data minimization, retention controls, tenant isolation, and explicit privacy controls for endpoint collection.

A control mapping and evidence plan must connect product features, deployment guidance and test artifacts to CMMC Level 2 / NIST SP 800-171 requirements, with Level 3 / NIST SP 800-172 additions identified separately. Do not label the product “CMMC compliant” or “DoD approved” without an applicable independent assessment and authorization.

## 6. Implementation gates

1. Upgrade Server, Agent and NATS build toolchains to a currently supported Go release with ML-KEM-1024 hybrid TLS support and ML-DSA-87 support; pin exact patch versions and security-update cadence.
2. Implement TLS 1.3-only defaults and explicitly configure/test the hybrid P-384 + ML-KEM-1024 group on every Go TLS client and server path.
3. Replace the former no-DNS broker verifier prototype with standard hostname verification plus exact SPIFFE URI verification. Keep `InsecureSkipVerify=false`; add real NATS WSS/mTLS integration tests.
4. Prove AES-256-GCM TLS 1.3 negotiation and the required SHA-384 profile. If the chosen TLS stack cannot enforce it, resolve the provider/stack gap before claiming CNSA-aligned transport.
5. Implement ML-DSA-87 signed policy, instruction, update and release manifests; test signature failure, signer rotation, revocation, replay and rollback.
6. Select and qualify the CMVP-validated cryptographic provider for the FIPS deployment profile, including explicit evidence for PQC algorithms and target operating systems.
7. Complete the PKI lifecycle: separate CAs/profiles, HSM/KMS custody options, short-lived/rotatable certificates, revocation distribution, proof of possession and compromised-key recovery.
8. Add cryptographic inventory/CBOM coverage for all binaries, TLS paths, certificates, firmware/update signing, dependencies and external services. Track classical-only components and their retirement gates.
9. Add performance and interoperability qualification for large Agent fleets, NATS clusters, proxies and load balancers. PQC handshakes increase handshake bytes and CPU; capacity must be measured, not assumed.

**Release gate:** no production release may advertise “post-quantum secure,” “CNSA 2.0 aligned,” “FIPS validated,” “CMMC compliant,” or “DoD approved” unless the exact scope, cryptographic profile, provider certificates, operating environments, tests and independent evidence substantiate that specific claim.


## 7. CMVP provider evidence review — 2026-12-05

This is an evidence checkpoint, not a final provider selection.

### Go Cryptographic Module v1.26.0 — primary integration candidate

- NIST CMVP certificate **#5581** is active, FIPS 140-3, overall Security Level 1, with sunset 2031-11-12. Its approved algorithm list includes AES-GCM, SHA2-384/512, TLS 1.3 KDF, ML-KEM key generation/encapsulation/decapsulation and ML-DSA key generation/signature generation/verification.
- The Go team documents Go Cryptographic Module v1.26.0 as the frozen module version associated with that validation. Go's FIPS documentation says the v1.26.0 snapshot is available with Go 1.27.5 and later; it is not the module snapshot currently shipped by the pinned Go 1.27.4 toolchain.
- Go 1.27.5 is scheduled for the 2026-12-08 security release. Keep Go 1.27.4 only as the currently available development toolchain; update both repositories to the patched release after it is published, then qualify the `GOFIPS140=certified` build and verify the embedded module version using build metadata. Do not pin or depend on an unreleased toolchain.
- The CMVP certificate caveat excludes assurance of minimum strength for externally loaded SSPs and SSPs established with externally loaded SSPs. The security policy states that the module supplies ML-KEM primitives but does not itself establish SSPs using an approved KEM; the calling application must compose the protocol/key-establishment process correctly. It also states that TLS protocol implementation itself is not validated by the cryptographic module. Therefore, Go module validation alone does not certify Euryphos TLS, hybrid composition, certificates, or the application.
- The certificate lists Debian GNU/Linux 13 (Trixie), generic ARM64/AMD64, as a **vendor-affirmed** operational environment, not as a lab-tested environment in its tested-OE table. The Proxmox CT host/hypervisor combination is not listed as a tested configuration. This is stronger than an unlisted platform but is not independent lab testing of the exact deployment. Record the vendor-affirmed status accurately and qualify the actual Debian 13 CT/Proxmox configuration before making a deployment-specific FIPS claim.

### OpenSSL FIPS Provider 3.5.9 — secondary candidate

- NIST CMVP certificate **#5586** is active, FIPS 140-3, overall Security Level 1, with sunset 2031-11-12. Its approved algorithms include AES-GCM, SHA2-384/512, ML-KEM and ML-DSA.
- Its security policy lists the SecP384r1MLKEM1024 hybrid combination as a supported component for TLS 1.3 use, but explicitly says the module does not establish SSPs using the approved hybrid KEM and does not contain the full TLS implementation. The calling application must implement the composition and protocol correctly.
- The module uses a C API and its tested operating environments and deployment integration must be qualified independently. Do not introduce a cgo dependency or provider switch until a complete build, operational, security and FOSS review demonstrates that it is preferable to the Go-native profile.

### Selection rule

Proceed first with a Go-native FIPS profile based on the certified Go Cryptographic Module v1.26.0 when Go 1.27.5 is released, subject to exact security-policy, operating-environment and hybrid key-establishment qualification. Keep OpenSSL FIPS Provider as a researched alternative, not a committed dependency. The general PQC profile and the FIPS-validated profile remain separate build/release profiles until all required algorithms, provider boundaries, TLS negotiation, operating environments and independent evidence are proven. No FIPS claim is permitted from the certificate number alone.


## 8. Implementation status — 2026-12-05

PR #70 is merged. The Server's Master-to-NATS mTLS transport now requires TLS 1.3 and offers only the P-384 + ML-KEM-1024 hybrid group (`tls.SecP384r1MLKEM1024`). The pinned real-NATS integration test verifies the actual negotiated TLS version/group, mTLS identity and subject authorization. Standard PKIX/DNS verification and exact SPIFFE identity allowlisting remain enabled; `InsecureSkipVerify=false` is preserved. Full Server CI, including FOSS SBOM/license/vulnerability checks and cross-builds, passed.

This is a single transport slice, not completion of the baseline. Browser/API/Setup, Agent API, Agent WSS/NATS, NATS listener and cluster/gateway TLS, certificate/PKI migration, ML-DSA integration, AES-256-GCM/SHA-384 TLS 1.3 suite enforcement, FIPS profile qualification and fleet-scale performance remain open. Go's standard TLS API does not permit TLS 1.3 cipher-suite selection through `tls.Config.CipherSuites`; do not claim AES-256-GCM enforcement until a compatible stack/provider is selected and tested.

Server ML-DSA-87 signing primitive PR #73 is merged and CI-verified; Agent verification/parser PR #19 remains draft. Neither is connected to live release/policy/instruction flows. The FIPS module/provider selection and operational-environment qualification remain subject to section 7.
