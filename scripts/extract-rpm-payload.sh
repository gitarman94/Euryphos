#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
[[ $# -eq 4 ]] || { echo "Usage: extract-rpm-payload.sh <rpm> <empty-destination> <exact-version> <amd64|arm64>" >&2; exit 2; }
RPM_FILE="$1"; DEST_DIR="$2"; EXPECTED_VERSION="$3"; ARCH="$4"
case "$ARCH" in amd64) EXPECTED_ARCH=x86_64 ;; arm64) EXPECTED_ARCH=aarch64 ;; *) echo "Unsupported RPM architecture: $ARCH" >&2; exit 2 ;; esac
if [[ "$EXPECTED_VERSION" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]]; then
  EXPECTED_RPM_VERSION="${BASH_REMATCH[1]}.${BASH_REMATCH[2]}.${BASH_REMATCH[3]}"
elif [[ "$EXPECTED_VERSION" =~ ^main-[[:xdigit:]]{12}$ ]]; then EXPECTED_RPM_VERSION=0
else echo "Unsupported expected payload version: $EXPECTED_VERSION" >&2; exit 2; fi

[[ -f "$RPM_FILE" && ! -L "$RPM_FILE" ]] || { echo "RPM input is missing or unsafe." >&2; exit 1; }
[[ -d "$DEST_DIR" && ! -L "$DEST_DIR" ]] || { echo "Destination must be an existing, non-symlink directory." >&2; exit 1; }
[[ -z "$(find "$DEST_DIR" -mindepth 1 -maxdepth 1 -print -quit)" ]] || { echo "Destination directory must be empty." >&2; exit 1; }
for command_name in rpm rpm2cpio cpio sha256sum; do command -v "$command_name" >/dev/null 2>&1 || { echo "Required extraction tool not found: $command_name" >&2; exit 1; }; done

header="$(rpm -qp --qf '%{NAME}\n%{VERSION}\n%{RELEASE}\n%{ARCH}\n%{FILEDIGESTALGO}\n' "$RPM_FILE")"
mapfile -t header_fields <<< "$header"
[[ ${#header_fields[@]} -eq 5 ]] || { echo "RPM header is incomplete." >&2; exit 1; }
[[ "${header_fields[0]}" == euryphos && "${header_fields[1]}" == "$EXPECTED_RPM_VERSION" && "${header_fields[2]}" == 1 && "${header_fields[3]}" == "$EXPECTED_ARCH" && "${header_fields[4]}" == 8 ]] || { echo "RPM header name/version/release/architecture/digest algorithm is invalid." >&2; exit 1; }

scripts_output="$(rpm -qp --scripts "$RPM_FILE")" || { echo "Could not inspect RPM scriptlets." >&2; exit 1; }
trigger_output="$(rpm -qp --triggerscripts "$RPM_FILE")" || { echo "Could not inspect RPM trigger scripts." >&2; exit 1; }
[[ -z "$scripts_output" && -z "$trigger_output" ]] || { echo "RPM contains scriptlets or trigger scripts; refusing extraction." >&2; exit 1; }

declare -A expected_file_mode=(
  [usr/lib/euryphos/euryphos-server]=100755
  [usr/lib/euryphos/euryphos-pki]=100755
  [usr/lib/systemd/system/euryphos.service]=100644
  [usr/lib/systemd/system/euryphos-nats.service]=100644
  [usr/share/euryphos/LICENSE]=100644
  [usr/share/euryphos/VERSION]=100644
  [usr/share/euryphos/selinux/euryphos.pp]=100644
)
declare -A expected_dir_mode=(
  [usr/lib/euryphos]=40755
  [usr/lib/systemd/system]=40755
  [usr/share/euryphos]=40755
  [usr/share/euryphos/selinux]=40755
)
declare -A file_digest=() file_size=() metadata_seen=()
metadata="$(rpm -qp --qf '[%{FILENAMES}|%{LONGFILESIZES}|%{FILEDIGESTS}|%{FILEMODES}|%{FILEUSERNAME}|%{FILEGROUPNAME}\n]' "$RPM_FILE")" || { echo "Could not inspect RPM file metadata." >&2; exit 1; }
metadata_count=0; total_bytes=0
while IFS='|' read -r path size digest mode owner group; do
  [[ -n "$path" ]] || continue
  metadata_count=$((metadata_count + 1))
  [[ "$path" == /* && "$path" != *"/../"* && "$path" != *"/./"* ]] || { echo "Unsafe RPM file path: $path" >&2; exit 1; }
  canonical="${path#/}"
  [[ -z "${metadata_seen[$canonical]+x}" ]] || { echo "Duplicate RPM file entry: $path" >&2; exit 1; }
  metadata_seen["$canonical"]=1
  [[ "$mode" =~ ^[0-9]+$ ]] || { echo "Invalid RPM file mode metadata: $path (mode=$mode)" >&2; exit 1; }
  mode_octal="$(printf '%o' "$((10#$mode))")"
  if [[ -n "${expected_file_mode[$canonical]+x}" ]]; then
    [[ "$owner" == root && "$group" == root && "$size" =~ ^[0-9]+$ ]] ||
      { echo "Invalid RPM file ownership or size metadata: $path (owner=$owner group=$group size=$size)" >&2; exit 1; }
    [[ "$mode_octal" == "${expected_file_mode[$canonical]}" && "$digest" =~ ^[[:xdigit:]]{64}$ ]] ||
      { echo "Invalid RPM file mode or SHA-256 metadata: $path" >&2; exit 1; }
    (( size > 0 && size <= 150000000 )) || { echo "RPM file size outside allowed range: $path" >&2; exit 1; }
    total_bytes=$((total_bytes + size)); file_digest["$canonical"]="${digest,,}"; file_size["$canonical"]="$size"
  elif [[ -n "${expected_dir_mode[$canonical]+x}" ]]; then
    [[ ( "$owner" == root && "$group" == root ) || ( "$owner" == "(none)" && "$group" == "(none)" ) ]] ||
      { echo "Invalid RPM directory ownership metadata: $path (owner=$owner group=$group)" >&2; exit 1; }
    [[ ( -z "$size" || "$size" == 0 || "$size" == "(none)" ) && ( "$digest" == "(none)" || -z "$digest" ) && "$mode_octal" == "${expected_dir_mode[$canonical]}" ]] ||
      { echo "Invalid RPM directory size, digest or mode metadata: $path (size=$size digest=$digest mode=$mode_octal)" >&2; exit 1; }
  else echo "Unexpected RPM payload path: $path" >&2; exit 1; fi
done <<< "$metadata"
[[ "$metadata_count" -eq 11 && ${#file_digest[@]} -eq 7 ]] || { echo "RPM must contain exactly seven files and four directory entries." >&2; exit 1; }
(( total_bytes <= 200000000 )) || { echo "RPM payload exceeds the 200 MB extraction bound." >&2; exit 1; }

WORK_DIR="$(mktemp -d)"
trap 'rm -rf -- "$WORK_DIR"' EXIT
CPIO_FILE="$WORK_DIR/payload.cpio"; cpio_listing="$WORK_DIR/cpio.list"
rpm2cpio "$RPM_FILE" > "$CPIO_FILE" || { echo "Could not decode RPM CPIO payload." >&2; exit 1; }
cpio -itv --quiet -F "$CPIO_FILE" > "$cpio_listing" || { echo "Could not inspect RPM CPIO members." >&2; exit 1; }
declare -A cpio_member=() cpio_seen=()
while IFS= read -r entry; do
  [[ -n "$entry" ]] || continue
  raw_member="${entry##* }"; member="${raw_member#./}"; member="${member%/}"
  [[ -n "$member" ]] || member=.
  kind="${entry:0:1}"
  [[ -z "${cpio_seen[$member]+x}" ]] || { echo "Duplicate RPM CPIO member: $member" >&2; exit 1; }
  cpio_seen["$member"]=1
  if [[ -n "${expected_file_mode[$member]+x}" ]]; then
    [[ "$kind" == "-" ]] || { echo "RPM CPIO payload member is not a regular file: $member" >&2; exit 1; }
    cpio_member["$member"]="$raw_member"
  elif [[ -n "${expected_dir_mode[$member]+x}" || "$member" == . || "$member" == usr || "$member" == usr/lib || "$member" == usr/share || "$member" == usr/lib/systemd || "$member" == usr/share/euryphos/selinux ]]; then
    [[ "$kind" == d ]] || { echo "RPM CPIO directory member has unsafe type: $member" >&2; exit 1; }
  else echo "Unexpected RPM CPIO member: $member" >&2; exit 1; fi
done < "$cpio_listing"

declare -A output_name=(
  [usr/lib/euryphos/euryphos-server]=euryphos-server
  [usr/lib/euryphos/euryphos-pki]=euryphos-pki
  [usr/lib/systemd/system/euryphos.service]=euryphos.service
  [usr/lib/systemd/system/euryphos-nats.service]=euryphos-nats.service
  [usr/share/euryphos/LICENSE]=LICENSE
  [usr/share/euryphos/VERSION]=VERSION
  [usr/share/euryphos/selinux/euryphos.pp]=euryphos-selinux.pp
)
for path in "${!output_name[@]}"; do
  [[ -n "${cpio_member[$path]+x}" ]] || { echo "RPM CPIO is missing required member: $path" >&2; exit 1; }
  output="$DEST_DIR/${output_name[$path]}"; member="${cpio_member[$path]}"
  cpio -i --to-stdout --quiet --no-absolute-filenames -F "$CPIO_FILE" "$member" > "$output" || { echo "Could not extract RPM member: $path" >&2; exit 1; }
  [[ -f "$output" && ! -L "$output" ]] || { echo "Extracted member is not a regular file: $path" >&2; exit 1; }
  [[ "$(wc -c < "$output" | tr -d ' ')" == "${file_size[$path]}" ]] || { echo "Extracted size mismatch: $path" >&2; exit 1; }
  [[ "$(sha256sum "$output" | awk '{print $1}')" == "${file_digest[$path]}" ]] || { echo "Extracted digest mismatch: $path" >&2; exit 1; }
done
[[ "$(cat "$DEST_DIR/VERSION")" == "$EXPECTED_VERSION" ]] || { echo "Embedded VERSION does not match the exact release tag." >&2; exit 1; }
chmod 0755 "$DEST_DIR/euryphos-server" "$DEST_DIR/euryphos-pki"
chmod 0644 "$DEST_DIR/euryphos.service" "$DEST_DIR/euryphos-nats.service" "$DEST_DIR/LICENSE" "$DEST_DIR/VERSION" "$DEST_DIR/euryphos-selinux.pp"
echo "Verified and extracted scriptless Euryphos RPM payload ($EXPECTED_ARCH) into $DEST_DIR"
