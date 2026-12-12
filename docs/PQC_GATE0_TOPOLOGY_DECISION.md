# PQC Gate 0 — Direct NATS WSS TCP 443 topology decision

**Status:** Decision required; no listener or certificate changes authorized by this document.
**Scope:** Resolve the non-overlapping listener layout needed to expose Agent-to-NATS WSS directly, with TLS terminated by NATS itself.
**Invariant:** Do not introduce a TLS-terminating HAProxy/NGINX proxy, SNI multiplexing, Agent HTTPS fallback, or a classical-only TLS hop.

## Verified source state

The current Server main source establishes:

- Master/browser/API HTTPS defaults to `0.0.0.0:443` in `cmd/euryphos-server/main.go` (`EURYPHOS_HTTPS_LISTEN`).
- NATS WSS is generated at `127.0.0.1:4223` by `internal/natsconfig/config.go`.
- The NATS broker certificate identity currently contains the loopback IP identity `127.0.0.1`; it does not establish the intended public broker DNS SAN.
- NATS WSS TLS is configured for TLS 1.3 and only `SecP384r1MLKEM1024`.
- The NATS systemd service currently has no low-port bind capability; the SELinux policy currently permits NATS TCP 4222/4223 only.
- Agent WSS uses a dedicated Euryphos trust bundle, validates the expected DNS name and exact broker SPIFFE identity, offers only `SecP384r1MLKEM1024`, and requires the device certificate for established device sessions.
- Two independent processes cannot bind the same local IP and TCP port. A wildcard HTTPS bind on port 443 overlaps every local IPv4 address on that port.

These are repository facts. They do not establish which public IP addresses, DNS records, firewall rules, or host interfaces exist in the eventual deployment.

## Viable direct-termination layouts

| Layout | Master HTTPS | NATS WSS | Consequences |
|---|---|---|---|
| A — dedicated IPs, same port | HTTPS IP A:443 | NATS IP B:443 | Preserves conventional HTTPS and WSS port 443; requires two assigned IPs, explicit non-wildcard HTTPS bind, broker DNS SAN, NATS low-port capability and SELinux TCP 443 permission. |
| B — one public IP, separate ports | HTTPS IP A:443 | NATS IP A:8443 (or another approved port) | Requires one public IP; Agent endpoint uses a nonstandard WSS port and firewall/NAT exposure. Does not meet a strict requirement that Agent WSS itself be TCP 443. |
| C — separate hosts/IPs | Master host IP A:443 | NATS host IP B:443 | Direct NATS termination and standard ports; adds a separately deployed broker host, routing, certificate, service lifecycle and availability requirements. This exceeds the current co-located reference deployment profile. |

No option is selected by this document.

## Recommended candidate for the current co-located reference profile

**Layout A: two explicit IP addresses on the same host, both using TCP 443.**

- Bind Master HTTPS only to the designated HTTPS IP, never `0.0.0.0:443`.
- Bind NATS WSS directly to the designated NATS IP on TCP 443.
- Issue/use the NATS broker server certificate with the approved public DNS name in its SAN and retain the exact deployment/node/service SPIFFE identity.
- Keep NATS client-certificate verification and auth-callout behavior unchanged.
- Grant only the NATS service the minimum `CAP_NET_BIND_SERVICE` capability needed to bind the low port; retain the rest of the systemd sandbox.
- Extend the NATS SELinux port policy only for the selected TCP 443 listener and verify the policy with enforcing SELinux.
- Keep the NATS internal client listener on loopback TCP 4222 unless a separate approved requirement changes it.
- Ensure firewall rules expose only the intended public NATS WSS endpoint and Master HTTPS endpoint.

This is a recommendation, not an owner-approved deployment choice. It must not be implemented until the owner confirms that the host will have two stable IP addresses and provides/approves the intended broker DNS name.

## Required owner decision

Before implementation, confirm:

1. **Which layout is approved: A, B, or C?**
2. If A: what are the designated Master HTTPS bind IP and NATS WSS bind IP, and will both be stable on the same Debian 13 host?
3. What DNS FQDN will Agents use for the NATS WSS endpoint?
4. Is TCP 443 mandatory for Agent WSS, or is a nonstandard port acceptable if only one public IP is available?

Do not infer IPs or DNS names from the developer workstation, a guessed hostname, or current loopback defaults.

## Implementation and acceptance after decision

1. Add validated Setup configuration for the selected bind addresses and broker DNS SAN. Reject wildcard/overlapping listener configurations before writing service configuration or enabling services.
2. Provision the broker certificate with the selected DNS SAN while retaining exact SPIFFE identity validation. Do not change the CA hierarchy or migrate existing live identities in this topology increment.
3. Render NATS WSS on the selected address/port and preserve TLS 1.3 plus the approved hybrid group.
4. Add the minimal systemd low-port capability only when TCP 443 is selected.
5. Add the narrowly scoped SELinux port-type mapping for the selected NATS listener; verify no unrelated service gains access.
6. Add Setup/configuration tests for overlap, wildcard conflicts, invalid addresses, missing DNS SAN, and safe rollback.
7. On a disposable Debian 13 host with SELinux enforcing where supported, capture:
   - effective NATS configuration and binary version/build;
   - actual listener ownership and bound address;
   - certificate chain, DNS SAN and SPIFFE identity;
   - systemd effective capability set;
   - SELinux allow/deny evidence;
   - live Agent WSS TLS 1.3 negotiated group and cipher suite;
   - rejection of classical-only peers and unapproved enterprise CA substitution;
   - reconnect, broker restart, certificate renewal/rotation and CRL regressions.

## Explicit non-goals

- No TLS-terminating reverse proxy.
- No weakening of Agent device-certificate mTLS.
- No browser HTTPS TLS-profile change.
- No enterprise inspection-mode implementation.
- No NKEY/JWT, XKey, device certificate, trust-anchor or stored-key migration.
- No production deployment or Gate 0 closure based solely on unit tests.
