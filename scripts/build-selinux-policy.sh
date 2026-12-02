#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
[[ $# -eq 1 ]] || { echo "Usage: build-selinux-policy.sh <output-policy.pp>" >&2; exit 2; }
OUTPUT="$1"
[[ -n "$OUTPUT" && ! -e "$OUTPUT" && ! -L "$OUTPUT" ]] || { echo "Refusing to overwrite an existing policy output." >&2; exit 1; }
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)"
REPO_ROOT="$(cd -- "${SCRIPT_DIR}/.." && pwd -P)"
POLICY_SOURCE="${REPO_ROOT}/deploy/selinux"
for command_name in make; do command -v "$command_name" >/dev/null 2>&1 || { echo "SELinux policy build tool missing: $command_name" >&2; exit 1; }; done
[[ -f "${POLICY_SOURCE}/euryphos.te" && -f "${POLICY_SOURCE}/euryphos.fc" ]] || { echo "Euryphos SELinux policy source is incomplete." >&2; exit 1; }
[[ -f /usr/share/selinux/devel/Makefile ]] || { echo "SELinux policy development Makefile is unavailable." >&2; exit 1; }
WORK_DIR="$(mktemp -d)"
trap 'rm -rf -- "$WORK_DIR"' EXIT
install -m 0644 "${POLICY_SOURCE}/euryphos.te" "${POLICY_SOURCE}/euryphos.fc" "$WORK_DIR/"
(
  cd "$WORK_DIR"
  make -f /usr/share/selinux/devel/Makefile euryphos.pp
)
[[ -s "$WORK_DIR/euryphos.pp" ]] || { echo "SELinux policy compilation did not produce a module." >&2; exit 1; }
mkdir -p -- "$(dirname -- "$OUTPUT")"
install -m 0644 "$WORK_DIR/euryphos.pp" "$OUTPUT"
echo "Compiled Euryphos SELinux policy module: $OUTPUT"
