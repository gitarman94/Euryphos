# Euryphos — Cryptographic Transport Profile and Gate 0 Inventory

**Profile:** EPH-CRYPTO-1.0-draft  
**Status:** Engineering baseline; Gate 0 remains open pending owner approval and real-host qualification  
**Owner:** Euryphos project owner  
**Inventory date:** 2026-12-12  
**Repositories:** `gitarman94/Euryphos`, `gitarman94/Euryphos-Agent`

This is the canonical source inventory for Gate 0. It distinguishes source-observed algorithms from policy decisions and deployment evidence. It does not authorize migration of existing CA material, device identities, NATS NKEY/JWT identities, XKeys, or persisted key formats.

## 1. Required security invariants

1. All network TLS endpoints must negotiate TLS 1.3 only. TLS 1.2, plaintext fallback, and automatic classical-only retry are forbidden.
2. Each endpoint must restrict key establishment to the approved hybrid group for that endpoint. Hybrid negotiation is a transport property; it does not make ECDSA, Ed25519, or Curve25519 identity/signature systems post-quantum.
3. Certificate validation must independently enforce trust anchors, chain and purpose, DNS/IP/SPIFFE identity, validity, device binding, and applicable CRL/revocation policy.
4. A connection is not considered ready until TLS version, negotiated group, cipher suite, peer identity, and revocation checks have passed. Gate 1 owns production negotiated-state telemetry and pinned-broker negative tests.
5. Never log private keys, seeds, credentials, bootstrap tokens, session secrets, or raw private material.
6. No live identity hierarchy, key format, or persisted cryptographic state is migrated during Gate 0.
7. Every non-PQ public-key/signature dependency must have an explicit owner disposition, bounded scope, compensating controls, migration plan, acceptance test, and retirement trigger. Gate 0 does not silently approve exceptions.

## 2. Endpoint transport profile

| Endpoint | Source location | Required TLS | Gate 0 target group | Observed source behavior |
|---|---|---|---|---|
| Agent → NATS WSS (dedicated ingress) | Agent `cmd/euryphos-agent/nats_transport.go` | TLS 1.3 only | `SecP384r1MLKEM1024` | TLS min/max 1.3; only target group configured; dedicated broker CA and explicit broker identity validation |
| Master → NATS | Server `internal/natsclient/client.go` | TLS 1.3 only | `SecP384r1MLKEM1024` | TLS min/max 1.3; only target group configured; configured trust bundle and broker identity checks |
| Server transitional Agent API mTLS | Server `cmd/euryphos-server/tls_runtime_linux.go`; Agent `cmd/euryphos-agent/device_transport.go` | TLS 1.3 only | `SecP384r1MLKEM1024` | TLS 1.3 and target group configured. Compatibility surface is scheduled for retirement under #173, not an approved fallback |
| Agent transitional HTTPS API client | Agent `cmd/euryphos-agent/main.go` | TLS 1.3 only | `X25519MLKEM768` | TLS min/max 1.3 and target group configured. Legacy HTTP client/configuration must be removed under #173 |
| Browser/admin HTTPS | Server `cmd/euryphos-server/tls_runtime.go` | TLS 1.3 only | `X25519MLKEM768` | TLS min/max 1.3 and target group configured |
| Local Setup UI | Server `cmd/euryphos-setup/main.go` | TLS 1.3 only | `X25519MLKEM768` | **Gate 0 defect found:** main previously set only MinVersion TLS 1.2 and did not restrict groups. Gate 0 implementation branch changes min/max to TLS 1.3 and sets only X25519MLKEM768; the matching test now asserts all three values. CI must pass before merge. |
| NATS auth responder → NATS | Server `cmd/euryphos-server/nats_auth.go` and shared `internal/natsclient/client.go` | TLS 1.3 only | `SecP384r1MLKEM1024` | Uses shared Master NATS TLS client profile; separate responder NKEY/XKey roles remain classical |
| NATS broker-to-broker / leaf / gateway | No generated route found in the current single-node configuration | TLS 1.3 only if introduced | `SecP384r1MLKEM1024` unless a reviewed topology profile supersedes | No configured cluster, leaf-node, or gateway leg in current generated profile. Must be separately inventoried before enabling |

The selected hybrid groups are standardized TLS 1.3 groups (RFC 10024). This profile does not assert that a particular Go binary, operating system, NATS build, or cryptographic module is FIPS validated.

**TLS cipher-suite inventory:** the reviewed Go `tls.Config` call sites and generated NATS configuration explicitly pin TLS versions and hybrid curve groups but do not explicitly pin TLS 1.3 cipher suites. Go's TLS implementation therefore selects from its TLS 1.3 defaults for the exact toolchain. The negotiated suite is not yet captured as production evidence; Gate 1 must record it and the selected profile must approve the allowed suite set. The NATS server's generated `tls` and `websocket.tls` blocks similarly set `min_version` and `curve_preferences`, not a `cipher_suites` list.

### Listener topology

Agent WSS terminates in NATS itself. Master HTTPS and Agent WSS may share TCP port 443 only on distinct explicitly configured local IP addresses. Wildcard overlap, same-IP/same-port collisions, TLS-terminating proxies, and SNI multiplexing between separate processes are not part of the selected topology. Current implementation is one dedicated ingress IP per NATS process. Multi-NIC, multi-broker, cluster, and independent NATS-system orchestration remain out of scope until #171 is implemented and qualified.

## 3. Non-TLS remote administration transport

| Channel | Source | Observed configuration | Security finding / required disposition |
|---|---|---|---|
| Setup workstation → managed target SSH | Server `cmd/euryphos-setup/ssh.go`; direct dependency `golang.org/x/crypto/ssh` v0.52.0 | Uses `ssh.ClientConfig` and `ssh.NewClientConn`; supports password, user private-key and local SSH-agent authentication. Host keys are checked against a known_hosts file and first-use approval is bound to an SHA-256 fingerprint. No explicit `ssh.Config.KeyExchanges`, `Ciphers`, `MACs` or `HostKeyAlgorithms` allowlist is set in the client configuration. | SSH is not TLS and is not covered by the hybrid TLS endpoint table. The KEX, host-key, cipher and MAC selection depends on x/crypto/ssh defaults and target/server compatibility; the exact negotiated algorithms are not captured. User-provided private keys may themselves be classical. Gate 0 must explicitly decide whether this remote provisioning/maintenance channel may remain a bounded classical exception, or whether a PQ-capable SSH transport/replacement is required. Do not invent an unsupported hybrid SSH mode or silently weaken/remove remote Setup. Record negotiated algorithms and host-key type on a qualified target before owner acceptance. |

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
- The Gate 0 implementation branch corrects the local Setup UI's TLS 1.2 allowance: it sets TLS min/max to 1.3, restricts the group to X25519MLKEM768, and updates the regression test. This remains unmerged until CI passes and review completes.
- Existing Agent unit/in-process TLS tests assert hybrid negotiation and trust validation. Existing Server test coverage includes browser hybrid rejection and Master-to-NATS broker identity checks in the current review work.
- The live pinned NATS integration exercises Agent WSS enrollment and authenticated device session using the checksum-pinned NATS v2.15.3 artifact. It is not a negative classical-only peer test against the actual public TCP 443 listener.
- Current main CI runs are historical main-branch evidence only; they do not validate the Gate 0 branch or real-host behavior.

### Not yet evidenced

- Gate 0 branch CI for Setup TLS 1.3/hybrid restriction.
- Complete cryptographic inventory of every transitive dependency and actual runtime provider/module, including installed certificates and NATS binary build details.
- A signed owner decision on this versioned endpoint profile and every retained classical exception, including scope, compensating controls, migration plan, acceptance test and retirement trigger/date.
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
| CEX-09 Setup SSH remote administration | Setup-to-target SSH using x/crypto/ssh defaults; host key pinning is SHA-256 known_hosts; user authentication may be password, private key or agent | Explicit first-use fingerprint approval, known_hosts verification, user-selected authentication | Owner must accept a bounded classical SSH transport or require a PQ-capable replacement; capture exact negotiated KEX/host-key/cipher/MAC and key type on each supported target class |

Hashes, AES-256-GCM, Argon2id and scrypt are listed in the inventory, but are not mislabeled as classical public-key signatures. Their policy suitability and module validation are separate decisions.

## 9. Gate 0 closure checklist

- [ ] Owner approves EPH-CRYPTO-1.0 profile, endpoint groups, TLS 1.3 invariant, Setup UI treatment, Setup SSH remote-administration disposition and all exception dispositions.
- [ ] Source inventory above is reconciled against complete Server/Agent source trees, go.sum/SBOMs, release artifacts, installed NATS binary, OS providers and actual certificates/keys on a qualification host.
- [ ] Setup TLS 1.2 defect correction passes branch CI and is merged; no network TLS endpoint permits TLS 1.2 or classical-only fallback.
- [ ] Every retained classical dependency—including ECDSA/Ed25519/Curve25519 and Setup SSH—has owner, rationale, exact scope, compensating controls, replacement plan, acceptance test and retirement trigger/date.
- [ ] Exact Go toolchain and NATS binary versions/checksums/build metadata are captured from the disposable Debian 13 host.
- [ ] CA, DNS/SPIFFE, device identity binding, certificate purpose, validity, CRL freshness/revocation and session behavior are proven for each active endpoint.
- [ ] Pinned-broker tests prove actual negotiated hybrid group and reject classical-only peers; test initial connection, reconnect and broker restart.
- [ ] Public WSS TCP 443, dedicated ingress IP/SAN, systemd low-port capability, enforcing SELinux, DNS, firewall/routing and external Agent reachability pass on disposable Debian 13 systemd host.
- [ ] Sanitized evidence (versions, exact commands, outcomes, logs without secrets, test report) is attached to Server issue #183.
- [ ] No multi-NIC/multi-broker/arbitrary placement support is claimed before #171 implementation and qualification.

## 10. Gate 1 entry conditions

Gate 1 starts only after the Gate 0 owner decision and host evidence are complete. It must add structured, secret-free negotiated TLS telemetry and actual pinned-broker negative tests for wrong TLS version/group/peer identity; cover Agent↔NATS and Master↔NATS initial connect/reconnect, broker restart, certificate renewal/rotation, CRL replacement and performance. Server and Agent changes must be reviewed and tested as a paired increment.

## 11. Gate 0 disposition

**Gate 0 is not closed at this revision.** Repository inspection found and corrected a Setup TLS 1.2 allowance on the implementation branch, and the source-level algorithm inventory is materially expanded. Formal owner approval, transitive/runtime/provider reconciliation, complete host certificate inventory, branch CI, and real Debian 13 enforcing-SELinux/public-ingress evidence remain mandatory. Do not represent this draft or a green unit-test run as production PQC qualification.
