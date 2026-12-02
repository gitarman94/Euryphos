# Euryphos Certificate Lifecycles — Server HTTPS and Endpoint Identity

**Scope:** endpoint device-identity certificate renewal only (mTLS); this is separate from the server HTTPS certificate described above.
**Snapshot:** 2026-12-02
**Purpose:** Describe how an endpoint renews its device mTLS certificate without interrupting its current authenticated connection, and what remains before rotation is complete.

**Snapshot:** 2026-12-02  
**Repositories:** [Server](https://github.com/gitarman94/Euryphos) · [Agent](https://github.com/gitarman94/Euryphos-Agent)

## Read this first: there are two different certificate jobs

Euryphos uses certificates for two separate purposes. They must not be confused:

| Certificate | What it protects | Where it is managed |
|---|---|---|
| **Server HTTPS certificate** | Browser-to-server and Agent-to-server encrypted connections; proves the server's identity | Initial Setup, then Server Maintenance for routine replacement |
| **Endpoint identity certificate** | Identifies an individual Agent to the server when device mTLS is enabled | Agent + server device-identity lifecycle |

**OWNER-APPROVED server requirement:** HTTPS is mandatory from first launch. Port 80 and plaintext HTTP are prohibited. During initial Setup, the operator can supply a trusted server certificate and matching private key. If unavailable, Setup must generate and install a self-signed server certificate. Setup/Maintenance must support routine certificate replacement on each server. A missing or invalid certificate must never cause HTTP fallback.

A self-signed certificate encrypts traffic but is not automatically trusted. The server identity must be explicitly trusted by administrators and Agents, and normal certificate-chain and hostname verification must remain enabled. The trust-distribution method and exact generated certificate hierarchy remain open design decisions.

### Simple server HTTPS certificate workflow

~~~mermaid
flowchart TD
    A["Initial Setup or Server Maintenance"] --> B{"Trusted certificate supplied?"}
    B -->|"Yes"| C["Import certificate, key and chain"]
    B -->|"No"| D["Generate self-signed server certificate"]
    C --> E["Validate key, names, dates and chain"]
    D --> E
    E --> F["Stage certificate without replacing active one"]
    F --> G["Activate HTTPS identity"]
    G --> H["Verify a fresh HTTPS connection"]
    H --> I["Record audit event and retain rollback"]
    E -->|"Invalid"| X["Stop; keep existing service identity"]
    H -->|"Failed"| Y["Rollback to prior identity; keep HTTPS only"]
~~~

The desired operator experience is one guided process: provide or generate, validate, stage, activate, verify. Replacing a server certificate must not require reinstalling Euryphos. This workflow is an approved requirement, not a claim that every step is implemented today.

**Current implementation gap:** the server still has opt-in browser HTTPS and a plaintext compatibility listener. The HTTPS-only requirement is not satisfied until all application listeners and loopback application endpoints use HTTPS and the port-80 listener is removed.

## Endpoint identity certificate policy

## Owner-approved certificate policy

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
| P5.1.3d1 — Server renewal staging | Merged | Euryphos PR [#50](https://github.com/gitarman94/Euryphos/pull/50), merge commit `122f19d3e1a8adc99c41c81f04d727eaa5f1192d); Server push/PR CI #46951053165 and #46951070650 passed |
| P5.1.3d1a — Agent renewal staging | CI passed; PR open | Euryphos-Agent PR [#11](https://github.com/gitarman94/Euryphos-Agent/pull/11); head `d6c72695d9b7b030e5dff4365db6002b441ccbc3`, push #46953380527 and PR runs #46953396745/#46953396824 passed; not merged |
| P5.1.3d2 — proof-of-possession activation | Planned | Not implemented |
| P5.1.3d3 — old-certificate revocation and CRL publication | Planned | Not implemented |

The flow below distinguishes merged behavior from work under review and future work. It is not a claim that end-to-end production qualification has passed.

## Renewal flow

```mermaid
flowchart TD
    A([Agent cycle]) --> B{Dedicated mTLS configured?}
    B -- No --> X[Keep existing configured transport]
    B -- Yes --> C[Read and validate active key, CSR and certificate]
    C --> D{Active certificate valid?}
    D -- No / expired --> R[Stop renewal; require administrator recovery]
    D -- Yes --> E{Expiry within configured renewal window? (current code: hard-coded 30 days; target default: configurable 90 days)}
    E -- No --> F[Keep active identity; check again on a later cycle]
    E -- Yes --> G[Create or reuse protected staged P-256 key and CSR]
    G --> H[Validate staged key and exact device-URI CSR]
    H --> I[POST renewal CSR to dedicated mTLS endpoint]
    I --> J[Authenticate current client certificate]
    J --> K{Approved canonical device, active cert and CRL valid?}
    K -- No --> R
    K -- Yes --> L{Current cert inside renewal window?}
    L -- No --> M[Return policy conflict; keep active identity]
    L -- Yes --> N[Validate CSR for exact device identity]
    N --> O[Issue replacement certificate]
    O --> P{Replacement outlives active certificate?}
    P -- No --> Q[Reject issuance; keep active identity]
    P -- Yes --> S[Persist one staged rotation record and audit event]
    S --> T{Same CSR and same active fingerprint already staged?}
    T -- Yes --> U[Return the existing staged certificate]
    T -- No --> V[Return newly staged certificate]
    U --> W[Agent validates response and certificate against staged key]
    V --> W
    W --> Y{Identity, fingerprint, serial and validity all match?}
    Y -- No --> Z[Fail closed; retain active identity and require inspection]
    Y -- Yes --> AA[Store staged certificate separately and persist rotation ID]
    AA --> AB([Staged; active certificate remains unchanged])

    AB -. P5.1.3d2 planned .-> AC[Prove possession of staged private key]
    AC --> AD{Proof and cutover checks pass?}
    AD -- No --> AE[Keep old identity active; recover or cancel staged rotation]
    AD -- Yes --> AF[Perform recoverable server and Agent identity cutover]
    AF --> AG[Verify a new mTLS heartbeat using replacement certificate]
    AG -. P5.1.3d3 planned .-> AH[Revoke old certificate and publish updated CRL]
    AH --> AI[Verify old certificate is rejected]
    AI --> AJ([Rotation complete])
```

## Request and response sequence

```mermaid
sequenceDiagram
    autonumber
    participant Agent as Euryphos-Agent
    participant TLS as Dedicated mTLS listener
    participant API as Server renewal handler
    participant PKI as Protected issuing PKI
    participant DB as SQLite

    Agent->>Agent: Validate active identity
    Agent->>Agent: Reuse or generate protected staged key and CSR
    Agent->>TLS: POST /api/v1/devices/{id}/identity/certificate/renewal
    Note over Agent,TLS: Current active client certificate; no bearer Authorization header
    TLS->>API: Forward only after verified TLS client authentication
    API->>DB: Check approved canonical device and active certificate record
    API->>API: Check not expired and within the configured renewal window (current code hard-codes 30 days)
    API->>PKI: Validate exact device CSR and issue replacement
    PKI-->>API: Leaf plus issuing intermediate
    API->>API: Validate certificate identity, dates and extended lifetime
    API->>DB: Insert staged rotation record and audit event
    API-->>Agent: Staged chain, rotation ID, prior fingerprint and metadata
    Note over API,DB: Exact retries return the same staged record; a competing CSR conflicts
    Agent->>Agent: Validate chain against staged private key and response metadata
    Agent->>Agent: Store staged files separately; persist rotation ID
    Note over Agent,DB: Active key, CSR and certificate are not replaced or revoked
    Note over Agent,DB: Activation and old-certificate revocation are future milestones
```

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
