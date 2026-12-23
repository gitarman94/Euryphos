#!/usr/bin/env bash
# Exact-source test execution only; not host, review or policy acceptance.
set -Eeuo pipefail
umask 022
ROOT="$(pwd -P)"
agent="${EURYPHOS_CANDIDATE_SOURCE:?}"
[[ "$(uname -s)/$(uname -m)" == Linux/x86_64 ]]
[[ "$(go version)" == 'go version go1.27.5 linux/amd64' ]]
[[ "$(git -C "$agent" rev-parse HEAD)" == "${EURYPHOS_CANDIDATE_SHA:?}" ]]
export GOFLAGS=-mod=readonly GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0
export GOOS=linux GOARCH=amd64
EVIDENCE="$(mktemp -d "${RUNNER_TEMP:?}/crl-consumers.XXXXXXXX")"
export EVIDENCE
source scripts/diagnostics/record-command.sh
printf 'name\tstartedUTC\tendedUTC\texit\touterSeconds\tdeadline\n' > "$EVIDENCE/results.tsv"
failed=0
run_check() { if record_command "$@"; then :; else failed=1; fi; }
finish() {
  local status=$?
  trap - EXIT
  [[ "$failed" == 0 ]] || status=1
  for repo in "$ROOT" "$agent"; do
    git -C "$repo" diff --exit-code || status=1
  done
  grep -H -E -- '--- (SKIP|FAIL|PASS):' "$EVIDENCE/"*.stdout > "$EVIDENCE/test-events.txt" || true
  printf 'Exit: %s\nTEST ONLY: no merge, policy acceptance, host qualification or release.\n' "$status" > "$EVIDENCE/RESULT.txt"
  (cd "$EVIDENCE" && find . -type f ! -name EVIDENCE.sha256 -print0 | sort -z | xargs -0 sha256sum > EVIDENCE.sha256)
  cat "$EVIDENCE/RESULT.txt"
  exit "$status"
}
trap finish EXIT
{
  date -u +%Y-%m-%dT%H:%M:%SZ
  printf 'Server: '; git rev-parse HEAD
  printf 'Agent: '; git -C "$agent" rev-parse HEAD
  uname -a; go version; go env GOFLAGS GOWORK GOTOOLCHAIN GOSUMDB
} > "$EVIDENCE/environment.txt"
git ls-files -z | xargs -0 sha256sum > "$EVIDENCE/server-source.sha256"
(cd "$agent" && git ls-files -z | xargs -0 sha256sum) > "$EVIDENCE/agent-source.sha256"
run_check natsclient "$ROOT" 300 go test ./internal/natsclient -count=10 -timeout=4m -v
run_check protected-crl "$ROOT" 600 go test ./internal/pki -run 'TestProtectedStore.*CRL' -count=10 -timeout=5m -v
for name in TestProtectedStoreStoresAndAtomicallyReplacesCRL TestProtectedStoreRejectsInvalidAndSymlinkedCRL TestProtectedStoreSerializesConcurrentCRLReplacement TestProtectedStoreRejectsSymlinkedCRLLockFile TestProtectedStoreCRLWriteLockRemainsExclusiveUntilClosed TestProtectedStoreCRLWriteLockRejectsUnsafeFilesWithoutMutation; do
  [[ "$(grep -c "^--- PASS: $name (" "$EVIDENCE/protected-crl.stdout" || true)" == 10 ]] || failed=1
done
run_check server-crl "$ROOT" 300 go test ./cmd/euryphos-server -run 'TestValidatePresentedNATSMasterCertificateFailsClosedForInvalidCRL|TestAuthenticateNATSMasterUsesProtectedCurrentCRL|TestAuthenticateNATSDeviceFailsClosedForInvalidCRLMaterial' -count=10 -timeout=4m -v
run_check agent-crl "$agent" 300 go test ./cmd/euryphos-agent -run '^TestAgentNATSTLSFailsClosedForInvalidCRL$' -count=10 -timeout=4m -v
for spec in 'natsclient:TestNewTLSConfigFailsClosedForInvalidCRLAtEveryNATSCaller' 'server-crl:TestValidatePresentedNATSMasterCertificateFailsClosedForInvalidCRL' 'server-crl:TestAuthenticateNATSMasterUsesProtectedCurrentCRL' 'server-crl:TestAuthenticateNATSDeviceFailsClosedForInvalidCRLMaterial' 'agent-crl:TestAgentNATSTLSFailsClosedForInvalidCRL'; do
  file="${spec%%:*}"; name="${spec#*:}"
  [[ "$(grep -c "^--- PASS: $name (" "$EVIDENCE/$file.stdout" || true)" == 10 ]] || failed=1
done
run_check server-focused "$ROOT" 600 go test ./cmd/euryphos-server -run 'Test.*(NATS|CRL)' -count=1 -timeout=5m -v
run_check agent-focused "$agent" 600 go test ./cmd/euryphos-agent -run 'Test.*(NATS|CRL)' -count=1 -timeout=5m -v
run_check server-full "$ROOT" 900 go test ./... -count=1 -timeout=5m -v
run_check agent-full "$agent" 900 go test ./... -count=1 -timeout=5m -v
run_check server-vet "$ROOT" 600 go vet ./...
run_check agent-vet "$agent" 600 go vet ./...
nats_dir="$EVIDENCE/nats"
mkdir "$nats_dir"
archive="$nats_dir/nats-server-v2.15.3-linux-amd64.tar.gz"
record_command nats-download "$ROOT" 180 curl --fail --location --retry 3 --silent --show-error https://github.com/nats-io/nats-server/releases/download/v2.15.3/nats-server-v2.15.3-linux-amd64.tar.gz -o "$archive"
printf '%s  %s\n' 32e18c1e78d7ef4f86e483070eef3abb2647c3d4d67e29668077c7ad81da0797 "$archive" | sha256sum --check - > "$EVIDENCE/nats-check.txt"
tar -xzf "$archive" -C "$nats_dir"
export EURYPHOS_NATS_SERVER_BIN="$nats_dir/nats-server-v2.15.3-linux-amd64/nats-server"
"$EURYPHOS_NATS_SERVER_BIN" --version | tee "$EVIDENCE/nats-version.txt"
grep -Fxq 'nats-server: v2.15.3' "$EVIDENCE/nats-version.txt"
package="$EVIDENCE/package"
mkdir -p "$package/bin" "$package/scripts" "$package/deploy" "$EVIDENCE/unpacked"
record_command agent-build "$agent" 600 go build -trimpath -o "$package/bin/euryphos-agent" ./cmd/euryphos-agent
cp "$agent/README.md" "$agent/LICENSE" "$package/"
cp "$agent/scripts/install.sh" "$package/scripts/"
cp "$agent/deploy/euryphos-agent.service" "$package/deploy/"
{
  printf 'TEST CANDIDATE ONLY - NOT POLICY ACCEPTED - NOT A RELEASE\nAgent: %s\nServer: %s\nPlatform: linux/amd64\nWorkflow: %s/actions/runs/%s\n' "$EURYPHOS_CANDIDATE_SHA" "$(git rev-parse HEAD)" "${GITHUB_SERVER_URL}/${GITHUB_REPOSITORY}" "$GITHUB_RUN_ID"
  go version; go version -m "$package/bin/euryphos-agent"
} > "$package/BUILD-INFO.txt"
(cd "$package" && find . -type f ! -name SHA256SUMS -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS)
tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -czf "$EVIDENCE/euryphos-agent-${EURYPHOS_CANDIDATE_SHA}-linux-amd64.tar.gz" -C "$package" .
sha256sum "$EVIDENCE/"*.tar.gz > "$EVIDENCE/CANDIDATE.sha256"
tar -xzf "$EVIDENCE/"euryphos-agent-*.tar.gz -C "$EVIDENCE/unpacked"
(cd "$EVIDENCE/unpacked" && sha256sum --check SHA256SUMS)
export EURYPHOS_AGENT_BIN="$EVIDENCE/unpacked/bin/euryphos-agent"
run_check agent-live "$agent" 600 go test ./cmd/euryphos-agent -run '^TestAgent(NATSBootstrapEnrollmentAgainstPinnedServer|ForceCancelResultReplaysLocalTombstoneOverPinnedNATS)$' -count=1 -timeout=5m -v
run_check server-live "$ROOT" 900 go test ./cmd/euryphos-server -run '^TestNATS(BootstrapEndToEndWithAgentBinary|DeviceCertificateRotationControlRequestReply)$' -count=1 -timeout=10m -v
for name in TestAgentNATSBootstrapEnrollmentAgainstPinnedServer TestAgentForceCancelResultReplaysLocalTombstoneOverPinnedNATS; do grep -q "^--- PASS: $name (" "$EVIDENCE/agent-live.stdout" || failed=1; done
for name in TestNATSBootstrapEndToEndWithAgentBinary TestNATSDeviceCertificateRotationControlRequestReply; do grep -q "^--- PASS: $name (" "$EVIDENCE/server-live.stdout" || failed=1; done
grep -Eq '^[[:space:]]*--- PASS: TestNATSBootstrapEndToEndWithAgentBinary/RevokedMasterNewSession \\(' "$EVIDENCE/server-live.stdout" || failed=1
if grep -q -- '--- SKIP:' "$EVIDENCE/agent-live.stdout" "$EVIDENCE/server-live.stdout" "$EVIDENCE/server-crl.stdout" "$EVIDENCE/agent-crl.stdout" "$EVIDENCE/protected-crl.stdout"; then failed=1; fi
(cd "$ROOT" && sha256sum --check "$EVIDENCE/server-source.sha256") > "$EVIDENCE/server-integrity-after.txt"
(cd "$agent" && sha256sum --check "$EVIDENCE/agent-source.sha256") > "$EVIDENCE/agent-integrity-after.txt"