#!/usr/bin/env bash
set -Eeuo pipefail

if (( EUID != 0 )); then
  echo "Run this input-validation regression harness as root (CI invokes it through sudo)." >&2
  exit 2
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
COLLECTOR="$ROOT/scripts/qualify-pqc-gate0-debian13.sh"
WORK="$(mktemp -d)"
trap 'rm -rf -- "$WORK"' EXIT
CA_FILE="$WORK/ca-bundle.pem"
: >"$CA_FILE"
chmod 0644 "$CA_FILE"

fail() { echo "FAIL: $*" >&2; exit 1; }
pass() { echo "PASS: $*"; }

run_invalid_case() {
  local name="$1" expected="$2"
  shift 2
  local output="$WORK/evidence-$name"
  local log="$WORK/$name.log"
  local rc
  if env \
    EURYPHOS_QUALIFICATION_OUT="$output" \
    EURYPHOS_NATS_INGRESS_IP=192.0.2.10 \
    EURYPHOS_NATS_DNS=nats.example.com \
    EURYPHOS_NATS_CA_FILE="$CA_FILE" \
    EURYPHOS_NATS_SPIFFE_URI=spiffe://euryphos/deployment/node/nats \
    "$@" bash "$COLLECTOR" >"$log" 2>&1; then
    rc=0
  else
    rc=$?
  fi
  [[ "$rc" == 2 ]] || { cat "$log" >&2; fail "$name did not reject invalid input with exit 2 (got $rc)"; }
  grep -Fq "$expected" "$log" || { cat "$log" >&2; fail "$name did not emit expected diagnostic: $expected"; }
  pass "$name rejected before host qualification"
}

run_invalid_case invalid-ip 'EURYPHOS_NATS_INGRESS_IP must be a non-loopback IPv4 literal' EURYPHOS_NATS_INGRESS_IP=256.0.2.10
run_invalid_case loopback-ip 'EURYPHOS_NATS_INGRESS_IP must be a non-loopback IPv4 literal' EURYPHOS_NATS_INGRESS_IP=127.0.0.1
run_invalid_case malformed-dns 'EURYPHOS_NATS_DNS must be a lowercase DNS name' EURYPHOS_NATS_DNS=bad..example
run_invalid_case uppercase-dns 'EURYPHOS_NATS_DNS must be a lowercase DNS name' EURYPHOS_NATS_DNS=NATS.example.com
run_invalid_case wrong-spiffe-service 'EURYPHOS_NATS_SPIFFE_URI must identify the NATS service' EURYPHOS_NATS_SPIFFE_URI=spiffe://euryphos/deployment/node/agent
run_invalid_case invalid-spiffe-identifier 'EURYPHOS_NATS_SPIFFE_URI must identify the NATS service' EURYPHOS_NATS_SPIFFE_URI=spiffe://euryphos/deploy../node/nats

chmod 0664 "$CA_FILE"
run_invalid_case writable-ca 'EURYPHOS_NATS_CA_FILE must not be group- or world-writable'
chmod 0644 "$CA_FILE"
ln -s "$CA_FILE" "$WORK/ca-link.pem"
run_invalid_case symlink-ca 'EURYPHOS_NATS_CA_FILE must name a readable, non-symlink PEM trust bundle' EURYPHOS_NATS_CA_FILE=$WORK/ca-link.pem

mkdir "$WORK/evidence-target"
ln -s "$WORK/evidence-target" "$WORK/evidence-link"
OUTPUT_LOG="$WORK/symlink-output.log"
if env \
  EURYPHOS_QUALIFICATION_OUT="$WORK/evidence-link" \
  EURYPHOS_NATS_INGRESS_IP=192.0.2.10 \
  EURYPHOS_NATS_DNS=nats.example.com \
  EURYPHOS_NATS_CA_FILE="$CA_FILE" \
  EURYPHOS_NATS_SPIFFE_URI=spiffe://euryphos/deployment/node/nats \
  bash "$COLLECTOR" >"$OUTPUT_LOG" 2>&1; then
  fail "symlinked evidence output directory was accepted"
else
  rc=$?
  [[ "$rc" == 2 ]] || { cat "$OUTPUT_LOG" >&2; fail "symlinked output returned $rc, expected 2"; }
fi
grep -Fq 'Evidence output directory must not be a symlink' "$OUTPUT_LOG" || { cat "$OUTPUT_LOG" >&2; fail "symlinked output diagnostic missing"; }
pass "symlinked evidence output rejected before collection"

echo "All Gate 0 collector input-validation regressions passed."
