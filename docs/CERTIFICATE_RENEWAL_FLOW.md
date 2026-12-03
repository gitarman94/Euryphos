# Euryphos Certificate Lifecycles

**Snapshot:** 2026-12-03 · [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)

## Quick read

| Material | What it authenticates | Current boundary |
|---|---|---|
| **Master HTTPS certificate** | Browser, administrator and Setup HTTP clients | HTTPS is required by DEC-052; current `main` still needs PR #51 |
| **Agent device certificate** | Agent identity on the legacy dedicated mTLS API | Listener is disabled by default; this is not yet the selected NATS identity format |
| **NATS broker certificate** | Agent verifies the broker during NATS/TLS connection | Dedicated NATS trust root; chain/validity/server-purpose checks, no DNS hostname matching |

~~~mermaid
flowchart LR
    Browser["Browser / Setup"] -->|"HTTPS server identity"| Master["Euryphos Master"]
    Agent["Endpoint Agent"] -.->|"Target: NATS/TLS"| Broker["NATS broker"]
    Broker -.-> Master
    Agent -.->|"Legacy device mTLS certificate"| Legacy["Dedicated Agent API<br/>(disabled by default)"]
~~~

**Status:** certificate storage, issuance and staged-renewal foundations exist. Full rotation, proof-of-possession activation, revocation/CRL publication and real Debian 13 end-to-end qualification remain incomplete. The NATS device identity mechanism is still an open implementation decision.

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

**CURRENT IMPLEMENTATION — NOT THE APPROVED FINAL POLICY:** the present PKI code has a hard-coded 90-day leaf lifetime, and the server renewal-staging endpoint has a hard-coded 30-day eligibility window. These values must not be described as the approved policy or silently retained as customer defaults. A follow-up milestone must implement validated server-side settings with the approved defaults and test boundary behavior.

**OPEN OWNER DECISION (DEC-011):** whether normal renewal staging/activation is automatic under server policy or requires administrator approval per device (or only for exceptions). Current automatic staging behavior is implementation, not approval of the final operator workflow.

## Current implementation status

| Slice | State | Evidence |
|---|---|---|
| P5.1.3c1 — dedicated Server mTLS listener | Merged | Euryphos PR [#49](https://github.com/gitarman94/Euryphos/pull/49); listener remains disabled by default |
| P5.1.3c2 — Agent mTLS transport | Merged | Euryphos-Agent PR [#9](https://github.com/gitarman94/Euryphos-Agent/pull/9) |
| P5.1.3c3 — live qualification harness | Harness merged; target run pending | Euryphos-Agent PR [#10](https://github.com/gitarman94/Euryphos-Agent/pull/10); disposable Debian 13 execution remains outstanding |
| P5.1.3d1 — Server renewal staging | Merged | Euryphos PR [#50](https://github.com/gitarman94/Euryphos/pull/50), merge commit `122f19d3e1a8adc99c41c81f04d727eaa5f1192d`; Server push/PR CI #46951053165 and #46951070650 passed |
| P5.1.3d1a — Agent renewal staging | CI passed; PR open | Euryphos-Agent PR [#11](https://github.com/gitarman94/Euryphos-Agent/pull/11); head `d6c72695d9b7b030e5dff4365db6002b441ccbc3`, push #46953380527 and PR runs #46953396745/#46953396824 passed; not merged |
| P5.1.3d2 — proof-of-possession activation | Planned | Not implemented |
| P5.1.3d3 — old-certificate revocation and CRL publication | Planned | Not implemented |

## Current renewal-staging flow

~~~mermaid
flowchart TD
    Cycle["Agent renewal cycle"] --> Config{"Dedicated mTLS configured?"}
    Config -->|"No"| Skip["No renewal request; keep current identity"]
    Config -->|"Yes"| Active["Validate active private key and certificate"]
    Active --> Valid{"Certificate valid and not expired?"}
    Valid -->|"No"| Recovery["Stop; use administrator recovery"]
    Valid -->|"Yes"| Window{"Inside configured renewal window?"}
    Window -->|"No"| Later["Keep active identity; check next cycle"]
    Window -->|"Yes"| Stage["Create or reuse protected staged key and CSR"]
    Stage --> Request["Submit CSR over dedicated mTLS using active certificate"]
    Request --> Peer["Server verifies TLS client certificate"]
    Peer --> Device{"Device approved, canonical and active?"}
    Device -->|"No"| Reject["Reject; no rotation record"]
    Device -->|"Yes"| CSR{"CSR matches exact device identity and policy?"}
    CSR -->|"No"| Reject
    CSR -->|"Yes"| Issue["Issue replacement certificate"]
    Issue --> Save["Persist staged certificate metadata and audit event"]
    Save --> Reply["Return certificate chain and rotation ID"]
    Reply --> Verify["Agent verifies chain, identity, fingerprint, dates and staged-key match"]
    Verify --> Match{"All checks pass?"}
    Match -->|"No"| Fail["Fail closed; retain active identity"]
    Match -->|"Yes"| Store["Store staged certificate and rotation ID separately"]
    Store --> Done["Staging complete; old identity remains active"]
~~~

A retry using the same CSR and previous active fingerprint returns the existing staged record. A different CSR conflicts while a staged rotation exists for that device. The Server stores no replacement private key. The Agent stores the staged key and certificate separately from the active identity.

**Current implementation ends here.** The current renewal window is hard-coded to 30 days; the target default is a customer-configurable 90 days. Staging does not prove possession, activate the replacement, revoke the old certificate or publish a new CRL.

## Future activation and revocation gates

~~~mermaid
flowchart TD
    Staged["Validated staged certificate"] --> Proof["Agent proves possession of staged private key"]
    Proof --> Verify{"Proof and current device state valid?"}
    Verify -->|"No"| Keep["Keep old identity active; inspect or cancel staged rotation"]
    Verify -->|"Yes"| Cutover["Run designed, recoverable Server-Agent cutover"]
    Cutover --> Heartbeat["Verify a new mTLS heartbeat with replacement identity"]
    Heartbeat --> Good{"Replacement identity confirmed?"}
    Good -->|"No"| Recover["Recover without discarding the working identity"]
    Good -->|"Yes"| Revoke["Revoke old certificate"]
    Revoke --> CRL["Publish and verify updated CRL"]
    CRL --> RejectOld["Confirm old certificate is rejected"]
    RejectOld --> Done["Rotation complete"]
~~~

**PLANNED — NOT IMPLEMENTED:** proof-of-possession activation (P5.1.3d2), coordinated overlap/cutover and recovery, old-certificate revocation and CRL publication (P5.1.3d3). The exact overlap and recovery contract must be designed before implementation.

## Server-side checks

The renewal endpoint is registered on the dedicated device mTLS routes:

`POST /api/v1/devices/{id}/identity/certificate/renewal`

The request is accepted only when all of the following hold:

1. The TLS client certificate has already passed the dedicated listener's certificate-chain, device URI, registered fingerprint and current revocation checks.
2. The device is approved, canonical and not merged into another device.
3. The registered active certificate is not database-revoked and has not expired.
4. The current certificate expires within the current hard-coded 30-day window. Replace this with the owner-approved configurable 90-day default before production rollout.
5. The submitted CSR is bounded and cryptographically valid for the exact server-assigned device identity.
6. The issued replacement is currently valid and expires later than the active certificate's recorded expiry.

The Server stores the replacement in `device_certificate_rotations` with status `staged` (schema version 16). A partial unique index permits at most one staged rotation per device. It records the CSR hash, new public certificate chain, fingerprint, serial, previous fingerprint and validity interval. It does not store the new private key.

Exact retries with the same CSR hash and same previous active fingerprint return the same staged response. A different CSR while a staged rotation exists returns a conflict. An expired active certificate cannot start an authenticated renewal; it requires the administrator recovery workflow.

## Agent-side protections

The Agent P5.1.3d1a implementation under review is designed to:

- Generate a second P-256 key and CSR without touching the active key, CSR or certificate.
- Store staged material in separate owner-only files, created without replacement.
- Reuse the same staged CSR on retries so the Server's idempotency contract is preserved.
- Call the renewal route using the dedicated mTLS transport. The renewal call must not carry a bearer Authorization header or fall back to the legacy API listener.
- Verify the returned device ID, rotation ID, previous active fingerprint, new leaf/key match, URI identity, client-auth EKU, fingerprint, serial, issue time and expiry time.
- Require the new certificate to outlive the active certificate.
- Persist the staged public chain separately and record the rotation ID in protected Agent configuration.
- Refuse partial, mismatched or unexpected staged state rather than silently replacing it.

**No activation occurs in P5.1.3d1a.** The current active identity remains the one used for subsequent mTLS traffic until a later cutover milestone is implemented and explicitly completed.

## Future cutover and revocation gates

### P5.1.3d2 — proof-of-possession activation

Design and implement a recoverable two-sided cutover. The Agent must prove possession of the staged private key. The Server and Agent must coordinate activation so that the new identity is verified before the old certificate is revoked. The process must preserve enough prior identity metadata to recover safely if the Agent or Server restarts mid-cutover.

Acceptance checks:

- A staged certificate cannot activate without proof of possession of its matching private key.
- The Server only marks the new fingerprint active after the activation proof passes.
- The Agent only changes its active identity after receiving an authenticated activation result.
- The replacement certificate successfully authenticates a new heartbeat.
- Interrupted activation is recoverable and does not strand the endpoint.

### P5.1.3d3 — old-certificate revocation and CRL publication

After the new identity is active and a heartbeat has been verified, revoke the previous certificate through the protected PKI workflow and publish the updated CRL. Confirm that the old certificate can no longer authenticate. Recovery and operator audit events must cover partial failure.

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
6. **Operator policy for renewal needs to be explicit.** P5.1.3d requirements describe operator-approved renewal, while the current Server endpoint automatically stages a new certificate for any approved canonical device with a valid current mTLS identity inside the renewal window. Decide whether renewal is automatic by policy or requires approval; implement and audit that choice.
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
- Verify valid mTLS, bearer-only rejection, missing certificate, wrong-device identity, pending/merged device, expired identity, database revocation, CRL revocation, browser HTTPS and Setup behavior.
- Keep the dedicated mTLS listener disabled for live fleets until the disposable Debian 13 qualification passes.
- Agent PR #11 CI has passed on its current head, but the PR remains unmerged.
