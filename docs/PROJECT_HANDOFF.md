# Euryphos — Continuation Handoff

**Snapshot:** 2026-12-19  
**Server:** [gitarman94/Euryphos](https://github.com/gitarman94/Euryphos)  
**Agent:** [gitarman94/Euryphos-Agent](https://github.com/gitarman94/Euryphos-Agent)  
**Product status:** early development; not production-ready.

## Read first — mandatory continuation rule

Before doing any work, read [AGENTS.md](../AGENTS.md), this file and the [Implementation Backlog](IMPLEMENTATION_BACKLOG.md). Then verify live GitHub branch, PR, issue and CI state. The backlog contains only unfinished work. Start with its first pending item. Do not repeat completed work, write progress diaries, ask the owner to repeat documented decisions, or advance a dependent phase around a blocker.

**Delivery priority:** where no runnable installer exists, produce an exact-source, downloadable, checksum-verifiable candidate before doing more status reporting.

## NATS-only Agent transport workstream — issue #173

The paired Server/Agent implementation remains **open/draft/unmerged** and stays in the required dependency stack: Server PR #194 is based on the live PR #192 branch; Agent PR #87 supplies the paired NATS-only client/runtime cleanup. The Server code-bearing implementation/test baseline is `7d6354e7b8351cd66e11cb908f06267b31f66da1`. Server PR #194 has subsequent documentation/workflow synchronization commits; Agent PR #87's source/test-validated revision is `8f0bd4d7606e42f23ec4226898371f329b5d9fbe`, followed by a handoff-only commit `29f1ad84c71615c0e16c53211afe546ff7cb4588`. The paired Server NATS workflow is updated to check out that exact Agent PR head. Verify live PR refs and the workflow pin before every continuation.

**Implementation and security boundary**
- Server PR #194 removes the dedicated Agent mTLS listener, Agent HTTP device/control routes, device-bearer HTTP authenticator and obsolete Setup/PKI listener activation paths. Browser/Admin/Setup HTTPS remains the human ingress plane; the administrator certificate-status GET remains admin-protected.
- Agent PR #87 removes ServerURL/AgentAPIURL, the general HTTP request/client path and dedicated device-mTLS client. Its installer rejects retired URL/API flags and environment values and sanitizes those JSON keys during upgrade while preserving device identity and unrelated settings. Its repository-wide guard scans production Go files for net/http imports, retired URL/trust symbols and outbound HTTP client/request APIs.
- Endpoint-device certificate identity and DB/CRL authorization remain in the NATS path. The bootstrap response retains a device-token field only for enrollment/config continuity; persistent Agent operations authenticate using the endpoint-device certificate. No HTTPS or bearer-authenticated fallback is introduced.
- Existing installs execute root-only `retire-legacy-agent-config --pre-start` in systemd. It removes retired `EURYPHOS_AGENT_MTLS_*` settings, the old activation journal and only the two known legacy Agent PKI identity slots after strict type/owner/mode/name/symlink validation. The old recovery command is a cleanup-only compatibility alias. ProtectedStore no longer creates or validates those slots.
- The Debian 13/systemd integration seeds the legacy environment entries, journal and both legacy slots, restarts the actual installed service through ExecStartPre, verifies their removal, and verifies the Master HTTPS certificate and NATS identity slot remain. This upgrade regression is part of hosted disposable-systemd-container validation.

**Exact-head hosted validation — 2026-12-19**
- Agent PR validation [#50501330769](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50501330769) and push validation [#50501327014](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50501327014) passed on the Agent source/test revision `8f0bd4d`, including installer migration tests, repository-wide NATS-only guard, Go tests/vet, pinned-broker enrollment, Linux/Windows/macOS builds, Linux packaging, Windows process-tree checks and supply-chain validation.
- Server PR validation [#50502454735](https://github.com/gitarman94/Euryphos/actions/runs/50502454735) and push validation [#50502448431](https://github.com/gitarman94/Euryphos/actions/runs/50502448431) passed on Server head `6fe8527`; all Go validation, packaging, supply-chain, hybrid/composite OpenSSH, distro prerequisite and Debian 13/systemd integration jobs succeeded.
- Paired live-NATS Agent/certificate lifecycle integration [#50502454768](https://github.com/gitarman94/Euryphos/actions/runs/50502454768) passed with Server head `6fe8527` and exact Agent PR head `8f0bd4d`.
- Hosted Setup integration passed first install/readiness, verified hybrid/composite SSH, injected SSH-session loss and exact-host read-only recovery. The tests are explicitly limited to a privileged Debian 13/systemd container; they do not qualify a full VM/bare-metal host, SELinux Enforcing, owner-workstation trust, or actual reboot/recovery.

**Remaining release gates**
Independent Server maintainer review must proceed in dependency order (#190, then #192, then paired #194/#87); the installer operator runbook requires independent approval; owner-workstation trust import/removal, fingerprint verification and Setup restart/reconnect remain pending; full-system Debian 13/systemd VM or bare-metal acceptance with SELinux Enforcing and actual reboot/recovery remains open under #22; external Agent enrollment under #53 follows #22; CRL max-age and established-session response remain owner decisions under #107. Hosted CI does not satisfy those external gates. Keep #173 and both paired PRs open/draft until every review and acceptance criterion is recorded.


## Current dependency state

- Server main: `1fe400ef0c945fd66d00d23e394598c2abd5dd7f`.
- PR #190 (`pqc-gate0-implementation`): open/draft at head `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, based on main. Exact-head Go push [#50203381626](https://github.com/gitarman94/Euryphos/actions/runs/50203381626), PR [#50203390104](https://github.com/gitarman94/Euryphos/actions/runs/50203390104), paired NATS [#50203390218](https://github.com/gitarman94/Euryphos/actions/runs/50203390218) passed. Independent maintainer review remains pending.
- PR #192 (`p0a-installer-serialization`): open/draft, stacked on #190 at its exact base head `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`. The live PR #192 head is `d3d0e4510a9c0d06ae71681de00880dcc922bdae`; it is documentation-only relative to the last functional application/source-and-test change `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`. The fully validated exact-head checkpoint `25c82f061347655bda3810f18e0adc7331d200d7` remains an earlier source/test increment, not the live head.
- Exact-head push Go validation [#50480868400](https://github.com/gitarman94/Euryphos/actions/runs/50480868400) and PR Go validation [#50480872597](https://github.com/gitarman94/Euryphos/actions/runs/50480872597) both passed all 11 jobs on `25c82f0`. Paired live Agent/NATS integration [#50480872562](https://github.com/gitarman94/Euryphos/actions/runs/50480872562) also passed. Coverage includes Go tests/vet, supply-chain/SBOM/license/vulnerability checks, hybrid/composite OpenSSH, seven installer-lock images, clean-source Setup provenance, ML-DSA TLS/Chromium trust, Debian 13/systemd first-install/readiness, Setup-over-hybrid-SSH and injected SSH-loss/exact-host reconnect/read-only recovery. This remains hosted Debian 13/systemd-container evidence, not full-system VM/bare-metal or owner-workstation qualification.
- Retained PR #192 artifacts from run #50480872597: exact-head clean-source Setup test candidate [17307306960](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307306960), direct Debian installer [17306444924](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17306444924), Setup-over-hybrid-SSH [17307257299](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307257299), SSH-loss recovery [17307540296](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307540296), and supply-chain [17307350660](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307350660). The Setup artifact is unsigned/test-only, source-pinned to `25c82f0`, and its embedded Go VCS revision plus `vcs.modified=false` were independently checked.
- Neither Server PR has independent maintainer review. Both remain draft/open; CI is not reviewer approval or runbook authorization.
- Server issue [#22](https://github.com/gitarman94/Euryphos/issues/22) remains open for full-system Debian 13/systemd VM or bare-metal qualification with SELinux Enforcing, actual service identities/protected files, failure/rollback/interruption and real reboot/recovery. Hosted container CI is not a substitute. Agent enrollment [#53](https://github.com/gitarman94/Euryphos/issues/53) remains blocked behind #22.
- Agent main is `6a58339d77331c57901fc136202d8a5110735354`. Server's paired lifecycle workflow pin `1b9df1da2cb53c5b7c5364c900ab08d94a8e0cec` is eight commits behind / zero ahead; the complete delta changes only `docs/PROJECT_HANDOFF.md`, so the pinned Agent runtime remains code-equivalent to current main. Agent PR #86 is open/draft at documentation-synchronized head `2a2dc56cf3f559adfa4228a1b610ddd5a246bffb`; its handoff conflict is resolved and GitHub now reports it mergeable/clean. Exact-head PR/push CI is running on that documentation-only head. The last scanner source/test run [#50479757089](https://github.com/gitarman94/Euryphos-Agent/actions/runs/50479757089) fails closed on 11 scanner-tool license denials under unchanged DEC-086 (10 MPL-2.0 and `howett.net/plist@v1.0.1`, BSD-2-Clause-Views); project deps 29/29 and govulncheck 6/6 pass. Do not add license exceptions or ignores without owner disposition.

## Runnable Setup test candidate

Current clean-source Setup test candidate: GitHub Actions artifact [17307306960](https://github.com/gitarman94/Euryphos/actions/runs/50480872597/artifacts/17307306960), produced by exact-head PR validation [#50480872597](https://github.com/gitarman94/Euryphos/actions/runs/50480872597).

- Archive SHA-256: `322b7acdf56ea15764121e5e3791dce0a2761b4965e04983eb906adf3e716485`.
- Internal `SHA256SUMS` SHA-256: `438f56957177f9149f987199b25ab50eaa7a0e27b15dbdbafc17270beb51a0b2`.
- Embedded source/installer commit and Go VCS revision: `25c82f061347655bda3810f18e0adc7331d200d7`. `BUILD-INFO.txt` confirms the exact source revision, clean build tree, and event-tree verification. All three platforms report `vcs.modified=false`.
- Binary SHA-256 values independently verified against `SHA256SUMS`: Linux amd64 `2f06cb74b62b87b0374dbb01ad260b2214880bdc8d3585c963e293fd34865c84`; Windows amd64 `781fc71ba57ea766e44173de4fffed00a093081ceace221bb3bdfe5dd510f81c`; macOS arm64 `afdcf763c27cdfd57ff3e8255bfc9fed8070ba5889a3fef70ea93ec23a8a0c1c`.
- File inspection confirms ELF x86-64, PE32+ x86-64 and Mach-O arm64. Linux `-h` exits successfully. Go 1.27.5.
- Linux amd64 is a native CI build; Windows amd64 and macOS arm64 are cross-compiled only, not native runtime-qualified. ML-DSA TLS/Chromium trust lifecycle passed.
- Exact-head PR [#50480872597](https://github.com/gitarman94/Euryphos/actions/runs/50480872597), push [#50480868400](https://github.com/gitarman94/Euryphos/actions/runs/50480868400) and paired live NATS [#50480872562](https://github.com/gitarman94/Euryphos/actions/runs/50480872562) all passed. Hosted Debian 13/systemd direct install/readiness, Setup-over-hybrid/composite SSH, and induced SSH-loss/exact-host reconnect/read-only recovery passed.

Unsigned disposable test candidate only, not signed release, production approval, owner-workstation acceptance or full-system host acceptance. Its application code is functionally the `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732` source/test increment; `0132e92` adds CI/workflow-only commits. Prior-chat candidate remains preserved separately as artifacts [17305826144](https://github.com/gitarman94/Euryphos/actions/runs/50477020248/artifacts/17305826144) and [17305391537](https://github.com/gitarman94/Euryphos/actions/runs/50476974214/artifacts/17305391537). Their original bytes/checksums remain unchanged, but older candidate Go metadata reports `vcs.modified=true`; see the candidate archive register.

## Next action

Obtain an independent Server maintainer review of #190 at `9e8b94aede6ee5c2eb8b17d5fc7f2fa874cd22c7`, then #192 at the live branch head shown by GitHub. The live PR #192 branch head is `d3d0e4510a9c0d06ae71681de00880dcc922bdae` (documentation-only); the last functional source/test change is `449cfe8d5fd4099b75db7f7dfcd8dbaf03c61732`. Review #190 first, then the entire #192 diff including installer/PKI/recovery and CI provenance. Green CI is not independent review.

After review, follow the backlog in order: explicit runbook approval, owner-workstation trust import/removal and Setup restart/reconnect, full-system issue #22, then Agent enrollment #53. Container CI clears none of the owner-workstation/full-system gates.

## Architecture constraints to retain

- Current selectable deployment is Master + local SQLite + mandatory co-located NATS. Do not expose remote database/broker, multiple NATS, multi-Master or HA choices yet.
- Agent management is outbound per-device NATS WSS/TLS TCP 443. No Agent HTTPS fallback. Agents never use SSH.
- SSH is only workstation Setup → Server infrastructure installation/maintenance. Require hybrid ML-KEM/X25519 KEX and composite ML-DSA/Ed25519 host/user signatures; reject classical-only negotiation.
- Require TLS 1.3 with approved standardized hybrid key establishment on every Euryphos TLS leg, including private links. No downgrade or unapproved MITM/termination.
- TCP4 preferred; NATS WSS on dedicated ingress IPv4/TCP 443. Master and NATS share port 443 only on distinct local IPs.
- Private keys stay on destination hosts. No live CA/device/NKEY/JWT/XKey identity migration without explicit interoperability and rollback evidence.
- Agent Linux service runs as root and Windows service as SYSTEM; Agent operational data is encrypted locally.
- Do not execute Policy snapshots until the owner approves language, triggers, execution identity, conflicts, signing and rollback semantics.
- No unsupported production, FIPS, NIST, FedRAMP, CNSA 2.0 or million-endpoint capacity claim.

## Where to continue

- [AGENTS.md](../AGENTS.md): mandatory session continuity and delivery rules.
- [Implementation Backlog](IMPLEMENTATION_BACKLOG.md): pending actions only, ordered by dependency.
- [Installer Runbook](INSTALLER_OPERATOR_RUNBOOK.md): workstation/host procedure; DRAFT pending independent approval.
- [Cryptographic Transport Profile](CRYPTO_TRANSPORT_PROFILE.md): exact algorithm/trust policy.
- Issues #22, #53, #107, #108, #171, #173, #182 and #183 contain their owning acceptance criteria.

At the end of each increment, verify live GitHub state, remove completed tasks from the backlog, update the owning issue/PR with evidence, and leave this handoff with one precise next action.