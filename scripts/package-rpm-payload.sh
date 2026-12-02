#!/usr/bin/env bash
set -Eeuo pipefail
umask 077
[[ $# -eq 4 ]] || { echo "Usage: package-rpm-payload.sh <exact-version> <payload-dir> <output-rpm> <amd64|arm64>" >&2; exit 2; }
VERSION="$1"; PAYLOAD_DIR="$2"; OUTPUT_RPM="$3"; ARCH="$4"
case "$ARCH" in amd64) RPM_ARCH=x86_64 ;; arm64) RPM_ARCH=aarch64 ;; *) echo "Unsupported RPM architecture: $ARCH" >&2; exit 2 ;; esac
if [[ "$VERSION" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9]*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$ ]]; then
  RPM_VERSION="${BASH_REMATCH[1]}.${BASH_REMATCH[2]}.${BASH_REMATCH[3]}"
elif [[ "$VERSION" =~ ^main-[[:xdigit:]]{12}$ ]]; then
  RPM_VERSION=0
else
  echo "Unsupported package version: $VERSION" >&2; exit 2
fi
[[ -d "$PAYLOAD_DIR" && ! -L "$PAYLOAD_DIR" ]] || { echo "Payload directory is missing or unsafe." >&2; exit 1; }
[[ -n "$OUTPUT_RPM" && ! -e "$OUTPUT_RPM" && ! -L "$OUTPUT_RPM" ]] || { echo "Refusing to overwrite an existing RPM output." >&2; exit 1; }
mkdir -p -- "$(dirname -- "$OUTPUT_RPM")"
for file in euryphos-server euryphos-pki euryphos.service euryphos-nats.service LICENSE VERSION euryphos-selinux.pp; do
  [[ -f "$PAYLOAD_DIR/$file" && ! -L "$PAYLOAD_DIR/$file" ]] || { echo "Missing regular payload file: $file" >&2; exit 1; }
done
[[ -x "$PAYLOAD_DIR/euryphos-server" && -x "$PAYLOAD_DIR/euryphos-pki" ]] || { echo "Payload binaries must be executable." >&2; exit 1; }
[[ "$(cat "$PAYLOAD_DIR/VERSION")" == "$VERSION" ]] || { echo "Payload VERSION does not match requested version." >&2; exit 1; }
for command_name in rpmbuild rpm; do command -v "$command_name" >/dev/null 2>&1 || { echo "Required RPM build tool not found: $command_name" >&2; exit 1; }; done

WORK_DIR="$(mktemp -d)"
trap 'rm -rf -- "$WORK_DIR"' EXIT
TOPDIR="$WORK_DIR/rpmbuild"
mkdir -p "$TOPDIR"/{BUILD,BUILDROOT,RPMS,SOURCES,SPECS,SRPMS}
SPEC="$TOPDIR/SPECS/euryphos.spec"
cat > "$SPEC" <<'SPEC'
Name: euryphos
Version: @RPM_VERSION@
Release: 1
Summary: Euryphos server application transport payload
License: See-LICENSE
# Output architecture is supplied by rpmbuild --target; BuildArch would reject cross-target staging.
AutoReqProv: no

%description
Scriptless transport package for verified Euryphos release staging.
This package is inspected and extracted by the Euryphos installer.
It is not installed into the host RPM database.

%prep
%build
%install
rm -rf %{buildroot}
install -d -m 0755 %{buildroot}/usr/lib/euryphos
install -d -m 0755 %{buildroot}/usr/lib/systemd/system
install -d -m 0755 %{buildroot}/usr/share/euryphos
install -d -m 0755 %{buildroot}/usr/share/euryphos/selinux
install -m 0755 "%{_payload_dir}/euryphos-server" "%{buildroot}/usr/lib/euryphos/euryphos-server"
install -m 0755 "%{_payload_dir}/euryphos-pki" "%{buildroot}/usr/lib/euryphos/euryphos-pki"
install -m 0644 "%{_payload_dir}/euryphos.service" "%{buildroot}/usr/lib/systemd/system/euryphos.service"
install -m 0644 "%{_payload_dir}/euryphos-nats.service" "%{buildroot}/usr/lib/systemd/system/euryphos-nats.service"
install -m 0644 "%{_payload_dir}/LICENSE" "%{buildroot}/usr/share/euryphos/LICENSE"
install -m 0644 "%{_payload_dir}/VERSION" "%{buildroot}/usr/share/euryphos/VERSION"
install -m 0644 "%{_payload_dir}/euryphos-selinux.pp" "%{buildroot}/usr/share/euryphos/selinux/euryphos.pp"

%files
%dir %attr(0755,root,root) /usr/lib/euryphos
%dir %attr(0755,root,root) /usr/lib/systemd/system
%dir %attr(0755,root,root) /usr/share/euryphos
%dir %attr(0755,root,root) /usr/share/euryphos/selinux
%attr(0755,root,root) /usr/lib/euryphos/euryphos-server
%attr(0755,root,root) /usr/lib/euryphos/euryphos-pki
%attr(0644,root,root) /usr/lib/systemd/system/euryphos.service
%attr(0644,root,root) /usr/lib/systemd/system/euryphos-nats.service
%attr(0644,root,root) /usr/share/euryphos/LICENSE
%attr(0644,root,root) /usr/share/euryphos/VERSION
%attr(0644,root,root) /usr/share/euryphos/selinux/euryphos.pp
SPEC
sed -i "s/@RPM_VERSION@/$RPM_VERSION/g; s/@RPM_ARCH@/$RPM_ARCH/g" "$SPEC"
# This is a transport RPM, not a compiler package: preserve prebuilt Go binaries byte-for-byte.
rpmbuild -bb --target "$RPM_ARCH-redhat-linux" \
  --define "_topdir $TOPDIR" \
  --define "_payload_dir $PAYLOAD_DIR" \
  --define "__os_install_post %{nil}" \
  "$SPEC"
mapfile -t built_rpms < <(find "$TOPDIR/RPMS" -type f -name '*.rpm' -print)
[[ ${#built_rpms[@]} -eq 1 ]] || { echo "Expected exactly one generated RPM." >&2; exit 1; }
built="${built_rpms[0]}"
header="$(rpm -qp --qf '%{NAME}|%{VERSION}|%{RELEASE}|%{ARCH}|%{FILEDIGESTALGO}' "$built")"
IFS='|' read -r name version release arch digest_algo <<< "$header"
[[ "$name" == euryphos && "$version" == "$RPM_VERSION" && "$release" == 1 && "$arch" == "$RPM_ARCH" && "$digest_algo" == 8 ]] || { echo "Generated RPM header failed validation." >&2; exit 1; }
[[ -z "$(rpm -qp --scripts "$built")" ]] || { echo "Generated RPM unexpectedly contains scriptlets." >&2; exit 1; }
[[ -z "$(rpm -qp --triggerscripts "$built")" ]] || { echo "Generated RPM unexpectedly contains trigger scripts." >&2; exit 1; }
install -m 0644 -- "$built" "$OUTPUT_RPM"
echo "Created scriptless $RPM_ARCH transport package: $OUTPUT_RPM"
