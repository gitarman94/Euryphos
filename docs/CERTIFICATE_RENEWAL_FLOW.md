# Euryphos Certificate Lifecycles

**Snapshot:** 2026-12-07 · [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)

## Quick read

| Material | What it authenticates | Current boundary |
|---|---|---|
| **Master HTTPS certificate** | Browser, administrator and Setup HTTP clients | Mandatory HTTPS-only ingress is on `main`; Debian 13 installation/recovery qualification remains |
| **Agent device certificate** | Normal Agent identity on NATS WSS/TLS | UUID-bound issuance and actual certificate-authenticated WSS/mTLS plus own-device ACL, cross-device denial and session inbox isolation are live-qualified. Current proof is an explicit diagnostic; persistent normal Agent service-session integration remains |
| **NATS broker certificate** | Agent verifies the broker during NATS WSS/TLS connection | Dedicated NATS trust root; standard PKIX, validity, ServerAuth and DNS/IP SAN verification, plus exact provisioned SPIFFE URI verification; `InsecureSkipVerify=false` |

~~~mermaid
flowchart LR
    Browser["Browser / Setup"] -->|"HTTPS server identity"| Master["Euryphos Master"]
    Agent["Endpoint Agent"] -.->|"Target: NATS/WSS/TLS · TCP 443"| Broker["NATS broker"]
    Broker -.-> Master
    Agent -.->|"Legacy implementation only"| Legacy["Dedicated Agent HTTPS/mTLS API"]
~~~

**Owner-approved target:** the unique Server-issued endpoint X.509 certificate is the Agent's normal NATS WSS/TLS mutual-TLS identity (DEC-065, DEC-072 and DEC-085). Routine renewal is automatic under Server-configured lifetime/window policy; individual per-device approval is not required. The legacy direct HTTP/mTLS listener is transitional groundwork, not the target Agent transport. Normal Agent communications use NATS over WSS/TLS on TCP 443; private Server-to-broker links use native NATS/TLS. The Agent validates the broker certificate chain, validity, ServerAuth purpose and DNS/IP SAN against the configured broker endpoint, then requires the exact provisioned SPIFFE URI and presents its individual device certificate for mutual TLS. Full NATS-based issuance/rotation, proof-of-possession, new-connection verification, atomic cutover, old-certificate revocation/CRL publication and real-host qualification remain incomplete.

## Server HTTPS identity

**Owner requirement (DEC-052):** browser, administrator API and Setup HTTP surfaces use HTTPS from first launch. Port 80 and plaintext fallbacks are prohibited. Setup preserves a valid customer certificate when present; otherwise it provisions a purpose-bound self-signed Master HTTPS leaf. Invalid certificate, key, purpose or hostname validation blocks startup. Routine replacement must be supported without reinstalling the Server.

A self-signed identity must be explicitly trusted or pinned by administrator clients. Normal HTTPS chain and hostname validation remain enabled. This certificate is **not** the NATS broker certificate and is not the normal Agent identity channel.

### First-launch provisioning

On `main`, browser HTTPS remains opt-in and the compatibility API listener remains plaintext. [PR #51](https://github.com/gitarman94/Euryphos/pull/51) contains mandatory administrator/Setup HTTPS and all five Setup calls migrated to verified HTTPS. The checked PR head passed both CI validation jobs, but GitHub currently reports the branch non-mergeable against `main`; Debian 13 clean-install and upgrade qualification remains outstanding.

The PR clean-install path creates a standalone self-signed Master HTTPS leaf, stores its protected private key and public certificate, and exposes the public certificate/fingerprint for explicit administrator trust. It does not create a temporary issuing CA. Existing complete customer PKI material is preserved; partial key/certificate state fails closed and requires explicit recovery.

~~~mermaid
flowchart TD
    Start["Setup prepares protected PKI storage"] --> State{"Master key and certificate"}
    State -- "Both exist" --> Preserve["Preserve and validate existing identity"]
    State -- "Both absent" --> Generate["Generate purpose-bound self-signed HTTPS leaf"]
    State -- "Only one exists" --> Stop["Stop; require explicit recovery"]
    Generate --> Store["Store protected private key and public certificate"]
    Store --> Export["Expose public certificate and fingerprint for trust provisioning"]
    Preserve --> Validate["Validate key, SAN, purpose, dates and trust/pin"]
    Export --> Validate
    Validate -->|"Valid"| StartTLS["Start mandatory HTTPS listener"]
    Validate -->|"Invalid / expired"| Stop
~~~

### Routine replacement

The replacement workflow is to import or generate a candidate, validate its key/chain/SAN/validity/trust, stage it, activate it, verify a fresh HTTPS connection, and retain rollback material. The active identity must remain usable until the replacement passes validation and connection checks.

**Status:** protected PKI, certificate issuance/import primitives and Master activation foundations exist. The complete operator-driven replacement, rollback and real-target recovery workflow remains open. First-launch provisioning does not complete routine rotation.

## Endpoint identity certificate lifecycle

### Owner-approved endpoint certificate policy

**OWNER-APPROVED (DEC-003):**
- Endpoint leaf-certificate lifetime default: **365 days**.
- Renewal eligibility window default: **90 days before expiry**.
- Both values must be customer-configurable through server-side settings.
- If a certificate is already within the configured renewal window, it should become eligible as soon as possible.

**IMPLEMENTED ON MAIN:** endpoint issuance now uses a separate 365-day default lifetime, while internal-service leaf issuance retains its 90-day default. The renewal-staging endpoint reads the customer-configurable 90-day default window from Server settings. The settings are `pki.endpoint_certificate_lifetime_days` and `pki.endpoint_certificate_renewal_window_days`. Boundary and customer-override tests passed in Server CI [run 47199533937](https://github.com/gitarman94/Euryphos/actions/runs/47199533937). This completes the default/settings correction only; proof-of-possession activation, overlap, NATS reconnection, cutover, revocation and recovery remain incomplete.

**DEC-011 RESOLVED — OWNER-APPROVED AUTOMATIC RENEWAL:** the Agent automatically renews when eligible under Server-configured certificate lifetime and renewal-window settings. Routine renewal does not require a per-device administrator approval action. The owner-approved defaults remain 365-day lifetime and 90-day renewal window, both configurable. Implementation must retain fail-safe staging, proof-of-possession, new NATS connection verification, overlap/rollback and audit.

## Current implementation status

| Slice | State | Evidence |
|---|---|---|
| P5.1.3c1 — dedicated Server mTLS listener | Merged | Euryphos PR [#49](https://github.com/gitarman94/Euryphos/pull/49); listener remains disabled by default |
| P5.1.3c2 — Agent mTLS transport | Merged | Euryphos-Agent PR [#9](https://github.com/gitarman94/Euryphos-Agent/pull/9) |
| P5.1.3c3 — live qualification harness | Harness merged; target run pending | Euryphos-Agent PR [#10](https://github.com/gitarman94/Euryphos-Agent/pull/10); disposable Debian 13 execution remains outstanding |
| P5.1.3d1 — Server renewal staging | Merged; endpoint defaults corrected on main | Euryphos PR [#50](https://github.com/gitarman94/Euryphos/pull/50), merge commit `122f19d3e1a8adc99c41c81f04d727eaa5f1192d`; endpoint lifetime/renewal settings and profile-specific issuance committed at `53acb1ca0978e06ace87fcd779bf29318363532d`; Server CI [47199533937](https://github.com/gitarman94/Euryphos/actions/runs/47199533937) passed |
| P5.1.3d1a — Agent renewal staging | CI passed; PR open | Euryphos-Agent PR [#11](https://github.com/gitarman94/Euryphos-Agent/pull/11); head `d6c72695d9b7b030e5dff4365db6002b441ccbc3`, push #46953380527 and PR runs #46953396745/#46953396824 passed; not merged |
| P5.1.3d2 — proof-of-possession activation | Planned | Not implemented |
| P5.1.3d3 — old-certificate revocation and CRL publication | Planned | Not implemented |

## Owner-approved renewal lifecycle

The Agent performs the following lifecycle automatically when the current certificate enters the Server-configured renewal window. Routine renewal does not require an administrator to approve each endpoint.

~~~mermaid
flowchart TD
    Cycle["Daily and new NATS connection renewal check"] --> Eligible{"Inside Server-configured renewal window?"}
    Eligible -->|"No"| Keep["Continue with active certificate"]
    Eligible -->|"Yes"| Stage["Generate and stage replacement key + CSR locally"]
    Stage --> Submit["Send renewal request over current authenticated NATS WSS/TLS session"]
    Submit --> Server["Server validates device state and CSR; issues staged certificate"]
    Server --> VerifyCert["Agent verifies chain, UUID, purpose, dates and private-key match"]
    VerifyCert --> Valid{"Replacement valid?"}
    Valid -->|"No"| Retain["Keep old identity active; report failure and retry safely"]
    Valid -->|"Yes"| Proof["Prove possession of staged private key"]
    Proof --> ProofOK{"Proof valid?"}
    ProofOK -->|"No"| Retain
    ProofOK -->|"Yes"| Connect["Open a new NATS WSS/TLS connection using replacement certificate"]
    Connect --> NewOK{"Broker authenticates new certificate and device ACL?"}
    NewOK -->|"No"| Rollback["Keep old identity active; retain recoverable staged state"]
    NewOK -->|"Yes"| Cutover["Confirm new identity is active and usable"]
    Cutover --> Retire["Retire/revoke old certificate after successful cutover"]
    Retire --> Done["Publish revocation state/CRL and audit completion"]
~~~

The required order is strict: detect eligibility; stage the replacement identity; prove possession of the new private key; establish and verify a new NATS WSS/TLS connection with the replacement certificate; confirm successful cutover; then retire/revoke the old certificate. The old credential must remain usable throughout staging and failed verification. There must be an overlap/recovery window so a Server restart, Agent restart or transient broker failure cannot strand the endpoint.

**CURRENT IMPLEMENTATION — NOT THE TARGET FLOW:** the merged Server renewal staging and Agent PR #11 staging were built around the transitional dedicated Agent HTTPS/mTLS API route. They prove useful key/CSR/rotation-storage foundations only. They do not implement NATS-carried renewal messages, proof-of-possession activation, a verified replacement NATS WSS/TLS session, atomic cutover, or old-certificate revocation/CRL publication.

## Server-side checks

**Legacy implementation route only:** the current staging code is registered on the dedicated device HTTPS/mTLS API at `POST /api/v1/devices/{id}/identity/certificate/renewal`. This is not the approved future renewal transport. The target carries renewal requests, staged responses, proof-of-possession and cutover messages over the persistent authenticated NATS WSS/TLS session.

The target Server-side validation contract must require: (1) current active device certificate maps to the permanent Server-assigned UUID and is not revoked; (2) device record is canonical and not merged; (3) device is in the configured renewal window; (4) bounded CSR signature/key/profile validation for the same UUID; (5) replacement public key differs from the active key; (6) replacement validity and lifetime meet configured policy; and (7) every transition is idempotent, correlated to the device and audited. Routine automatic renewal has no per-device approval gate. These are target acceptance requirements, not a claim that the current HTTPS staging route already satisfies them.

The Server stores the replacement in `device_certificate_rotations` with status `staged` (schema version 16). A partial unique index permits at most one staged rotation per device. It records the CSR hash, new public certificate chain, fingerprint, serial, previous fingerprint and validity interval. It does not store the new private key.

Current staging implementation behavior: exact retries with the same CSR hash and previous active fingerprint return the same staged response; a different CSR while a staged rotation exists returns a conflict. An expired active certificate cannot use routine renewal and must enter the separately designed, audited identity-recovery process (not a general bearer-token or HTTP fallback).

## Agent-side protections

The Agent P5.1.3d1a implementation under review is designed to:

- Generate a second P-256 key and CSR without touching the active key, CSR or certificate.
- Store staged material in separate owner-only files, created without replacement.
- Reuse the same staged CSR on retries so the Server's idempotency contract is preserved.
- The current PR #11 staging code calls the renewal route using dedicated mTLS. This is legacy transport scaffolding only; the target implementation must carry renewal messages over the normal certificate-authenticated NATS WSS/TLS session and must never fall back to a bearer/API path.
- Verify the returned device ID, rotation ID, previous active fingerprint, new leaf/key match, URI identity, client-auth EKU, fingerprint, serial, issue time and expiry time.
- Require the new certificate to outlive the active certificate.
- Persist the staged public chain separately and record the rotation ID in protected Agent configuration.
- Refuse partial, mismatched or unexpected staged state rather than silently replacing it.

**No activation occurs in P5.1.3d1a.** The current active identity remains in use until the target NATS-based cutover is implemented. The final verification must be a successful new NATS WSS/TLS session with the replacement certificate, not an HTTPS heartbeat.

## Future cutover and revocation gates

### P5.1.3d2 — proof-of-possession activation

Design and implement a recoverable two-sided cutover. The Agent must prove possession of the staged private key. The Server and Agent must coordinate activation so that the new identity is verified before the old certificate is revoked. The process must preserve enough prior identity metadata to recover safely if the Agent or Server restarts mid-cutover.

Acceptance checks:

- A staged certificate cannot activate without proof of possession of its matching private key.
- The Server only marks the new fingerprint active after the activation proof passes.
- The Agent only changes its active identity after receiving an authenticated activation result.
- The replacement certificate successfully establishes a new NATS WSS/TLS session and receives only the same device-scoped permissions for its permanent UUID.
- Interrupted activation is recoverable and does not strand the endpoint.

### P5.1.3d3 — old-certificate revocation and CRL publication

After the new identity is active and a replacement-certificate NATS WSS/TLS session has been verified, revoke the previous certificate through the protected PKI workflow and publish the updated CRL. Confirm that the old certificate can no longer authenticate. Recovery and operator audit events must cover partial failure.

Acceptance checks:

- Old-certificate revocation happens only after verified cutover.
- The published CRL rejects the old certificate on the dedicated listener.
- The replacement certificate remains usable.
- Recovery is deterministic if CRL publication or revocation verification fails.

## Gaps identified before this flow is production-ready

These are functional and safety gaps visible from the current implementation, ordered by dependency and operational risk.

1. **Server-side activation and overlapping identity acceptance are not implemented.** `device_certificate_identities` currently has one row per device and the mTLS middleware accepts only that active fingerprint. The rotation table stores a second staged certificate but does not make it an accepted identity. Activation therefore requires a versioned credential model or an equivalent explicit overlap state, plus an atomic and recoverable cutover protocol.
2. **The server must enforce actual key rotation.** The renewal handler validates the CSR identity but does not compare its public key with the currently registered certificate's public key. A renewal CSR reusing the old private key can therefore be staged. The Server should reject a replacement CSR whose public key equals the active key; the Agent should independently assert staged and active public keys differ.
3. **Revocation is not yet synchronized to the CRL.** The current device revoke handler marks the device and active certificate row revoked, so the mTLS middleware rejects it through the database check. However, it does not rebuild and publish a newer signed CRL. A protected, audited CRL generation/publication path must include retired device certificates, enforce monotonically increasing CRL numbers, and verify the new CRL before it becomes active.
4. **Expired or lost identities have no complete recovery path.** Renewal deliberately requires the current valid certificate; the Agent fails closed for an expired active certificate. The server's error references administrator recovery, but a one-time, audited recovery/bootstrap workflow is not yet present. It must not turn into a general bearer fallback on the mTLS API.
5. **Renewal visibility and alerting are missing.** The current admin certificate status endpoint reports the single active certificate. There is no fleet-wide device-certificate expiry view, staged-rotation status, failure queue, alert threshold, or operator action/status view in Maintenance.
6. **Automatic renewal is approved; implementation remains incomplete.** Do not add a per-device operator approval gate for routine renewal. Implement Server-configured eligibility, automated proof-of-possession, overlapping identity acceptance, replacement NATS connection verification, safe rollback, old-cert revocation and audit.
7. **Interrupted-state cleanup and recovery need server and client support.** Staged rows and staged Agent files can survive partial failures. There is no complete status/reconciliation/cancel/expiry cleanup workflow for orphaned staged records, local staged files, device merge, or device revocation.
8. **Platform support is incomplete.** The mTLS and staged-renewal code is currently Linux-only. Windows DPAPI-backed and macOS Keychain-backed private-key storage, renewal, activation, and service lifecycle are not implemented. Cross-compilation does not establish runtime support.
9. **End-to-end qualification has not been executed on the target host.** The server real TLS test is CI-passed and the Agent disposable-host harness is CI-passed, but the two-repository flow still needs to run against an actual disposable Debian 13 Proxmox CT. Browser HTTPS and the Setup path must be verified independently.

### Additional code-level hardening

- Re-check the TLS peer fingerprint against the active certificate row inside the renewal transaction, not only in the earlier HTTP middleware, to close a small race with concurrent revocation or certificate replacement.
- Add explicit concurrency tests for two simultaneous renewals, revoke-vs-renew, merge-vs-renew, and database restart during staging.
- Validate the new CSR public key is not the active public key, and persist the accepted key algorithm/size policy.
- Avoid relying on a local rotation ID alone for recovery; expose an authenticated server-side rotation status and idempotent reconciliation contract.
- Make the Agent test exercise the real mTLS transport on the renewal route, not only a stub RoundTripper that checks the URL and absence of an Authorization header.

## Qualification and rollout boundary

- The server's real TLS mTLS integration test is included in `go test ./...` and passed in Server CI run #46901226560.
- The Agent live qualification harness is merged, but it still needs to be run against a disposable Debian 13 CT using the protected test Agent configuration.
- For the transitional HTTP/mTLS code, retain regression tests only as historical compatibility/security tests. The target qualification must verify bootstrap-only shared credential permissions, new device UUID/certificate issuance, normal NATS device authentication, cross-device subject denial, revocation, automatic renewal, replacement NATS connection verification, reconnect recovery, browser HTTPS and Setup behavior.
- Do not enable the legacy dedicated Agent HTTP/mTLS listener as the product Agent channel. Production rollout remains blocked until the NATS WSS/TLS identity and message plane are implemented and qualified on actual target endpoints.
- Agent PR #11 CI has passed on its current head, but the PR remains unmerged.
