# Euryphos — Cryptographic Transport Profile and Gate 0 Inventory

**Profile:** EPH-CRYPTO-1.0-draft  
**Status:** Engineering baseline reflecting the owner-confirmed 2026-12-12 transport requirements; Gate 0 remains open pending complete source/runtime reconciliation, remaining cryptographic dispositions and real-host qualification  
**Owner:** Euryphos project owner  
**Inventory date:** 2026-12-12  
**Repositories:** `gitarman94/Euryphos`, `gitarman94/Euryphos-Agent`

This is the canonical source inventory for Gate 0. It distinguishes source-observed algorithms from policy decisions and deployment evidence. It does not authorize migration of existing CA material, device identities, NATS NKEY/JWT identities, XKeys, or persisted key formats.

## 1. Required security invariants

1. Every Euryphos network TLS connection must negotiate TLS 1.3 and the endpoint's approved standardized hybrid PQC key-establishment group. This includes Agent↔NATS, Server↔NATS, Server↔Server, and any NATS cluster, route, leaf-node or gateway link. LAN, VPC and other private-network placement do not create exceptions.
2. Classical-only TLS, plaintext fallback, automatic retry with classical groups and downgrade are forbidden. If the required hybrid group cannot be negotiated, the connection fails closed.
3. Each endpoint must allow only its approved hybrid key-establishment group. The endpoint table below records the current approved groups and known future links. A new TLS leg cannot be enabled until its endpoint profile is assigned and enforced.
4. Certificate validation independently enforces trust anchors, chain and purpose, DNS/IP/SPIFFE identity, validity, device binding, and applicable CRL/revocation policy. Hybrid key establishment does not make ECDSA, Ed25519 or Curve25519 identity/signature systems post-quantum.
5. SSH is separate from Agent transport and restricted to installer/deployment-controlled server infrastructure installation, configuration, updates, maintenance and recovery. Agents never use SSH and must never receive SSH credentials or trust material.
6. Setup SSH must require the standardized hybrid ML-KEM-768 + X25519 key exchange (`mlkem768x25519-sha256`) and the interoperable ML-DSA-44 + Ed25519 composite signature (`ssh-mldsa44-ed25519`). The Setup client must configure that KEX and host-signature algorithm as its only allowed choices, verify both negotiated values after handshake, and fail closed without classical fallback. Public-key user authentication must use the same composite signature; classical-only keys from workstation files or SSH agents are rejected. Password authentication may be used only inside the already-established hybrid-encrypted session with the composite host signature verified. Private-network location is not an exception.
7. Record negotiated TLS/SSH algorithm identifiers and authenticated peer identity without logging private keys, seeds, credentials, bootstrap tokens, session secrets or raw private material.
8. No live identity hierarchy, key format or persisted cryptographic state is migrated during Gate 0.
9. Every non-PQ identity/signature dependency must have an explicit owner disposition, bounded scope, compensating controls, migration plan, acceptance test and retirement trigger. SSH is not a classical exception: its Setup path requires hybrid KEX and composite ML-DSA/Ed25519 host and public-key user signatures. TLS/X.509, NKEY/JWT, XKey and other identity/signature dependencies remain separate workstreams.


## 2. Endpoint transport profile

| Endpoint | Source location | Required TLS | Gate 0 target group | Observed source behavior |
|---|---|---|---|---|
| Agent → NATS WSS (dedicated ingress) | Agent `cmd/euryphos-agent/nats_transport.go` | TLS 1.3 only | `SecP384r1MLKEM1024` | TLS min/max 1.3; only target group configured; dedicated broker CA and explicit broker identity validation |
| Master → NATS | Server `internal/natsclient/client.go` | TLS 1.3 only | `SecP384r1MLKEM1024` | TLS min/max 1.3; only target group configured; configured trust bundle and broker identity checks |
| Server transitional Agent API mTLS | Server `cmd/euryphos-server/tls_runtime_linux.go`; Agent `cmd/euryphos-agent/device_transport.go` | TLS 1.3 only | `SecP384r1MLKEM1024` | TLS 1.3 and target group configured. Compatibility surface is scheduled for retirement under #173, not an approved fallback |
| Agent transitional HTTPS API client | Agent `cmd/euryphos-agent/main.go` | TLS 1.3 only | `X25519MLKEM768` | TLS min/max 1.3 and target group configured. Legacy HTTP client/configuration must be removed under #173 |
| Browser/admin HTTPS | Server `cmd/euryphos-server/tls_runtime.go` | TLS 1.3 only | `X25519MLKEM768` | TLS min/max 1.3 and target group configured |
| Local Setup UI | Server `cmd/euryphos-setup/main.go` | TLS 1.3 only | `X25519MLKEM768` | PR #190 changes Setup from TLS 1.2-minimum to TLS 1.3 min/max and restricts key establishment to X25519MLKEM768; regression assertion updated. CI on the current PR head remains required before merge. |
| NATS auth responder → NATS | Server `cmd/euryphos-server/nats_auth.go` and shared `internal/natsclient/client.go` | TLS 1.3 only | `SecP384r1MLKEM1024` | Uses shared Master NATS TLS client profile; separate responder NKEY/XKey roles remain classical |
| NATS broker-to-broker / leaf / gateway | No generated route found in the current single-node configuration | TLS 1.3 only whenever introduced | `SecP384r1MLKEM1024` under the current NATS transport profile | No cluster, leaf-node or gateway leg is generated today. Any future or deployment-specific route must use the approved hybrid profile; absence from the current single-node config is not a future exception. |

The selected TLS hybrid groups are standardized TLS 1.3 groups (RFC 10024). The SSH KEX is the ML-KEM-768 + X25519 hybrid algorithm implemented by the pinned Go SSH library. These are different protocols and have different algorithm identifiers. This profile does not assert that a particular Go binary, operating system, NATS build, SSH server or cryptographic module is FIPS validated.

**TLS cipher-suite inventory:** the reviewed Go `tls.Config` call sites and generated NATS configuration explicitly pin TLS versions and hybrid curve groups but do not explicitly pin TLS 1.3 cipher suites. Go's TLS implementation therefore selects from its TLS 1.3 defaults for the exact toolchain. The negotiated suite is not yet captured as production evidence; Gate 1 must record it and the selected profile must approve the allowed suite set. The NATS server's generated `tls` and `websocket.tls` blocks similarly set `min_version` and `curve_preferences`, not a `cipher_suites` list.

### Listener topology

Agent WSS terminates in NATS itself. Master HTTPS and Agent WSS may share TCP port 443 only on distinct explicitly configured local IP addresses. Wildcard overlap, same-IP/same-port collisions, TLS-terminating proxies, and SNI multiplexing between separate processes are not part of the selected topology. Current implementation is one dedicated ingress IP per NATS process. Multi-NIC, multi-broker, cluster, and independent NATS-system orchestration remain out of scope until #171 is implemented and qualified.

## 3. Non-TLS remote administration transport

Setup SSH is the only currently inventoried non-TLS network administration channel. It is restricted to installer/deployment-controlled Server infrastructure administration and must never be used by Agents. The Server Setup implementation upgrades to `golang.org/x/crypto/ssh v0.61.0` and Go 1.27.5. It explicitly permits only `mlkem768x25519-sha256` KEX and only `ssh-mldsa44-ed25519` host signatures, verifies both negotiated values from `ssh.AlgorithmsConnMetadata`, and retains sanitized algorithm identifiers. The library's advertised `HostKeys` and `PublicKeyAuths` lists are checked at startup; builds lacking the composite support (including the package's FIPS-module-disabled implementation) fail closed.

For workstation public-key user authentication, file-based keys and SSH-agent signers are filtered to `ssh-mldsa44-ed25519` only. Classical-only RSA, ECDSA and Ed25519 user keys are rejected rather than silently offered. Password authentication remains available because the password is sent inside the authenticated SSH session protected by the required hybrid KEX and composite host signature; it is not represented as a PQ digital signature. OpenSSH 10.6 or newer provides the matching hybrid composite signature algorithm. The Go in-process tests cover composite-signature success and classical KEX/host/user signature rejection. CI now builds the official OpenSSH 10.6p1 portable source release after checking its published SHA-256 digest, generates composite host/user keys with `ssh-keygen`, starts a loopback `sshd` configured with only the required hybrid KEX and composite signature, and runs the Euryphos Setup Go client through a fully authenticated command session. This automated upstream interoperability proof is a required CI check; qualification against the actual supported server installations and deployment target classes remains mandatory.

| Channel | Source | Observed configuration | Security finding / required disposition |
|---|---|---|---|
| Setup workstation → managed server SSH | Server Setup `cmd/euryphos-setup/ssh.go`; Go 1.27.5; `golang.org/x/crypto/ssh v0.61.0` | Hybrid KEX `mlkem768x25519-sha256`; composite host/user signature `ssh-mldsa44-ed25519` | Client allowlists exactly one KEX and one host signature, checks library `SupportedAlgorithms()` for KEX/host/public-key auth support, verifies negotiated KEX and host signature after handshake, filters private-key and SSH-agent signers to the composite public-key algorithm, and records negotiated KEX/host/cipher/MAC values and separates the user-authentication method (`publickey` or `password`) from the public-key signature algorithm; password authentication has no signature algorithm field. The pinned OpenSSH 10.6p1 build is exercised by the `openssh-pqc-interop` GitHub Actions job; actual supported target inventory and installed-server acceptance remain host items. | Server-side installation/configuration/maintenance only; Agents never use SSH or receive SSH credentials. Classical-only KEX, host signatures and public-key user signatures fail closed. Password authentication is allowed only within the verified hybrid-protected SSH session, not as a cryptographic signature exception. Builds where the library does not expose ML-DSA composite support fail closed. |

## 4. Source inventory — asymmetric identity, signatures and key agreement

| ID | Source / component | Observed algorithm or format | Classification and impact | Required disposition |
|---|---|---|---|---|
| ASYM-01 | Server `internal/pki/pki.go`; Agent `cmd/euryphos-agent/device_identity.go` | ECDSA P-256 private keys, PKCS#8, X.509 CSR and certificate signatures | Classical public-key identity/signature; not PQ | Gate 2: evaluate standards-based ML-DSA identity/CSR/certificate lifecycle, platform key custody, enrollment, renewal, revocation and recovery |
| ASYM-02 | Server `internal/pki/pki.go`; CRL workflows under `cmd/euryphos-pki/` | ECDSA P-256 issuer signatures on intermediate/service/device certificates and CRLs | Classical signature; CRL validation depends on current issuer signature | Gate 2: validate interoperable PQ certificate and CRL signing/verification, trust-anchor and rollback design |
| ASYM-03 | Server `cmd/euryphos-server/certificate_identity.go`; PKI validators | Accepts RSA >=3072, ECDSA >=256-bit, and Ed25519 private-key types in validation helpers; current issuance observed as ECDSA P-256 | Parser/validator compatibility is not evidence that those types are issued or deployed | Inventory actual installed certificates and key types on qualified hosts; keep unused parser support distinct from active issuance |
| ASYM-04 | Server `cmd/euryphos-setup/main.go` | Ephemeral ECDSA P-256 self-signed Setup HTTPS leaf; PKCS#8 | Classical signature on short-lived loopback-only bootstrap UI | Owner must decide whether this remains a narrowly scoped exception or is replaced by a supported PQ certificate/signature approach. Hybrid TLS protects key establishment only |
| ASYM-05 | Server `cmd/euryphos-pki/nats_auth_issuer.go`; Server `cmd/euryphos-server/nats_auth.go`; Agent NATS auth ecosystem | NATS NKEY account signing and JWT ecosystem based on Ed25519 | Classical identity/signature dependency outside TLS | Gate 2: determine supported NATS ecosystem migration/compatibility. Do not invent a proprietary NKEY/JWT format |
| ASYM-06 | Server `cmd/euryphos-pki/nats_auth_issuer.go`; `internal/natsconfig/config.go` | NATS Curve25519 XKey for auth-callout request/response encryption | Classical key agreement/encryption identity dependency, distinct from TLS hybrid key establishment | Gate 2: assess NATS-supported replacement or protocol boundary. Record protected seed custody and rotation/recovery |
| ASYM-07 | Server `cmd/euryphos-setup/release_verifier.go`; Server release workflow | GitHub artifact attestations verified through `gh attestation verify`; signer identity is GitHub Actions workflow identity | External supply-chain attestation, not an Euryphos-owned PQ package signature; exact signing crypto is controlled by GitHub/Sigstore service | Record GitHub trust roots, issuer/workflow identity pinning, verification tool version and service dependency. Design independent Agent-enforced update/package signatures separately |
| ASYM-08 | Server and Agent release/update paths | No Euryphos-owned ML-DSA package/update/recovery artifact signing lifecycle found in inspected source | Missing product-owned signature trust and anti-rollback lifecycle | Remains a Gate 0 inventory gap and Gate 2/3 design requirement; do not treat HTTPS, SHA256SUMS, or GitHub provenance as equivalent |

## 5. Source inventory — symmetric crypto, hashes, KDFs and key storage

| ID | Source / component | Observed primitive | Purpose / classification | Required disposition |
|---|---|---|---|---|
| SYM-01 | Agent `internal/agentstate/journal.go` and `cmd/euryphos-agent/state_key_unix.go` / `state_key_windows.go` | AES-256-GCM; 32-byte random state key | Authenticated encryption for Agent local SQLite journal/inbox | Retain subject to selected profile; document key lifecycle, backup, rotation and destruction. AES-256-GCM is symmetric and not a public-key PQ signature |
| SYM-02 | Agent `cmd/euryphos-agent/state_key_unix.go` | `crypto/rand` generated key stored in protected owner-only file | Unix local-state key custody | Verify owner/mode and filesystem/backup protections on each supported platform |
| SYM-03 | Agent `cmd/euryphos-agent/state_key_windows.go` | Windows DPAPI protection of local-state key | Windows local journal key custody only | Not a Windows device identity key or device mTLS implementation. Windows device identity/mTLS remains unimplemented |
| SYM-04 | Server `cmd/euryphos-server/auth.go` | Argon2id password verifier; random salt; current parameters in source: 19 MiB, 2 iterations, 1 lane, 32-byte output | Password hashing KDF | Record parameter policy and upgrade mechanism; validate against target threat model and applicable policy |
| SYM-05 | Server `cmd/euryphos-server/auth.go` | Legacy PBKDF2-HMAC-SHA-256 verification and successful-login upgrade path | Compatibility-only password verifier | Bound and retire after migration telemetry confirms no remaining legacy hashes; do not create new PBKDF2 hashes |
| SYM-06 | Server `internal/pki/age.go` | age passphrase encryption using scrypt recipient/identity | Offline root-key export encryption | Document parameters/limits, offline passphrase handling and recovery; do not confuse with CA signature algorithm |
| SYM-07 | Server and Agent | SHA-256 fingerprints, CSR/content digests, payload digests and checksum verification | Hash/integrity primitive; not an asymmetric signature by itself | Retain where appropriate; bind digests to authenticated/signature-protected provenance when authenticity is required |
| SYM-08 | Server SQLite | modernc SQLite; 0700 parent directory and 0600 DB file on Unix; WAL; no SQLCipher/application DB encryption observed | At-rest data protection relies on host/volume/backup boundary, not DB encryption | Owner must decide and document whether encrypted volume/backup is mandatory; validate restore and backup custody |
| SYM-09 | Go runtime and dependencies | Go standard-library crypto/TLS plus `golang.org/x/crypto`, `filippo.io/age`, NATS `nkeys`/JWT and SQLite dependency trees | Actual algorithm availability and implementation depends on exact versions/build/runtime | Complete SBOM and transitive crypto/provider review for release artifacts; no FIPS 140-3 module validation evidence is established by source inspection |
| SYM-10 | Server/Agent Go crypto call sites | `crypto/rand` for key generation, salts, serials, tokens and local state keys; constant-time comparisons via `crypto/subtle` where used | OS-backed cryptographic random source and comparison primitive | Verify exact runtime/provider behavior on target OS and required validation profile; do not infer module validation from API use |

## 6. Toolchain and dependency baseline observed

- Server and Agent `go.mod`: Go language version 1.27.0, toolchain directive 1.27.4.
- Server direct crypto-relevant modules include `golang.org/x/crypto v0.52.0`, `filippo.io/age v1.2.1`, `github.com/nats-io/jwt/v2 v2.8.3`, `github.com/nats-io/nkeys v0.4.17`, and `github.com/nats-io/nats.go v1.48.0`.
- Agent uses NATS JWT/NKEY/NATS client modules and `golang.org/x/crypto v0.52.0` transitively; its direct `go.mod` does not list x/crypto as a direct requirement.
- Existing live Agent↔NATS CI workflow checksum-pins NATS Server v2.15.3. The pinned binary and its embedded Go/toolchain/build metadata must be recorded on the disposable qualification host.
- NATS broker TLS configuration is rendered by `internal/natsconfig/config.go`: both native TCP and WSS TLS blocks explicitly set `min_version: "1.3"` and `curve_preferences: ["SecP384r1MLKEM1024"]`; `internal/natsconfig/config_test.go` asserts these rendered settings.
- Source and CI inspection does not establish FIPS 140-3 validation of the Go runtime, standard library, x/crypto, NATS binary, operating-system provider, or any hardware module. No FIPS, CNSA 2.0, FedRAMP, or government authorization claim is made.

## 7. Evidence already present versus evidence still required

### Repository/CI evidence present

- Main-branch source configures TLS 1.3 and the target hybrid groups on Agent→NATS, Master→NATS, browser/admin HTTPS, and transitional Agent mTLS/HTTPS.
- The Gate 0 implementation branch corrects the local Setup UI's TLS 1.2 allowance: it sets TLS min/max to 1.3, restricts the group to X25519MLKEM768, and updates the regression test. PR #190 CI must pass and review must complete before merge.
- Setup SSH on the Gate 0 branch upgrades to Go 1.27.5 and `golang.org/x/crypto/ssh v0.61.0`; it allows only `mlkem768x25519-sha256` KEX and `ssh-mldsa44-ed25519` composite host signatures, checks both negotiated values, and filters file/agent public-key user identities to the same composite signature. Classical-only KEX, host signatures and public-key user signatures fail closed. Password is recorded as an auth method, never a signature algorithm. Unit tests cover composite success, classical KEX/host/user-key rejection and import-policy behavior. The `openssh-pqc-interop` CI job builds checksum-pinned OpenSSH 10.6p1, configures the server for only the required KEX/signature, and runs an authenticated command through the actual Setup SSH client; current exact-head CI remains pending and installed target qualification is still required.
- Existing Agent unit/in-process TLS tests assert hybrid negotiation and trust validation. Existing Server test coverage includes browser hybrid rejection and Master-to-NATS broker identity checks in the current review work.
- The live pinned NATS integration exercises Agent WSS enrollment and authenticated device session using the checksum-pinned NATS v2.15.3 artifact. It is not a negative classical-only peer test against the actual public TCP 443 listener.
- Current main CI runs are historical main-branch evidence only; they do not validate the Gate 0 branch or real-host behavior.

### Not yet evidenced

- Gate 0 branch CI for Setup TLS 1.3/hybrid restriction.
- Complete cryptographic inventory of every transitive dependency and actual runtime provider/module, including installed certificates and NATS binary build details.
- Owner-confirmed policy now requires hybrid TLS key establishment on every Euryphos TLS leg regardless of network location and hybrid SSH KEX wherever both peers support it. The exact endpoint group table, remaining classical identity/signature dispositions, compensating controls, migration plans, acceptance tests and retirement triggers still require reconciliation and evidence.
- Actual TLS negotiated version/group/cipher and peer identity captured from every production endpoint; this telemetry and real-broker downgrade negatives are Gate 1 implementation/qualification.
- A disposable Debian 13 systemd VM or bare-metal host proving public TCP 443 bind, NATS service capabilities, enforcing SELinux policy/port label, DNS/SAN, firewall/routing, external Agent reachability, restart/reboot, and interrupted activation/recovery.
- Independent decision on Server SQLite at-rest encryption boundary and backup encryption/restore evidence.
- Inventory and verification policy for the GitHub/Sigstore attestation trust root and toolchain; product-owned package/update/recovery signing remains absent.

## 8. Classical compatibility exception register — owner disposition required

No exception below is approved merely because it is documented. Every row requires owner acceptance or a Gate 2 replacement decision.

| Exception | Exact scope | Current compensating control | Gate / required decision |
|---|---|---|---|
| CEX-01 ECDSA P-256 device/service PKI | Endpoint key, CSR, certificate, intermediate/root and CRL signatures | Per-device identity, protected key files/store, chain/purpose/identity checks, CRL enforcement, rotation/revocation lifecycle | Gate 2 PQ identity/signature migration; owner to approve interim scope and retirement trigger |
| CEX-02 Ed25519 NKEY/JWT | NATS account and authorization signing | NATS-native identity model, protected account seed, scoped authorization claims | Gate 2 supported ecosystem compatibility decision; no proprietary format |
| CEX-03 Curve25519 XKey | NATS auth-callout request/response encryption | Separate protected XKey seed and distinct role from TLS keys | Gate 2 NATS-supported migration/containment decision |
| CEX-04 ECDSA Setup UI certificate | Ephemeral, loopback-only, 24-hour self-signed local Setup server leaf | Loopback binding, random local token, printed SHA-256 fingerprint and explicit trust, no fleet data-plane role | Owner must explicitly accept bounded exception or select interoperable PQ certificate mechanism |
| CEX-05 GitHub/Sigstore attestations | Release provenance verification via GitHub Actions workflow identity | Repository/workflow identity pinning and attestation verification in Setup | Owner to accept as external provenance only; not a product-owned PQ artifact signature |
| CEX-06 Legacy PBKDF2-HMAC-SHA-256 password hashes | Read/verify and upgrade-on-success only | New hashes are Argon2id; legacy path rehashes after successful authentication | Retire when telemetry/DB audit proves no legacy rows remain |
| CEX-07 Classical-only compatibility transports | Transitional Agent HTTPS/device mTLS configuration | TLS 1.3 hybrid groups currently configured; no fallback permitted | Remove obsolete Agent API configuration/client and Server listener/routes under #173; verify no remaining call sites |
| CEX-08 Go/OS/dependency crypto providers | Standard library, x/crypto, age, NATS and runtime dependency graph | Version pinning, go.sum, SBOM, vulnerability/license scans, CI | Complete transitive/runtime/provider inventory and validate against deployment's required crypto-module policy |
| CEX-09 SSH peer interoperability | Setup SSH must use hybrid KEX plus ML-DSA-44/Ed25519 composite host and public-key user signatures | Server dependency upgraded to x/crypto/ssh v0.61.0; strict client allowlists; classical-only identities rejected; OpenSSH 10.6+ supports the required composite signature | Gate 0 acceptance: require the pinned OpenSSH 10.6p1 CI interoperability job to pass; then qualify the actual installed OpenSSH server/client peers on every supported target class. Retain sanitized negotiated KEX/host signature evidence and prove that old/classical-only peers fail closed. No classical KEX or signature fallback is approved. |

Hashes, AES-256-GCM, Argon2id and scrypt are listed in the inventory, but are not mislabeled as classical public-key signatures. Their policy suitability and module validation are separate decisions.

## 9. Gate 0 closure checklist

- [ ] Owner-confirmed all-TLS policy and hybrid KEX + composite-signature SSH policy are reflected in every Server/Agent handoff and implementation profile; complete endpoint-specific TLS group selection and remaining non-SSH identity/signature dispositions.
- [ ] Source inventory above is reconciled against complete Server/Agent source trees, go.sum/SBOMs, release artifacts, installed NATS binary, OS providers and actual certificates/keys on a qualification host.
- [ ] Setup TLS 1.2 defect correction and hybrid KEX + composite SSH signature implementation pass branch CI and are merged; tests reject classical-only KEX, host signatures and public-key user signatures. No network TLS endpoint permits TLS 1.2 or classical-only fallback.
- [ ] Every retained non-SSH classical identity/signature dependency—including ECDSA/Ed25519/Curve25519 PKI, NKEY/JWT, XKey, and package/update signatures—has owner, rationale, exact scope, compensating controls, replacement plan, acceptance test and retirement trigger/date. Setup SSH is not a permitted classical transport exception: its KEX and host/public-key user signatures must remain hybrid/composite-only.
- [ ] Exact Go toolchain and NATS binary versions/checksums/build metadata are captured from the disposable Debian 13 host.
- [ ] CA, DNS/SPIFFE, device identity binding, certificate purpose, validity, CRL freshness/revocation and session behavior are proven for each active endpoint.
- [ ] Pinned-broker tests prove actual negotiated hybrid group and reject classical-only peers; test initial connection, reconnect and broker restart.
- [ ] The pinned OpenSSH 10.6p1 `openssh-pqc-interop` CI job passes on the exact PR head; then on every supported server target class, verify the installed server negotiates `mlkem768x25519-sha256` and `ssh-mldsa44-ed25519`, qualify composite host signatures and public-key user authentication, verify password auth only over the hybrid session if enabled, and retain sanitized KEX/host/cipher/MAC evidence plus an explicit authentication method. Older/classical-only peers must fail closed without fallback.
- [ ] Public WSS TCP 443, dedicated ingress IP/SAN, systemd low-port capability, enforcing SELinux, DNS, firewall/routing and external Agent reachability pass on disposable Debian 13 systemd host. Run the read-only collector with `EURYPHOS_NATS_INGRESS_IP`, `EURYPHOS_NATS_DNS` and `EURYPHOS_NATS_CA_FILE`; require verified TLS 1.3 `SecP384r1MLKEM1024` plus a `secp384r1`-only handshake failure caused by key-share/handshake rejection.
- [ ] Sanitized evidence (versions, exact commands, outcomes, logs without secrets, test report) is attached to Server issue #183.
- [ ] No multi-NIC/multi-broker/arbitrary placement support is claimed before #171 implementation and qualification.

## 10. Gate 1 entry conditions

Gate 1 starts only after the Gate 0 owner decision and host evidence are complete. It must add structured, secret-free negotiated TLS telemetry and actual pinned-broker negative tests for wrong TLS version/group/peer identity; cover Agent↔NATS and Master↔NATS initial connect/reconnect, broker restart, certificate renewal/rotation, CRL replacement and performance. Server and Agent changes must be reviewed and tested as a paired increment.

## 11. Gate 0 disposition

**Gate 0 is not closed at this revision.** The owner-confirmed policy baseline requires hybrid TLS on all Euryphos TLS legs and hybrid KEX plus ML-DSA-44/Ed25519 composite host/public-key signatures for Setup SSH. The implementation branch upgrades the SSH library and Go toolchain, enforces the strict algorithm allowlists and adds in-process tests for composite SSH success and classical KEX/host/user signature rejection. Active PR CI, real OpenSSH 10.6+ peer qualification, transitive/runtime/provider reconciliation, complete host certificate inventory, remaining non-SSH identity/signature dispositions, and real Debian 13 enforcing-SELinux/public-ingress evidence remain mandatory. Do not represent source configuration or green hosted unit tests as production PQC qualification.
